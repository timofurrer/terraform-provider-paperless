// Copyright Timo Furrer 2026
// SPDX-License-Identifier: MPL-2.0

package provider

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework-validators/float64validator"
	"github.com/hashicorp/terraform-plugin-framework-validators/int64validator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/int64planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/setplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-log/tflog"
	"github.com/timofurrer/terraform-provider-paperless/internal/api"
)

var (
	_ resource.Resource                = (*configResource)(nil)
	_ resource.ResourceWithConfigure   = (*configResource)(nil)
	_ resource.ResourceWithImportState = (*configResource)(nil)
	_ resource.ResourceWithModifyPlan  = (*configResource)(nil)
)

type configResource struct {
	client *api.Client
}

// NewConfigResource returns the paperless_config resource.
func NewConfigResource() resource.Resource { return &configResource{} }

func (r *configResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_config"
}

// configDescription completes the description of a setting with the
// environment variable it overrides and that variable's default.
func configDescription(setting, text, defaultValue string) string {
	env := configEnvVars[setting]
	d := fmt.Sprintf("%s When not set, Paperless-ngx uses [`%s`](https://docs.paperless-ngx.com/configuration/#%s)", text, env, env)
	if defaultValue != "" {
		d += " (default " + defaultValue + ")"
	}
	return d + "."
}

func configString(setting, text, defaultValue string, maxLength int) schema.StringAttribute {
	return schema.StringAttribute{
		MarkdownDescription: configDescription(setting, text, defaultValue),
		Optional:            true,
		Validators:          []validator.String{stringvalidator.LengthBetween(1, maxLength)},
	}
}

func configEnum(setting, text, defaultValue string, values ...string) schema.StringAttribute {
	quoted := make([]string, 0, len(values))
	for _, v := range values {
		quoted = append(quoted, "`"+v+"`")
	}
	return schema.StringAttribute{
		MarkdownDescription: configDescription(setting, text+" One of "+strings.Join(quoted, ", ")+".", defaultValue),
		Optional:            true,
		Validators:          []validator.String{stringvalidator.OneOf(values...)},
	}
}

func configBool(setting, text, defaultValue string) schema.BoolAttribute {
	return schema.BoolAttribute{
		MarkdownDescription: configDescription(setting, text, defaultValue),
		Optional:            true,
	}
}

func configInt(setting, text, defaultValue string, maxValue int64) schema.Int64Attribute {
	return schema.Int64Attribute{
		MarkdownDescription: configDescription(setting, text, defaultValue),
		Optional:            true,
		Validators:          []validator.Int64{int64validator.Between(1, maxValue)},
	}
}

func configFloat(setting, text, defaultValue string, minValue float64) schema.Float64Attribute {
	return schema.Float64Attribute{
		MarkdownDescription: configDescription(setting, text, defaultValue),
		Optional:            true,
		Validators:          []validator.Float64{float64validator.AtLeast(minValue)},
	}
}

// configEndpoint is an http(s) URL of an external service.
func configEndpoint(setting, text string) schema.StringAttribute {
	a := configString(setting, text+" An `http` or `https` URL.", "", 256)
	a.Validators = append(a.Validators, stringvalidator.RegexMatches(regexp.MustCompile(`^(?i)https?://`), "must be an http or https URL"))
	return a
}

// notOnlyAsterisks rejects API keys made of asterisks only: Paperless-ngx
// takes such a value for its own mask echoed back and keeps the stored key.
var notOnlyAsterisks = stringvalidator.RegexMatches(regexp.MustCompile(`[^*]`), "must not consist of asterisks only")

// configAPIKey returns the write-only attribute of an API key and its
// version attribute.
func configAPIKey(setting, what string) (schema.StringAttribute, schema.Int64Attribute) {
	key, version := setting+woSuffix, setting+woVersionSuffix
	env := configEnvVars[setting]
	return schema.StringAttribute{
		MarkdownDescription: fmt.Sprintf("API key of %s, as a [write-only argument](https://developer.hashicorp.com/terraform/language/manage-sensitive-data/write-only): "+
			"it is sent to Paperless-ngx but never stored in the plan or state (requires Terraform or OpenTofu 1.11 or later). "+
			"Requires `%s`; the key is sent on create and whenever `%s` changes. "+
			"When not set, a key stored in Paperless-ngx is removed and it uses [`%s`](https://docs.paperless-ngx.com/configuration/#%s).",
			what, version, version, env, env),
		Optional:  true,
		Sensitive: true,
		WriteOnly: true,
		Validators: []validator.String{
			stringvalidator.LengthBetween(1, 1024),
			notOnlyAsterisks,
			stringvalidator.AlsoRequires(path.MatchRoot(version)),
		},
	}, schema.Int64Attribute{
		MarkdownDescription: fmt.Sprintf("Version of `%s`, from `1`. Write-only values are not tracked by Terraform, so change (for example increment) "+
			"this number to send the current `%s` on the next apply. Required with `%s`.\n\n"+
			"Paperless-ngx does not return stored keys, only whether there is one. If the key was removed outside of Terraform, "+
			"the state holds a null version and the next apply sends the key again. If a key was stored outside of Terraform "+
			"(for example in the web UI, or before an import), the state holds version `0`, and the next apply replaces it, "+
			"or removes it when `%s` is not set.", key, key, key, key),
		Optional: true,
		Validators: []validator.Int64{
			int64validator.AtLeast(1),
			int64validator.AlsoRequires(path.MatchRoot(key)),
		},
	}
}

func (r *configResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	llmKey, llmKeyVersion := configAPIKey("llm_api_key", "the LLM backend (`llm_backend`)")
	embeddingKey, embeddingKeyVersion := configAPIKey("llm_embedding_api_key", "the embedding backend (`llm_embedding_backend`)")
	remoteOCRKey, remoteOCRKeyVersion := configAPIKey("remote_ocr_api_key", "the remote OCR engine (`remote_ocr_engine`)")

	userArgs := schema.StringAttribute{
		MarkdownDescription: configDescription("user_args", "Additional [OCRmyPDF options](https://ocrmypdf.readthedocs.io/en/latest/api.html#reference) "+
			"as a JSON-encoded object, for example `jsonencode({ invalidate_digital_signatures = true })`. "+
			"Paperless-ngx rejects the options it sets itself (`input_file_or_options`, `output_file`, `sidecar`). "+
			"Formatting is ignored when comparing with Paperless-ngx; an empty object counts as not set.", ""),
		Optional:   true,
		Validators: []validator.String{jsonObjectValidator{}},
	}

	resp.Schema = schema.Schema{
		MarkdownDescription: "The instance settings Paperless-ngx stores in its database: the **Configuration** page of the web UI " +
			"(OCR, barcodes, application title, remote OCR and AI). There is exactly one configuration per instance, so declare this " +
			"resource at most once.\n\n" +
			"Paperless-ngx reads the same settings from `PAPERLESS_*` environment variables. **A value stored in the database takes " +
			"precedence over the environment variable.** A setting that is null (not set) in the database falls back to the environment " +
			"variable, and without one to the built-in default; an empty string, an empty JSON object and, for `rotate_pages_threshold` " +
			"and `max_image_pixels`, `0` count as not set as well. Each attribute names its environment variable; " +
			"`externally_configured_variables` lists the variables the server has.\n\n" +
			"The resource is authoritative: every attribute that is not set is written as null, so the environment variable or default " +
			"applies. A setting changed in the web UI shows up as a difference in the next plan, and the apply reverts it. " +
			"A `paperless_config` without any attributes pins the database layer empty, for instances configured entirely through " +
			"environment variables.\n\n" +
			"- **Create** adopts the existing configuration (the API can neither create nor delete it) and overwrites it: " +
			"settings that are not in the Terraform configuration are cleared; the plan warns which. To review the values first, " +
			"import the configuration and plan.\n" +
			"- **Destroy** resets all settings managed here to null; the logo (`app_logo`) is kept.\n" +
			"- When a plan sets or changes a setting whose environment variable is set on the server, it warns that the stored value " +
			"overrides the variable.\n\n" +
			"Managing the configuration needs a superuser API token or the permission to change the application configuration.",
		Attributes: map[string]schema.Attribute{
			"id": schema.Int64Attribute{
				MarkdownDescription: "ID of the configuration in Paperless-ngx (always `1`).",
				Computed:            true,
				PlanModifiers:       []planmodifier.Int64{int64planmodifier.UseStateForUnknown()},
			},
			"externally_configured_variables": schema.SetAttribute{
				MarkdownDescription: "Names of all `PAPERLESS_*` environment variables set on the Paperless-ngx server (not their values), " +
					"including ones that have nothing to do with the settings here. A setting stored here overrides its variable.",
				ElementType:   types.StringType,
				Computed:      true,
				PlanModifiers: []planmodifier.Set{setplanmodifier.UseStateForUnknown()},
			},
			"app_logo": schema.StringAttribute{
				MarkdownDescription: "URL of the logo uploaded in the web UI, null when there is none. Read-only: a logo is a file upload, " +
					"which this resource does not manage (upload or remove it in the web UI); destroying the resource keeps it. " +
					"A logo set with `PAPERLESS_APP_LOGO` is not shown here.",
				Computed:      true,
				PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},

			// OCR (Tesseract through OCRmyPDF)
			"output_type": configEnum("output_type", "PDF type of the archived version of documents (OCRmyPDF `--output-type`). "+
				"E-mails converted to PDF always use `PAPERLESS_OCR_OUTPUT_TYPE`.", "`pdfa`",
				"pdf", "pdfa", "pdfa-1", "pdfa-2", "pdfa-3"),
			"pages": configInt("pages", "Number of pages to OCR, counted from the first page.", "all pages", 32767),
			"language": configString("language", "Languages Tesseract uses for OCR: three-letter codes joined with `+`, "+
				"for example `deu+eng` (the language data must be installed). The document classifier and the full-text search keep "+
				"using `PAPERLESS_OCR_LANGUAGE`.", "`eng`", 32),
			"mode": configEnum("mode", "OCR mode: `auto` OCRs documents that have no text yet, `force` rasterizes and OCRs all pages, "+
				"`redo` replaces existing OCR text, `off` never runs OCR.", "`auto`",
				"auto", "force", "redo", "off"),
			"archive_file_generation": configEnum("archive_file_generation", "When Paperless-ngx creates an archived PDF version of a document.", "`auto`",
				"auto", "always", "never"),
			"image_dpi":     configInt("image_dpi", "DPI assumed for images that do not specify it.", "", 32767),
			"unpaper_clean": configEnum("unpaper_clean", "How unpaper cleans pages before OCR.", "`clean`", "clean", "clean-final", "none"),
			"deskew":        configBool("deskew", "Whether to straighten skewed pages.", "`true`"),
			"rotate_pages":  configBool("rotate_pages", "Whether to rotate pages to the upright orientation.", "`true`"),
			"rotate_pages_threshold": configFloat("rotate_pages_threshold", "Confidence threshold for rotating pages (`rotate_pages`); "+
				"lower values rotate more pages. `0` counts as not set.", "`12`", 0),
			"max_image_pixels": configFloat("max_image_pixels", "Maximum size of images in pixels, as protection against decompression bombs. "+
				"`0` counts as not set.", "", 0),
			"color_conversion_strategy": configEnum("color_conversion_strategy", "Ghostscript color conversion strategy for archived PDFs.", "`RGB`",
				"LeaveColorUnchanged", "RGB", "UseDeviceIndependentColor", "Gray", "CMYK"),
			"user_args": userArgs,

			// Application
			"app_title": configString("app_title", "Title of the application in the web UI and the browser tab.", "`Paperless-ngx`", 48),

			// Barcodes
			"barcodes_enabled": configBool("barcodes_enabled", "Whether to detect barcodes, which splits documents on separator pages "+
				"(`barcode_string`).", "`false`"),
			"barcode_enable_tiff_support": configBool("barcode_enable_tiff_support", "Whether to detect barcodes in TIFF images, too.", "`false`"),
			"barcode_string":              configString("barcode_string", "Barcode value that marks a separator page.", "`PATCHT`", 32),
			"barcode_retain_split_pages":  configBool("barcode_retain_split_pages", "Whether to keep separator pages in the split documents.", "`false`"),
			"barcode_enable_asn": configBool("barcode_enable_asn", "Whether to set the archive serial number (ASN) of a document from a "+
				"barcode starting with `barcode_asn_prefix`.", "`false`"),
			"barcode_asn_prefix": configString("barcode_asn_prefix", "Prefix of ASN barcodes.", "`ASN`", 32),
			"barcode_upscale":    configFloat("barcode_upscale", "Factor by which images are upscaled before barcode detection, at least `1`.", "no upscaling", 1),
			"barcode_dpi":        configInt("barcode_dpi", "Resolution at which PDF pages are rendered for barcode detection.", "`300`", 32767),
			"barcode_max_pages":  configInt("barcode_max_pages", "Maximum number of pages searched for barcodes.", "all pages", 32767),
			"barcode_enable_tag": configBool("barcode_enable_tag", "Whether to assign tags from barcodes that match `barcode_tag_mapping`.", "`false`"),
			"barcode_tag_mapping": schema.MapAttribute{
				MarkdownDescription: configDescription("barcode_tag_mapping", "Tag barcodes: maps regular expressions, matched case-insensitively "+
					"against barcode values, to the name of the tag to assign, which may refer to groups of the expression, for example "+
					"`{ \"TAG:(.*)\" = \"\\\\g<1>\" }`. The first matching expression wins and a map keeps no order, so the expressions "+
					"should not overlap. An empty map counts as not set.", "`{\"TAG:(.*)\": \"\\\\g<1>\"}`"),
				ElementType: types.StringType,
				Optional:    true,
			},
			"barcode_tag_split": configBool("barcode_tag_split", "Whether tag barcodes also split documents, like separator pages.", "`false`"),
			"barcode_store_values": configBool("barcode_store_values", "Whether to store the values of detected barcodes with the document.",
				"`false`"),

			// Remote OCR
			"remote_ocr_engine": configEnum("remote_ocr_engine", "Remote OCR engine: `azureai` is Azure AI Document Intelligence.", "none",
				"azureai"),
			"remote_ocr_api_key_wo":         remoteOCRKey,
			"remote_ocr_api_key_wo_version": remoteOCRKeyVersion,
			"remote_ocr_endpoint":           configEndpoint("remote_ocr_endpoint", "Endpoint of the remote OCR engine."),
			"remote_ocr_mode": configEnum("remote_ocr_mode", "Which documents the remote OCR engine processes: `always` all supported "+
				"documents, `workflow_only` only those for which a workflow enables it.", "`always`", "always", "workflow_only"),

			// AI
			"ai_enabled": configBool("ai_enabled", "Whether the AI features are enabled. With an embedding backend, enabling them makes "+
				"Paperless-ngx build its AI index, which sends the documents to the embedding backend.", "`false`"),
			"llm_embedding_backend": configEnum("llm_embedding_backend", "Backend that computes the embeddings of the AI index: "+
				"`openai-like` is an OpenAI-compatible API.", "none", "openai-like", "huggingface", "ollama"),
			"llm_embedding_model":              configString("llm_embedding_model", "Name of the embedding model.", "", 128),
			"llm_embedding_api_key_wo":         embeddingKey,
			"llm_embedding_api_key_wo_version": embeddingKeyVersion,
			"llm_embedding_endpoint":           configEndpoint("llm_embedding_endpoint", "Endpoint of the embedding backend."),
			"llm_embedding_chunk_size": configInt("llm_embedding_chunk_size", "Size of the chunks documents are split into for embedding.",
				"`1024`", 32767),
			"llm_context_size": configInt("llm_context_size", "Context size of the LLM in tokens.", "`8192`", 2147483647),
			"llm_backend": configEnum("llm_backend", "LLM backend: `openai-like` is an OpenAI-compatible API.", "none",
				"openai-like", "ollama"),
			"llm_model":              configString("llm_model", "Name of the LLM.", "", 128),
			"llm_api_key_wo":         llmKey,
			"llm_api_key_wo_version": llmKeyVersion,
			"llm_endpoint":           configEndpoint("llm_endpoint", "Endpoint of the LLM backend."),
			"llm_output_language":    configString("llm_output_language", "Language the LLM answers in.", "", 32),
			"llm_request_timeout":    configInt("llm_request_timeout", "Timeout of LLM requests in seconds.", "`120`", 32767),
		},
	}
}

func (r *configResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	client, diags := clientFromProviderData(req.ProviderData)
	resp.Diagnostics.Append(diags...)
	r.client = client
}

// ModifyPlan warns about settings the plan sets or changes while their
// environment variable is set: the stored value wins, so the variable no
// longer has an effect on that setting. On create it also warns about the
// stored settings that adopting the configuration clears; it reads the
// configuration for both, best effort.
func (r *configResource) ModifyPlan(ctx context.Context, req resource.ModifyPlanRequest, resp *resource.ModifyPlanResponse) {
	if req.Plan.Raw.IsNull() {
		return
	}
	var plan configModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	var prior *configModel
	var envVars []string
	if !req.State.Raw.IsNull() {
		var state configModel
		resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
		if resp.Diagnostics.HasError() {
			return
		}
		prior = &state
		envVars, _ = stringSetToSlice(ctx, state.ExternallyConfiguredVariables)
	} else {
		if r.client == nil {
			return
		}
		cfg, err := api.GetConfig(ctx, r.client)
		if err != nil {
			// Also when the row is missing: Create lets Paperless-ngx recreate it empty.
			tflog.Debug(ctx, "reading the configuration to plan its adoption", map[string]any{"error": err.Error()})
			return
		}
		envVars = cfg.ExternallyConfiguredVariables
		existing, diags := configFromAPI(ctx, cfg, configModel{})
		if !diags.HasError() {
			if cleared := configClearedSettings(existing, plan); len(cleared) > 0 {
				resp.Diagnostics.AddWarning("Stored settings will be cleared",
					fmt.Sprintf("Paperless-ngx has settings stored that are not in the Terraform configuration: %s. Creating "+
						"paperless_config adopts the existing configuration and clears them, so Paperless-ngx falls back to their "+
						"environment variables or defaults. To see their values in a plan, import the configuration first.",
						strings.Join(cleared, ", ")))
			}
		}
	}
	for _, w := range configEnvVarWarnings(plan, prior, envVars) {
		resp.Diagnostics.AddAttributeWarning(path.Root(w.Attribute), "Setting overrides an environment variable",
			fmt.Sprintf("Paperless-ngx has the environment variable %s set. The value of %s is stored in the database and takes "+
				"precedence, so %s no longer has an effect on this setting.", w.EnvVar, w.Attribute, w.EnvVar))
	}
}

// writeConfig writes the plan (with the API keys from config) and returns
// the new state. The computed attributes keep their planned values when
// known, so a change on the server since the plan (a new environment
// variable, an uploaded logo) does not fail the apply; the next refresh
// picks it up.
func (r *configResource) writeConfig(ctx context.Context, id int64, plan, config configModel, prior *configModel) (configModel, diag.Diagnostics) {
	body, diags := plan.toRequest(ctx, config, prior)
	if diags.HasError() {
		return configModel{}, diags
	}
	cfg, err := api.UpdateConfig(ctx, r.client, id, body)
	if err != nil {
		diags.AddError("Error writing configuration", fmt.Sprintf("Could not write the Paperless-ngx configuration: %s", err))
		return configModel{}, diags
	}
	state, d := configFromAPI(ctx, cfg, plan)
	diags.Append(d...)
	if !plan.ExternallyConfiguredVariables.IsUnknown() {
		state.ExternallyConfiguredVariables = plan.ExternallyConfiguredVariables
	}
	if !plan.AppLogo.IsUnknown() {
		state.AppLogo = plan.AppLogo
	}
	return state, diags
}

// Create adopts the configuration: the API cannot create it, so it writes
// the plan into the existing row (recreated first if it was deleted).
func (r *configResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan, config configModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.Config.Get(ctx, &config)...)
	if resp.Diagnostics.HasError() {
		return
	}
	existing, err := api.EnsureConfig(ctx, r.client)
	if err != nil {
		resp.Diagnostics.AddError("Error reading configuration", fmt.Sprintf("Could not read the Paperless-ngx configuration: %s", err))
		return
	}
	state, diags := r.writeConfig(ctx, existing.ID, plan, config, nil)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, state)...)
}

func (r *configResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state configModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	cfg, err := api.GetConfig(ctx, r.client)
	if errors.Is(err, api.ErrNotFound) {
		// The row was deleted through the API; the next apply adopts the
		// row Paperless-ngx recreates.
		resp.State.RemoveResource(ctx)
		return
	}
	if err != nil {
		resp.Diagnostics.AddError("Error reading configuration", fmt.Sprintf("Could not read the Paperless-ngx configuration: %s", err))
		return
	}
	newState, diags := configFromAPI(ctx, cfg, state)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, newState)...)
}

func (r *configResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan, state, config configModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	resp.Diagnostics.Append(req.Config.Get(ctx, &config)...)
	if resp.Diagnostics.HasError() {
		return
	}
	newState, diags := r.writeConfig(ctx, state.ID.ValueInt64(), plan, config, &state)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, newState)...)
}

// Delete resets every setting to null (the configuration itself cannot be
// deleted); the logo is kept.
func (r *configResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state configModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	body, diags := configModel{}.toRequest(ctx, configModel{}, nil)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	if _, err := api.UpdateConfig(ctx, r.client, state.ID.ValueInt64(), body); err != nil && !api.IsNotFound(err) {
		resp.Diagnostics.AddError("Error resetting configuration", fmt.Sprintf("Could not reset the Paperless-ngx configuration: %s", err))
	}
}

// ImportState accepts the ID of the configuration, which is always 1; the
// error names the actual ID if it is not.
func (r *configResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	id, err := parseImportID(req.ID)
	if err != nil {
		resp.Diagnostics.AddError("Invalid import ID", err.Error())
		return
	}
	cfg, err := api.GetConfig(ctx, r.client)
	if err != nil {
		resp.Diagnostics.AddError("Error reading configuration", fmt.Sprintf("Could not read the Paperless-ngx configuration: %s", err))
		return
	}
	if cfg.ID != id {
		resp.Diagnostics.AddError("Invalid import ID",
			fmt.Sprintf("Paperless-ngx keeps its configuration with ID %d, not %d. Import it with ID %d.", cfg.ID, id, cfg.ID))
		return
	}
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), id)...)
}
