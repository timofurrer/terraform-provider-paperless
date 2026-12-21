// Copyright Timo Furrer 2026
// SPDX-License-Identifier: MPL-2.0

package provider

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"mime/multipart"
	"net/http"
	"os"
	"reflect"
	"regexp"
	"slices"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/knownvalue"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/statecheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/hashicorp/terraform-plugin-testing/tfjsonpath"
	"github.com/timofurrer/terraform-provider-paperless/internal/api"
)

// The configuration is a singleton: its tests use resource.Test, never
// resource.ParallelTest, and leave every setting null.
//
// Nothing here makes Paperless-ngx call an external service: AI stays
// disabled (with an embedding backend, enabling it starts building the AI
// index), the remote OCR engine only runs while consuming documents, and the
// endpoints are not resolved (PAPERLESS_*_ALLOW_INTERNAL_ENDPOINTS defaults to
// true, which skips the DNS check of the URL validation).

const testAccConfigAddr = "paperless_config.test"

func testAccConfigConfig(body string) string {
	return testAccProviderConfig + "\nresource \"paperless_config\" \"test\" {\n" + body + "\n}\n"
}

// testAccConfigPatch writes fields of the configuration through the API, as
// the web UI would. It also works in t.Cleanup, after t.Context() is done.
func testAccConfigPatch(t *testing.T, fields map[string]any) {
	t.Helper()
	ctx := context.WithoutCancel(t.Context())
	c := testAccClient(t)
	cfg, err := api.EnsureConfig(ctx, c)
	if err != nil {
		t.Fatal(err)
	}
	if err := c.Patch(ctx, objectPath(api.ConfigPath, cfg.ID), fields, nil); err != nil {
		t.Fatal(err)
	}
}

// testAccConfigReset clears every setting and the logo.
func testAccConfigReset(t *testing.T) {
	t.Helper()
	fields := map[string]any{"app_logo": nil}
	for setting := range configEnvVars {
		fields[setting] = nil
	}
	testAccConfigPatch(t, fields)
}

// testAccConfigUploadLogo uploads a logo with a multipart PATCH, as the web
// UI does.
func testAccConfigUploadLogo(t *testing.T) {
	t.Helper()
	cfg, err := api.EnsureConfig(t.Context(), testAccClient(t))
	if err != nil {
		t.Fatal(err)
	}
	var body bytes.Buffer
	w := multipart.NewWriter(&body)
	part, err := w.CreateFormFile("app_logo", "tf-acc-logo.svg")
	if err != nil {
		t.Fatal(err)
	}
	_, _ = part.Write([]byte(`<svg xmlns="http://www.w3.org/2000/svg" width="1" height="1"><rect width="1" height="1"/></svg>`))
	_ = w.Close()
	req, err := http.NewRequestWithContext(t.Context(), http.MethodPatch,
		fmt.Sprintf("%s/api/config/%d/", os.Getenv("PAPERLESS_URL"), cfg.ID), &body)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Authorization", "Token "+os.Getenv("PAPERLESS_TOKEN"))
	req.Header.Set("Accept", "application/json; version="+api.APIVersion)
	req.Header.Set("Content-Type", w.FormDataContentType())
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("uploading the logo: HTTP %d", resp.StatusCode)
	}
}

// testAccConfigCheckAPI checks the configuration as the API returns it.
func testAccConfigCheckAPI(t *testing.T, check func(*api.Config) error) resource.TestCheckFunc {
	return func(_ *terraform.State) error {
		cfg, err := api.GetConfig(t.Context(), testAccClient(t))
		if err != nil {
			return err
		}
		return check(cfg)
	}
}

// testAccConfigAllNull checks that no setting is stored. With keepLogo the
// logo must still be there.
func testAccConfigAllNull(keepLogo bool) func(*api.Config) error {
	return func(cfg *api.Config) error {
		var set []string
		v := reflect.ValueOf(cfg.ConfigSettings)
		for i := range v.NumField() {
			if !v.Field(i).IsNil() {
				set = append(set, fmt.Sprintf("%s=%v", v.Type().Field(i).Name, v.Field(i).Elem()))
			}
		}
		for name, key := range map[string]*string{"llm_api_key": cfg.LLMAPIKey, "llm_embedding_api_key": cfg.LLMEmbeddingAPIKey, "remote_ocr_api_key": cfg.RemoteOCRAPIKey} {
			if key != nil {
				set = append(set, name)
			}
		}
		if len(set) > 0 {
			return fmt.Errorf("settings still stored: %v", set)
		}
		if keepLogo != (cfg.AppLogo != nil) {
			return fmt.Errorf("app_logo = %v, want it kept: %v", cfg.AppLogo, keepLogo)
		}
		return nil
	}
}

// testAccConfigJSONEqual compares a JSON-encoded API value.
func testAccConfigJSONEqual(field string, got *string, want any) error {
	b, _ := json.Marshal(want)
	if got == nil || !jsonEqual(*got, string(b)) {
		return fmt.Errorf("%s = %v, want %s", field, got, b)
	}
	return nil
}

// testAccConfigExpectBefore checks the refreshed value of attributes in the
// plan (the drift Terraform shows), as JSON values: strings, json.Number,
// bools or nil.
type testAccConfigExpectBefore map[string]any

func (e testAccConfigExpectBefore) CheckPlan(_ context.Context, req plancheck.CheckPlanRequest, resp *plancheck.CheckPlanResponse) {
	for _, rc := range req.Plan.ResourceChanges {
		if rc.Address != testAccConfigAddr {
			continue
		}
		before, _ := rc.Change.Before.(map[string]any)
		for name, want := range e {
			if got := before[name]; !reflect.DeepEqual(got, want) {
				resp.Error = errors.Join(resp.Error, fmt.Errorf("refreshed %s = %#v, want %#v", name, got, want))
			}
		}
		return
	}
	resp.Error = fmt.Errorf("no change planned for %s", testAccConfigAddr)
}

func testAccConfigNullChecks(names ...string) []statecheck.StateCheck {
	checks := make([]statecheck.StateCheck, 0, len(names))
	for _, n := range names {
		checks = append(checks, statecheck.ExpectKnownValue(testAccConfigAddr, tfjsonpath.New(n), knownvalue.Null()))
	}
	return checks
}

// testAccConfigSettingAttributes lists every setting attribute except the
// write-only API keys.
func testAccConfigSettingAttributes() []string {
	var out []string
	for name := range attrValues(configModel{}) {
		if configSetting(name) != "" && !regexp.MustCompile(`_wo$`).MatchString(name) {
			out = append(out, name)
		}
	}
	slices.Sort(out)
	return out
}

// Every type of setting: strings, integers, floats, booleans, enums, the
// JSON object user_args, the map barcode_tag_mapping and API keys.
const testAccConfigFull = `
  output_type               = "pdfa-2"
  pages                     = 5
  language                  = "deu+eng"
  mode                      = "redo"
  deskew                    = false
  rotate_pages_threshold    = 8.5
  max_image_pixels          = 1000000000
  color_conversion_strategy = "LeaveColorUnchanged"
  user_args                 = jsonencode({ invalidate_digital_signatures = true, jobs = 2 })

  app_title = "Family archive"

  barcodes_enabled    = true
  barcode_upscale     = 1.5
  barcode_tag_mapping = { "TAG:(.*)" = "\\g<1>", "^DOC-(.*)$" = "doc-\\g<1>" }

  remote_ocr_engine             = "azureai"
  remote_ocr_endpoint           = "https://ocr.example.com"
  remote_ocr_mode               = "workflow_only"
  remote_ocr_api_key_wo         = "ocr-key-1"
  remote_ocr_api_key_wo_version = 1

  ai_enabled             = false
  llm_embedding_backend  = "openai-like"
  llm_backend            = "ollama"
  llm_model              = "llama3"
  llm_endpoint           = "https://llm.example.com"
  llm_api_key_wo         = "llm-key-1"
  llm_api_key_wo_version = 1
  llm_request_timeout    = 60
`

// Changed values of the same settings: the LLM key gets a new version, the
// remote OCR key a new value without one (not sent).
const testAccConfigChanged = `
  output_type               = "pdf"
  pages                     = 1
  language                  = "eng"
  mode                      = "force"
  deskew                    = true
  rotate_pages_threshold    = 0.5
  max_image_pixels          = 50000000
  color_conversion_strategy = "Gray"
  user_args                 = jsonencode({ jobs = 4 })

  app_title = "Archive"

  barcodes_enabled    = false
  barcode_upscale     = 2
  barcode_tag_mapping = { "^T-(.*)$" = "\\g<1>" }

  remote_ocr_engine             = "azureai"
  remote_ocr_endpoint           = "https://ocr.example.com/v2"
  remote_ocr_mode               = "always"
  remote_ocr_api_key_wo         = "ocr-key-ignored"
  remote_ocr_api_key_wo_version = 1

  ai_enabled             = false
  llm_embedding_backend  = "huggingface"
  llm_backend            = "openai-like"
  llm_model              = "gpt-example"
  llm_endpoint           = "https://llm.example.com/v1"
  llm_api_key_wo         = "llm-key-2"
  llm_api_key_wo_version = 2
  llm_request_timeout    = 300
`

func testAccConfigChangedState() []statecheck.StateCheck {
	expect := func(name string, v knownvalue.Check) statecheck.StateCheck {
		return statecheck.ExpectKnownValue(testAccConfigAddr, tfjsonpath.New(name), v)
	}
	return []statecheck.StateCheck{
		expect("id", knownvalue.Int64Exact(1)),
		expect("output_type", knownvalue.StringExact("pdf")),
		expect("pages", knownvalue.Int64Exact(1)),
		expect("deskew", knownvalue.Bool(true)),
		expect("rotate_pages_threshold", knownvalue.Float64Exact(0.5)),
		expect("max_image_pixels", knownvalue.Float64Exact(50000000)),
		expect("color_conversion_strategy", knownvalue.StringExact("Gray")),
		expect("user_args", knownvalue.StringExact(`{"jobs":4}`)),
		expect("app_title", knownvalue.StringExact("Archive")),
		expect("barcodes_enabled", knownvalue.Bool(false)),
		expect("barcode_upscale", knownvalue.Float64Exact(2)),
		expect("barcode_tag_mapping", knownvalue.MapExact(map[string]knownvalue.Check{"^T-(.*)$": knownvalue.StringExact(`\g<1>`)})),
		expect("remote_ocr_mode", knownvalue.StringExact("always")),
		expect("remote_ocr_api_key_wo_version", knownvalue.Int64Exact(1)),
		expect("llm_embedding_backend", knownvalue.StringExact("huggingface")),
		expect("llm_backend", knownvalue.StringExact("openai-like")),
		expect("llm_endpoint", knownvalue.StringExact("https://llm.example.com/v1")),
		expect("llm_api_key_wo_version", knownvalue.Int64Exact(2)),
		expect("llm_request_timeout", knownvalue.Int64Exact(300)),
		expect("llm_embedding_api_key_wo_version", knownvalue.Null()),
	}
}

func testAccConfigChangedAPI(cfg *api.Config) error {
	if err := testAccConfigJSONEqual("user_args", cfg.UserArgs, map[string]any{"jobs": 4}); err != nil {
		return err
	}
	if err := testAccConfigJSONEqual("barcode_tag_mapping", cfg.BarcodeTagMapping, map[string]string{"^T-(.*)$": `\g<1>`}); err != nil {
		return err
	}
	switch {
	case cfg.OutputType == nil || *cfg.OutputType != "pdf",
		cfg.Pages == nil || *cfg.Pages != 1,
		cfg.Deskew == nil || !*cfg.Deskew,
		cfg.RotatePagesThreshold == nil || *cfg.RotatePagesThreshold != 0.5,
		cfg.AppTitle == nil || *cfg.AppTitle != "Archive",
		cfg.BarcodesEnabled == nil || *cfg.BarcodesEnabled,
		cfg.AIEnabled == nil || *cfg.AIEnabled,
		cfg.LLMBackend == nil || *cfg.LLMBackend != "openai-like",
		cfg.LLMRequestTimeout == nil || *cfg.LLMRequestTimeout != 300,
		cfg.Language == nil || *cfg.Language != "eng":
		return fmt.Errorf("API configuration not updated: %+v", cfg.ConfigSettings)
	case cfg.LLMAPIKey == nil || cfg.RemoteOCRAPIKey == nil || cfg.LLMEmbeddingAPIKey != nil:
		return fmt.Errorf("API keys: llm %v, remote OCR %v, embedding %v", cfg.LLMAPIKey, cfg.RemoteOCRAPIKey, cfg.LLMEmbeddingAPIKey)
	}
	return nil
}

func TestAccConfigResource(t *testing.T) {
	testAccClient(t)
	t.Cleanup(func() { testAccConfigReset(t) })

	resource.Test(t, resource.TestCase{
		PreCheck: func() {
			testAccPreCheck(t)
			testAccConfigReset(t)
		},
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		// Destroy resets the settings and keeps the logo uploaded in step 7.
		CheckDestroy: testAccConfigCheckAPI(t, testAccConfigAllNull(true)),
		Steps: []resource.TestStep{
			{
				// 1: adopting with an empty configuration clears a value
				// stored before (in the web UI) and keeps everything null.
				PreConfig: func() { testAccConfigPatch(t, map[string]any{"app_title": "Set in the web UI", "pages": 2}) },
				Config:    testAccConfigConfig(""),
				ConfigStateChecks: append(testAccConfigNullChecks(append(testAccConfigSettingAttributes(), "app_logo")...),
					statecheck.ExpectKnownValue(testAccConfigAddr, tfjsonpath.New("id"), knownvalue.Int64Exact(1)),
					statecheck.ExpectKnownValue(testAccConfigAddr, tfjsonpath.New("externally_configured_variables"),
						knownvalue.SetPartial([]knownvalue.Check{knownvalue.StringExact("PAPERLESS_SECRET_KEY")})),
				),
				Check: testAccConfigCheckAPI(t, testAccConfigAllNull(false)),
			},
			{
				// 2: every type of setting.
				Config: testAccConfigConfig(testAccConfigFull),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{plancheck.ExpectResourceAction(testAccConfigAddr, plancheck.ResourceActionUpdate)},
				},
				ConfigStateChecks: []statecheck.StateCheck{
					statecheck.ExpectKnownValue(testAccConfigAddr, tfjsonpath.New("output_type"), knownvalue.StringExact("pdfa-2")),
					statecheck.ExpectKnownValue(testAccConfigAddr, tfjsonpath.New("pages"), knownvalue.Int64Exact(5)),
					statecheck.ExpectKnownValue(testAccConfigAddr, tfjsonpath.New("language"), knownvalue.StringExact("deu+eng")),
					statecheck.ExpectKnownValue(testAccConfigAddr, tfjsonpath.New("deskew"), knownvalue.Bool(false)),
					statecheck.ExpectKnownValue(testAccConfigAddr, tfjsonpath.New("rotate_pages"), knownvalue.Null()),
					statecheck.ExpectKnownValue(testAccConfigAddr, tfjsonpath.New("rotate_pages_threshold"), knownvalue.Float64Exact(8.5)),
					statecheck.ExpectKnownValue(testAccConfigAddr, tfjsonpath.New("max_image_pixels"), knownvalue.Float64Exact(1e9)),
					statecheck.ExpectKnownValue(testAccConfigAddr, tfjsonpath.New("user_args"),
						knownvalue.StringExact(`{"invalidate_digital_signatures":true,"jobs":2}`)),
					statecheck.ExpectKnownValue(testAccConfigAddr, tfjsonpath.New("barcode_tag_mapping"), knownvalue.MapExact(map[string]knownvalue.Check{
						"TAG:(.*)":   knownvalue.StringExact(`\g<1>`),
						"^DOC-(.*)$": knownvalue.StringExact(`doc-\g<1>`),
					})),
					statecheck.ExpectKnownValue(testAccConfigAddr, tfjsonpath.New("ai_enabled"), knownvalue.Bool(false)),
					statecheck.ExpectKnownValue(testAccConfigAddr, tfjsonpath.New("remote_ocr_api_key_wo_version"), knownvalue.Int64Exact(1)),
					statecheck.ExpectKnownValue(testAccConfigAddr, tfjsonpath.New("llm_api_key_wo_version"), knownvalue.Int64Exact(1)),
					statecheck.ExpectKnownValue(testAccConfigAddr, tfjsonpath.New("llm_embedding_api_key_wo_version"), knownvalue.Null()),
				},
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckNoResourceAttr(testAccConfigAddr, "llm_api_key_wo"),
					resource.TestCheckNoResourceAttr(testAccConfigAddr, "remote_ocr_api_key_wo"),
					testAccConfigCheckAPI(t, func(cfg *api.Config) error {
						if err := testAccConfigJSONEqual("user_args", cfg.UserArgs, map[string]any{"invalidate_digital_signatures": true, "jobs": 2}); err != nil {
							return err
						}
						if err := testAccConfigJSONEqual("barcode_tag_mapping", cfg.BarcodeTagMapping,
							map[string]string{"TAG:(.*)": `\g<1>`, "^DOC-(.*)$": `doc-\g<1>`}); err != nil {
							return err
						}
						switch {
						case cfg.OutputType == nil || *cfg.OutputType != "pdfa-2",
							cfg.Deskew == nil || *cfg.Deskew,
							cfg.RotatePages != nil,
							cfg.MaxImagePixels == nil || *cfg.MaxImagePixels != 1e9,
							cfg.BarcodeUpscale == nil || *cfg.BarcodeUpscale != 1.5,
							cfg.RemoteOCRMode == nil || *cfg.RemoteOCRMode != "workflow_only",
							cfg.LLMModel == nil || *cfg.LLMModel != "llama3":
							return fmt.Errorf("API configuration not written: %+v", cfg.ConfigSettings)
						case cfg.LLMAPIKey == nil || *cfg.LLMAPIKey != api.SecretMask, cfg.RemoteOCRAPIKey == nil, cfg.LLMEmbeddingAPIKey != nil:
							return fmt.Errorf("API keys: llm %v, remote OCR %v, embedding %v", cfg.LLMAPIKey, cfg.RemoteOCRAPIKey, cfg.LLMEmbeddingAPIKey)
						}
						return nil
					}),
				),
			},
			{
				// 3: every value changed in place.
				Config: testAccConfigConfig(testAccConfigChanged),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{plancheck.ExpectResourceAction(testAccConfigAddr, plancheck.ResourceActionUpdate)},
				},
				ConfigStateChecks: testAccConfigChangedState(),
				Check:             testAccConfigCheckAPI(t, testAccConfigChangedAPI),
			},
			{
				// 4: import. Stored API keys are imported as version 0.
				ResourceName:            testAccConfigAddr,
				ImportState:             true,
				ImportStateId:           "1",
				ImportStateVerify:       true,
				ImportStateVerifyIgnore: []string{"llm_api_key_wo_version", "remote_ocr_api_key_wo_version"},
			},
			{
				// 5: the row deleted through the API (Paperless-ngx recreates
				// it empty): the plan adopts it again and writes everything.
				PreConfig: func() {
					if err := testAccClient(t).Delete(t.Context(), objectPath(api.ConfigPath, 1)); err != nil {
						t.Fatal(err)
					}
				},
				Config: testAccConfigConfig(testAccConfigChanged),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{plancheck.ExpectResourceAction(testAccConfigAddr, plancheck.ResourceActionCreate)},
				},
				ConfigStateChecks: testAccConfigChangedState(),
				Check:             testAccConfigCheckAPI(t, testAccConfigChangedAPI),
			},
			{
				// 6: changes in the web UI show up as drift and are reverted:
				// changed and cleared values, JSON, the LLM key removed and an
				// embedding key added. An uploaded logo is only read.
				PreConfig: func() {
					testAccConfigPatch(t, map[string]any{
						"app_title":             "Changed in the web UI",
						"pages":                 nil,
						"deskew":                false,
						"rotate_pages":          true,
						"user_args":             `{"jobs": 8}`,
						"barcode_tag_mapping":   `{"^T-(.*)$": "x"}`,
						"llm_backend":           "",
						"llm_api_key":           "",
						"llm_embedding_api_key": "set-in-the-web-ui",
					})
					testAccConfigUploadLogo(t)
				},
				Config: testAccConfigConfig(testAccConfigChanged),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{
						plancheck.ExpectResourceAction(testAccConfigAddr, plancheck.ResourceActionUpdate),
						testAccConfigExpectBefore{
							"app_title":                        "Changed in the web UI",
							"pages":                            nil,
							"deskew":                           false,
							"rotate_pages":                     true,
							"user_args":                        `{"jobs":8}`,
							"barcode_tag_mapping":              map[string]any{"^T-(.*)$": "x"},
							"llm_backend":                      nil,
							"llm_api_key_wo_version":           nil,
							"llm_embedding_api_key_wo_version": json.Number("0"),
						},
						plancheck.ExpectKnownValue(testAccConfigAddr, tfjsonpath.New("app_title"), knownvalue.StringExact("Archive")),
						plancheck.ExpectKnownValue(testAccConfigAddr, tfjsonpath.New("rotate_pages"), knownvalue.Null()),
						plancheck.ExpectKnownValue(testAccConfigAddr, tfjsonpath.New("llm_api_key_wo_version"), knownvalue.Int64Exact(2)),
						plancheck.ExpectKnownValue(testAccConfigAddr, tfjsonpath.New("llm_embedding_api_key_wo_version"), knownvalue.Null()),
						plancheck.ExpectKnownValue(testAccConfigAddr, tfjsonpath.New("app_logo"),
							knownvalue.StringRegexp(regexp.MustCompile(`/logo/tf-acc-logo.*\.svg$`))),
					},
				},
				ConfigStateChecks: append(testAccConfigChangedState(),
					statecheck.ExpectKnownValue(testAccConfigAddr, tfjsonpath.New("rotate_pages"), knownvalue.Null()),
					statecheck.ExpectKnownValue(testAccConfigAddr, tfjsonpath.New("app_logo"), knownvalue.NotNull()),
				),
				Check: testAccConfigCheckAPI(t, func(cfg *api.Config) error {
					if cfg.RotatePages != nil || cfg.AppLogo == nil {
						return fmt.Errorf("rotate_pages = %v, want null; app_logo = %v, want kept", cfg.RotatePages, cfg.AppLogo)
					}
					return testAccConfigChangedAPI(cfg)
				}),
			},
			{
				// 7: back to an empty configuration: everything is cleared
				// again, including the API keys; the logo stays.
				Config: testAccConfigConfig(""),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{plancheck.ExpectResourceAction(testAccConfigAddr, plancheck.ResourceActionUpdate)},
				},
				ConfigStateChecks: append(testAccConfigNullChecks(testAccConfigSettingAttributes()...),
					statecheck.ExpectKnownValue(testAccConfigAddr, tfjsonpath.New("app_logo"), knownvalue.NotNull())),
				Check: testAccConfigCheckAPI(t, testAccConfigAllNull(true)),
			},
		},
	})
}

// TestAccConfigResource_import imports a configuration set in the web UI,
// including an API key, and clears it with an empty configuration.
func TestAccConfigResource_import(t *testing.T) {
	testAccClient(t)
	t.Cleanup(func() { testAccConfigReset(t) })

	resource.Test(t, resource.TestCase{
		PreCheck: func() {
			testAccPreCheck(t)
			testAccConfigReset(t)
		},
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		CheckDestroy:             testAccConfigCheckAPI(t, testAccConfigAllNull(false)),
		Steps: []resource.TestStep{
			{
				Config: testAccConfigConfig(""),
			},
			{
				PreConfig: func() {
					testAccConfigPatch(t, map[string]any{
						"app_title":   "Set in the web UI",
						"user_args":   `{"jobs": 2, "invalidate_digital_signatures": true}`,
						"llm_api_key": "set-in-the-web-ui",
					})
				},
				ResourceName:  testAccConfigAddr,
				ImportState:   true,
				ImportStateId: "1",
				ImportStateCheck: func(states []*terraform.InstanceState) error {
					if len(states) != 1 {
						return fmt.Errorf("imported %d instances", len(states))
					}
					want := map[string]string{
						"id":                     "1",
						"app_title":              "Set in the web UI",
						"user_args":              `{"invalidate_digital_signatures":true,"jobs":2}`,
						"llm_api_key_wo_version": "0",
					}
					for k, v := range want {
						if got := states[0].Attributes[k]; got != v {
							return fmt.Errorf("%s = %q, want %q", k, got, v)
						}
					}
					if _, ok := states[0].Attributes["llm_api_key_wo"]; ok {
						return fmt.Errorf("write-only llm_api_key_wo in the state")
					}
					return nil
				},
			},
			{
				// The empty configuration clears the values set in the web UI.
				Config: testAccConfigConfig(""),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{
						plancheck.ExpectResourceAction(testAccConfigAddr, plancheck.ResourceActionUpdate),
						testAccConfigExpectBefore{
							"app_title":              "Set in the web UI",
							"user_args":              `{"invalidate_digital_signatures":true,"jobs":2}`,
							"llm_api_key_wo_version": json.Number("0"),
						},
						plancheck.ExpectKnownValue(testAccConfigAddr, tfjsonpath.New("app_title"), knownvalue.Null()),
						plancheck.ExpectKnownValue(testAccConfigAddr, tfjsonpath.New("user_args"), knownvalue.Null()),
						plancheck.ExpectKnownValue(testAccConfigAddr, tfjsonpath.New("llm_api_key_wo_version"), knownvalue.Null()),
					},
				},
				Check: testAccConfigCheckAPI(t, testAccConfigAllNull(false)),
			},
			{
				// Importing a different ID fails with the actual one.
				ResourceName:  testAccConfigAddr,
				ImportState:   true,
				ImportStateId: "2",
				ExpectError:   regexp.MustCompile(`configuration with ID 1, not 2`),
			},
		},
	})
}

// TestAccConfigResource_validation covers configuration errors caught before
// the API is called.
func TestAccConfigResource_validation(t *testing.T) {
	testAccClient(t)
	for name, tc := range map[string]struct {
		body string
		err  string
	}{
		"key without version":       {`llm_api_key_wo = "k"`, `Invalid Attribute Combination`},
		"version without key":       {`llm_api_key_wo_version = 1`, `Invalid Attribute Combination`},
		"version 0":                 {"llm_api_key_wo = \"k\"\nllm_api_key_wo_version = 0", `must be at least 1`},
		"masked key":                {"llm_api_key_wo = \"*****\"\nllm_api_key_wo_version = 1", `asterisks`},
		"empty string":              {`app_title = ""`, `string length must be between 1 and 48`},
		"enum":                      {`mode = "skip"`, `value must be one of`},
		"user_args not an object":   {`user_args = jsonencode([1])`, `Invalid JSON object`},
		"endpoint without a scheme": {`llm_endpoint = "llm.example.com"`, `must be an http or https URL`},
		"integer out of range":      {`pages = 0`, `must be between 1 and 32767`},
		"float below minimum":       {`barcode_upscale = 0.5`, `must be at least 1.0`},
	} {
		t.Run(name, func(t *testing.T) {
			resource.Test(t, resource.TestCase{
				PreCheck:                 func() { testAccPreCheck(t) },
				ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
				Steps: []resource.TestStep{{
					Config:      testAccConfigConfig(tc.body),
					ExpectError: regexp.MustCompile(tc.err),
				}},
			})
		})
	}
}
