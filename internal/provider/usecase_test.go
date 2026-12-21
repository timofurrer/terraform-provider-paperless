// Copyright Timo Furrer 2026
// SPDX-License-Identifier: MPL-2.0

package provider

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"mime/multipart"
	"net/http"
	"net/url"
	"os"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/timofurrer/terraform-provider-paperless/internal/api"
)

// TestAccUseCase_SharedHousehold is the configuration the provider was built
// for (see handover.md): a household where a second user sees and edits the
// documents of the existing daily user through a group, with an inbox tag and
// a workflow that shares every new document with the group.
//
// Besides applying cleanly, it checks that the result works in Paperless-ngx:
// a document uploaded by the daily user gets the inbox tag and the group's
// permissions, and the partner user can open it.
func TestAccUseCase_SharedHousehold(t *testing.T) {
	ctx := t.Context()
	client := testAccClient(t)

	// The daily user exists before Terraform manages anything, as on a real
	// instance; Terraform only looks it up.
	dailyName := testAccName(t, "daily")
	dailyPassword := testAccName(t, "pw")
	var daily struct {
		ID int64 `json:"id"`
	}
	if err := client.Post(ctx, "/users/", map[string]any{
		"username": dailyName,
		"password": dailyPassword,
		"user_permissions": []string{
			"add_document", "view_document", "change_document", "delete_document",
			"view_tag", "add_tag", "change_tag",
		},
	}, &daily); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = client.Delete(context.Background(), objectPath("/users/", daily.ID)) })

	groupName := testAccName(t, "family")
	partnerName := testAccName(t, "partner")
	partnerPassword := testAccName(t, "pw")
	tagName := testAccName(t, "inbox")
	workflowName := testAccName(t, "share")

	config := testAccProviderConfig + fmt.Sprintf(`
resource "paperless_group" "family" {
  name = %[1]q
  permissions = [
    "view_document", "add_document", "change_document", "delete_document",
    "view_tag", "add_tag", "change_tag",
    "view_correspondent", "view_documenttype",
  ]
}

data "paperless_user" "daily" {
  username = %[2]q
}

resource "paperless_user" "partner" {
  username            = %[3]q
  groups              = [paperless_group.family.id]
  password_wo         = %[4]q
  password_wo_version = 1
}

resource "paperless_tag" "inbox" {
  name               = %[5]q
  is_inbox_tag       = true
  matching_algorithm = "none"
  owner              = data.paperless_user.daily.id
  change_groups      = [paperless_group.family.id]
}

resource "paperless_workflow" "share_new_documents" {
  name = %[6]q
  trigger {
    type    = "document_added"
    sources = ["consume_folder", "api_upload", "mail_fetch", "web_ui"]
  }
  action {
    type                 = "assignment"
    assign_change_groups = [paperless_group.family.id]
  }
}
`, groupName, dailyName, partnerName, partnerPassword, tagName, workflowName)

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		CheckDestroy: resource.ComposeTestCheckFunc(
			testAccCheckDestroyed(t, "paperless_group", "/groups/"),
			testAccCheckDestroyed(t, "paperless_user", "/users/"),
			testAccCheckDestroyed(t, "paperless_tag", "/tags/"),
			testAccCheckDestroyed(t, "paperless_workflow", "/workflows/"),
		),
		Steps: []resource.TestStep{
			{
				Config: config,
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("data.paperless_user.daily", "id", strconv.FormatInt(daily.ID, 10)),
					resource.TestCheckResourceAttr("paperless_tag.inbox", "owner", strconv.FormatInt(daily.ID, 10)),
					resource.TestCheckResourceAttrPair("paperless_user.partner", "groups.0", "paperless_group.family", "id"),
					resource.TestCheckResourceAttrPair("paperless_tag.inbox", "change_groups.0", "paperless_group.family", "id"),
					resource.TestCheckResourceAttr("paperless_tag.inbox", "view_groups.#", "0"),
					testAccCheckSharedDocument(t, dailyName, dailyPassword, partnerName, partnerPassword),
				),
			},
			// Everything imports without a diff, as existing objects on a real
			// instance will be.
			{ResourceName: "paperless_group.family", ImportState: true, ImportStateVerify: true},
			{
				ResourceName:            "paperless_user.partner",
				ImportState:             true,
				ImportStateVerify:       true,
				ImportStateVerifyIgnore: []string{"password_wo", "password_wo_version"},
			},
			{ResourceName: "paperless_tag.inbox", ImportState: true, ImportStateVerify: true},
			{ResourceName: "paperless_workflow.share_new_documents", ImportState: true, ImportStateVerify: true},
		},
	})
}

// testAccCheckSharedDocument uploads a document as the daily user, waits until
// it is consumed and checks that it carries the inbox tag and the family
// group's change permission, and that the partner user can open it.
func testAccCheckSharedDocument(t *testing.T, dailyName, dailyPassword, partnerName, partnerPassword string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		ctx := t.Context()
		admin := testAccClient(t)
		tagID, err := stateID(s, "paperless_tag.inbox")
		if err != nil {
			return err
		}
		groupID, err := stateID(s, "paperless_group.family")
		if err != nil {
			return err
		}

		dailyToken, err := testAccToken(ctx, dailyName, dailyPassword)
		if err != nil {
			return fmt.Errorf("daily user token: %w", err)
		}
		content := fmt.Sprintf("Invoice %s\nThis is a test document for the provider acceptance tests.\n", testAccName(t, "doc"))
		taskID, err := testAccUploadDocument(ctx, dailyToken, "invoice.txt", content)
		if err != nil {
			return err
		}
		docID, err := testAccWaitForDocument(ctx, admin, taskID)
		if err != nil {
			return err
		}
		t.Cleanup(func() { _ = admin.Delete(context.Background(), objectPath("/documents/", docID)) })

		var doc struct {
			Owner       *int64          `json:"owner"`
			Tags        []int64         `json:"tags"`
			Permissions api.Permissions `json:"permissions"`
		}
		if err := admin.Get(ctx, objectPath("/documents/", docID), api.FullPerms(), &doc); err != nil {
			return err
		}
		if !slices.Contains(doc.Tags, tagID) {
			return fmt.Errorf("document %d has tags %v, want the inbox tag %d", docID, doc.Tags, tagID)
		}
		if !slices.Contains(doc.Permissions.Change.Groups, groupID) {
			return fmt.Errorf("document %d has change groups %v, want the family group %d (workflow)", docID, doc.Permissions.Change.Groups, groupID)
		}

		partnerToken, err := testAccToken(ctx, partnerName, partnerPassword)
		if err != nil {
			return fmt.Errorf("partner user token (password_wo): %w", err)
		}
		partner := api.NewClient(os.Getenv("PAPERLESS_URL"), partnerToken)
		var seen struct {
			Tags []int64 `json:"tags"`
		}
		if err := partner.Get(ctx, objectPath("/documents/", docID), nil, &seen); err != nil {
			return fmt.Errorf("partner cannot open the shared document: %w", err)
		}
		if !slices.Contains(seen.Tags, tagID) {
			return fmt.Errorf("partner sees tags %v on document %d, want the inbox tag %d", seen.Tags, docID, tagID)
		}
		if err := partner.Get(ctx, objectPath("/tags/", tagID), nil, nil); err != nil {
			return fmt.Errorf("partner cannot open the inbox tag: %w", err)
		}
		return nil
	}
}

func stateID(s *terraform.State, address string) (int64, error) {
	rs, ok := s.RootModule().Resources[address]
	if !ok {
		return 0, fmt.Errorf("%s not in state", address)
	}
	return strconv.ParseInt(rs.Primary.ID, 10, 64)
}

// testAccToken gets an API token for a user of the test instance.
func testAccToken(ctx context.Context, username, password string) (string, error) {
	form := url.Values{"username": {username}, "password": {password}}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, os.Getenv("PAPERLESS_URL")+"/api/token/", strings.NewReader(form.Encode()))
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	var out struct {
		Token string `json:"token"`
	}
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("POST /api/token/: HTTP %d", resp.StatusCode)
	}
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		return "", err
	}
	return out.Token, nil
}

// testAccUploadDocument uploads a document through the API (source
// "api_upload") and returns the consumption task ID.
func testAccUploadDocument(ctx context.Context, token, filename, content string) (string, error) {
	var body bytes.Buffer
	w := multipart.NewWriter(&body)
	part, err := w.CreateFormFile("document", filename)
	if err != nil {
		return "", err
	}
	if _, err := part.Write([]byte(content)); err != nil {
		return "", err
	}
	if err := w.Close(); err != nil {
		return "", err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, os.Getenv("PAPERLESS_URL")+"/api/documents/post_document/", &body)
	if err != nil {
		return "", err
	}
	req.Header.Set("Authorization", "Token "+token)
	req.Header.Set("Accept", "application/json; version="+api.APIVersion)
	req.Header.Set("Content-Type", w.FormDataContentType())
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("upload: HTTP %d", resp.StatusCode)
	}
	var taskID string
	if err := json.NewDecoder(resp.Body).Decode(&taskID); err != nil {
		return "", fmt.Errorf("upload response: %w", err)
	}
	return taskID, nil
}

// testAccWaitForDocument polls the consumption task until it finished and
// returns the ID of the new document (API version 10 task format).
func testAccWaitForDocument(ctx context.Context, admin *api.Client, taskID string) (int64, error) {
	type task struct {
		Status             string          `json:"status"`
		ResultData         json.RawMessage `json:"result_data"`
		RelatedDocumentIDs []int64         `json:"related_document_ids"`
	}
	deadline := time.Now().Add(3 * time.Minute)
	for time.Now().Before(deadline) {
		tasks, err := api.ListAll[task](ctx, admin, "/tasks/", url.Values{"task_id": {taskID}})
		if err != nil {
			return 0, err
		}
		if len(tasks) == 1 {
			switch tasks[0].Status {
			case "success":
				if len(tasks[0].RelatedDocumentIDs) != 1 {
					return 0, fmt.Errorf("task %s succeeded with documents %v, want one", taskID, tasks[0].RelatedDocumentIDs)
				}
				return tasks[0].RelatedDocumentIDs[0], nil
			case "failure", "revoked":
				return 0, fmt.Errorf("consumption task %s: %s: %s", taskID, tasks[0].Status, tasks[0].ResultData)
			}
		}
		select {
		case <-ctx.Done():
			return 0, ctx.Err()
		case <-time.After(2 * time.Second):
		}
	}
	return 0, fmt.Errorf("document of task %s not consumed within 3 minutes", taskID)
}
