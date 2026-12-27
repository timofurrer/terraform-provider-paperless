// Copyright Timo Furrer 2026
// SPDX-License-Identifier: MPL-2.0

package provider

import (
	"fmt"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/knownvalue"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/statecheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/hashicorp/terraform-plugin-testing/tfjsonpath"
	"github.com/timofurrer/terraform-provider-paperless/internal/api"
)

var testAccStoragePath = testAccKind{
	resourceType: "paperless_storage_path", plural: "storage_paths", label: "spath", path: api.StoragePathsPath,
	errLabel: "storage path", newResource: NewStoragePathResource, newDataSource: NewStoragePathDataSource,
	storagePath: "{{ created_year }}/{{ title }}",
}

func TestStoragePathSchemas(t *testing.T)           { testAccMatchingSchemas(t, testAccStoragePath) }
func TestAccStoragePathResource_basic(t *testing.T) { testAccMatchingBasic(t, testAccStoragePath) }
func TestAccStoragePathResource_ownerAndPermissions(t *testing.T) {
	testAccMatchingOwnerAndPermissions(t, testAccStoragePath)
}
func TestAccStoragePathResource_import(t *testing.T) { testAccMatchingImport(t, testAccStoragePath) }
func TestAccStoragePathResource_disappears(t *testing.T) {
	testAccMatchingDisappears(t, testAccStoragePath)
}
func TestAccStoragePathResource_duplicate(t *testing.T) {
	testAccMatchingDuplicate(t, testAccStoragePath)
}
func TestAccStoragePathDataSource_basic(t *testing.T) {
	testAccMatchingDataSourceBasic(t, testAccStoragePath)
}
func TestAccStoragePathDataSource_owner(t *testing.T) {
	testAccMatchingDataSourceOwner(t, testAccStoragePath)
}
func TestAccStoragePathsDataSource(t *testing.T) {
	testAccMatchingListDataSource(t, testAccStoragePath)
}

func TestOldStoragePathPlaceholder(t *testing.T) {
	for path, want := range map[string]string{
		"{{ title }}":                    "",
		"{{title}}":                      "",
		"{% if title %}x{% endif %}":     "",
		"{# comment #}{{ title }}":       "",
		"{a-b}":                          "", // left alone by the server
		"{title}":                        "{{ title }}",
		"{{ created_year }}/{title}/x":   "{{ title }}",
		"{{title}}/{correspondent}":      "{{ correspondent }}",
		"{% set m = {} %}{{ title }}":    "{{  }}",
		"{{ {'a': 1}[created_year] }}/x": "",
	} {
		_, got, found := oldStoragePathPlaceholder(path)
		if got != want || found != (want != "") {
			t.Errorf("%q: got %q (found: %v), want %q", path, got, found, want)
		}
	}
}

func TestStoragePathFromObject(t *testing.T) {
	for name, tc := range map[string]struct {
		prior types.String
		want  string
	}{
		"import":                    {types.StringNull(), "{{ title }}"},
		"unchanged":                 {types.StringValue("{{ title }}"), "{{ title }}"},
		"heredoc":                   {types.StringValue("{{ title }}\n"), "{{ title }}\n"},
		"changed outside":           {types.StringValue("{{ asn }}\n"), "{{ title }}"},
		"white space in the middle": {types.StringValue("{{title}}"), "{{ title }}"},
	} {
		m := storagePathModel{Path: tc.prior}
		if diags := m.fromObject(t.Context(), api.MatchingObject{ID: 1, Path: "{{ title }}", Ownership: api.Ownership{Permissions: &api.Permissions{}}}); diags.HasError() {
			t.Fatalf("%s: %v", name, diags)
		}
		if got := m.Path.ValueString(); got != tc.want {
			t.Errorf("%s: path = %q, want %q", name, got, tc.want)
		}
	}
}

// TestAccStoragePathResource_path covers changes of the path, a heredoc and
// drift. The test framework fails a step if the plan is not empty after it.
func TestAccStoragePathResource_path(t *testing.T) {
	name := testAccName(t, "spath")
	addr := testAccStoragePath.addr()
	var id int64
	config := func(path string) string {
		return testAccProviderConfig + fmt.Sprintf("\nresource \"paperless_storage_path\" \"test\" {\nname = %q\npath = %s\n}\n", name, path)
	}
	heredoc := `<<-EOT
    {% if correspondent %}
      {{ correspondent }}/
    {% endif %}
    {{ title }}
  EOT`
	const stored = "{% if correspondent %}\n  {{ correspondent }}/\n{% endif %}\n{{ title }}"
	expectUpdate := resource.ConfigPlanChecks{
		PreApply: []plancheck.PlanCheck{plancheck.ExpectResourceAction(addr, plancheck.ResourceActionUpdate)},
	}
	checkPath := func(want string) resource.TestCheckFunc {
		return testAccStoragePath.checkAPI(t, addr, func(o api.MatchingObject) error {
			if o.Path != want {
				return fmt.Errorf("API path = %q, want %q", o.Path, want)
			}
			return nil
		})
	}

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		CheckDestroy:             testAccCheckDestroyed(t, testAccStoragePath.resourceType, api.StoragePathsPath),
		Steps: []resource.TestStep{
			{
				Config: config(`"{{ created_year }}/{{ title }}"`),
				Check:  resource.ComposeTestCheckFunc(testAccTagStoreID(addr, &id), checkPath("{{ created_year }}/{{ title }}")),
			},
			{ResourceName: addr, ImportState: true, ImportStateVerify: true},
			{
				Config:           config(heredoc),
				ConfigPlanChecks: expectUpdate,
				ConfigStateChecks: []statecheck.StateCheck{
					statecheck.ExpectKnownValue(addr, tfjsonpath.New("path"), knownvalue.StringExact(stored+"\n")),
				},
				Check: checkPath(stored),
			},
			{
				PreConfig: func() {
					body := map[string]any{"path": "changed/{{ title }}"}
					if err := testAccClient(t).Patch(t.Context(), objectPath(api.StoragePathsPath, id), body, nil); err != nil {
						t.Fatal(err)
					}
				},
				Config:           config(heredoc),
				ConfigPlanChecks: expectUpdate,
				Check:            checkPath(stored),
			},
			{Config: config(`"{title}"`), PlanOnly: true, ExpectError: testAccTagErrorRegexp("Old placeholder syntax", `Use "{{ title }}" instead`)},
			{Config: config(`" "`), PlanOnly: true, ExpectError: testAccTagErrorRegexp("must not be blank")},
			// Only the server knows the placeholders.
			{Config: config(`"{{ nope }}"`), ExpectError: testAccTagErrorRegexp("Error updating storage path", "Invalid variable detected")},
		},
	})
}

// TestAccStoragePathResource_documents checks that the file of a document
// follows the storage path a workflow assigned to it.
func TestAccStoragePathResource_documents(t *testing.T) {
	c := testAccClient(t)
	name := testAccName(t, "spath")
	var document int64

	config := func(path string) string {
		return testAccProviderConfig + fmt.Sprintf(`
resource "paperless_storage_path" "test" {
  name = %[1]q
  path = "%[1]s/%[2]s/{{ title }}"
}

resource "paperless_workflow" "test" {
  name = %[1]q
  trigger {
    type            = "document_added"
    filter_filename = "%[1]s*"
  }
  action {
    type                = "assignment"
    assign_storage_path = paperless_storage_path.test.id
  }
}

data "paperless_storage_path" "test" {
  name = paperless_storage_path.test.name
}
`, name, path)
	}
	// checkFile waits until the file of the document is stored where check
	// says: the server moves files in a background task.
	checkFile := func(what string, check func(filename string) bool) error {
		var metadata struct {
			MediaFilename string `json:"media_filename"`
		}
		for deadline := time.Now().Add(time.Minute); time.Now().Before(deadline); time.Sleep(500 * time.Millisecond) {
			if err := c.Get(t.Context(), objectPath("/documents/", document)+"metadata/", nil, &metadata); err != nil {
				return err
			}
			if check(metadata.MediaFilename) {
				return nil
			}
		}
		return fmt.Errorf("file of the document is %q, want %s", metadata.MediaFilename, what)
	}
	inDirectory := func(directory string) error {
		want := name + "/" + directory + "/" + name + ".txt"
		return checkFile(strconv.Quote(want), func(f string) bool { return f == want })
	}

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		CheckDestroy: resource.ComposeTestCheckFunc(
			testAccCheckDestroyed(t, testAccStoragePath.resourceType, api.StoragePathsPath),
			// The document stays, stored in the default location.
			func(*terraform.State) error {
				return checkFile("a file outside of the storage path", func(f string) bool { return f != "" && !strings.HasPrefix(f, name+"/") })
			},
		),
		Steps: []resource.TestStep{
			{
				Config: config("one"),
				Check: func(*terraform.State) error {
					document = testAccCustomFieldUploadDocument(t, c, name)
					return inDirectory("one")
				},
			},
			{
				Config: config("two"),
				Check:  func(*terraform.State) error { return inDirectory("two") },
			},
		},
	})
}
