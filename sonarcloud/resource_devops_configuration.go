package sonarcloud

import (
	"context"
	"errors"
	"net/http"
	"net/url"

	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

var (
	_ resource.Resource                = &resourceGithubConfiguration{}
	_ resource.ResourceWithConfigure   = &resourceGithubConfiguration{}
	_ resource.ResourceWithImportState = &resourceGithubConfiguration{}
	_ resource.Resource                = &resourceGitlabConfiguration{}
	_ resource.ResourceWithConfigure   = &resourceGitlabConfiguration{}
	_ resource.ResourceWithImportState = &resourceGitlabConfiguration{}
	_ resource.Resource                = &resourceAzureConfiguration{}
	_ resource.ResourceWithConfigure   = &resourceAzureConfiguration{}
	_ resource.ResourceWithImportState = &resourceAzureConfiguration{}
)

const writeOnlyNote = " The API never returns this value, so it is kept as configured and changes made outside Terraform are not detected."

func sensitiveString(description string, required bool) schema.StringAttribute {
	return schema.StringAttribute{
		Description: description + writeOnlyNote,
		Required:    required,
		Optional:    !required,
		Sensitive:   true,
	}
}

// GithubConfiguration

// The API also accepts enabled, clientId, clientSecret, synchronizeGroups, allowedOrganizations, provisioningType,
// allowUsersToSignUp, projectVisibility and userConsentRequiredAfterUpgrade for compatibility with SonarQube Server, but
// SonarCloud neither persists nor uses them, so they are not part of the schema.
type GithubConfiguration struct {
	ID             types.String `tfsdk:"id"`
	OrganizationID types.String `tfsdk:"organization_id"`
	ApplicationID  types.String `tfsdk:"application_id"`
	PrivateKey     types.String `tfsdk:"private_key"`
	APIURL         types.String `tfsdk:"api_url"`
	WebURL         types.String `tfsdk:"web_url"`
	DopFlavor      types.String `tfsdk:"dop_flavor"`
	InstallationID types.String `tfsdk:"installation_id"`
	WebhookSecret  types.String `tfsdk:"webhook_secret"`
	TenantSlug     types.String `tfsdk:"tenant_slug"`
	ErrorMessage   types.String `tfsdk:"error_message"`
}

// v2GithubConfigurationRequest is used for both POST and PATCH.
type v2GithubConfigurationRequest struct {
	OrganizationID string  `json:"organizationId,omitempty"`
	DopFlavor      string  `json:"dopFlavor,omitempty"`
	InstallationID string  `json:"installationId,omitempty"`
	Enabled        bool    `json:"enabled"`
	ApplicationID  string  `json:"applicationId"`
	PrivateKey     string  `json:"privateKey"`
	APIURL         string  `json:"apiUrl"`
	WebURL         string  `json:"webUrl"`
	WebhookSecret  *string `json:"webhookSecret,omitempty"`
	TenantSlug     *string `json:"tenantSlug,omitempty"`
}

type v2GithubConfiguration struct {
	ID             string `json:"id"`
	OrganizationID string `json:"organizationId"`
	ApplicationID  string `json:"applicationId"`
	APIURL         string `json:"apiUrl"`
	WebURL         string `json:"webUrl"`
	TenantSlug     string `json:"tenantSlug"`
	ErrorMessage   string `json:"errorMessage"`
}

func NewGithubConfigurationResource() resource.Resource {
	return &resourceGithubConfiguration{}
}

type resourceGithubConfiguration struct {
	v2Base
}

func (r *resourceGithubConfiguration) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_github_configuration"
}

func (r *resourceGithubConfiguration) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "This resource manages the GitHub App configuration (DevOps platform binding) of the provider's organization, " +
			"for GitHub Enterprise Cloud with data residency, GitHub Enterprise Server or a custom GitHub.com app, " +
			"using the SonarCloud Web API v2 (`/github-configurations`). Secrets are never returned by the API, so after an import " +
			"they must be set in the configuration and are applied on the next update.",
		Attributes: map[string]schema.Attribute{
			"id":              computedIDAttribute("The ID of the GitHub configuration."),
			"organization_id": computedIDAttribute("The UUID of the organization."),
			"application_id": schema.StringAttribute{
				Description: "The ID of the GitHub App.",
				Required:    true,
			},
			"private_key": sensitiveString("The private key of the GitHub App, in PEM format.", true),
			"api_url": schema.StringAttribute{
				Description: "The URL of the GitHub API, for example `https://api.bobco.ghe.com`.",
				Required:    true,
			},
			"web_url": schema.StringAttribute{
				Description: "The URL of the GitHub web UI, for example `https://bobco.ghe.com`.",
				Required:    true,
			},
			"dop_flavor": schema.StringAttribute{
				Description:   "The GitHub flavor: `GITHUB_GHEC_DR`, `GITHUB_GHES` or `GITHUB_COM_CUSTOM_APP`." + writeOnlyNote,
				Required:      true,
				Validators:    []validator.String{allowedOptions("GITHUB_GHEC_DR", "GITHUB_GHES", "GITHUB_COM_CUSTOM_APP")},
				PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()},
			},
			"installation_id": schema.StringAttribute{
				Description: "The ID of the GitHub App installation. Required by the API to update an existing configuration." + writeOnlyNote,
				Optional:    true,
			},
			"webhook_secret": sensitiveString("The webhook secret of the GitHub App.", false),
			"tenant_slug": schema.StringAttribute{
				Description: "The GitHub Enterprise tenant slug, for example `bobco` for `https://api.bobco.ghe.com`. " +
					"Required for `GITHUB_GHEC_DR` and `GITHUB_GHES`.",
				Optional: true,
			},
			"error_message": schema.StringAttribute{
				Description: "The error reported for the configuration, if any.",
				Computed:    true,
			},
		},
	}
}

func (m *GithubConfiguration) body() v2GithubConfigurationRequest {
	return v2GithubConfigurationRequest{
		Enabled:       true,
		ApplicationID: m.ApplicationID.ValueString(),
		PrivateKey:    m.PrivateKey.ValueString(),
		APIURL:        m.APIURL.ValueString(),
		WebURL:        m.WebURL.ValueString(),
		WebhookSecret: strPtr(m.WebhookSecret),
		TenantSlug:    strPtr(m.TenantSlug),
	}
}

// set copies the values returned by the API; write-only attributes keep their configured values.
func (m *GithubConfiguration) set(v v2GithubConfiguration) {
	m.ID = types.StringValue(v.ID)
	m.OrganizationID = types.StringValue(v.OrganizationID)
	m.ApplicationID = types.StringValue(v.ApplicationID)
	m.APIURL = types.StringValue(v.APIURL)
	m.WebURL = types.StringValue(v.WebURL)
	m.TenantSlug = keepNullString(v.TenantSlug, m.TenantSlug)
	m.ErrorMessage = types.StringValue(v.ErrorMessage)
}

func (r *resourceGithubConfiguration) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	if !checkConfigured(r.p, &resp.Diagnostics) {
		return
	}
	var plan GithubConfiguration
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	orgUUID, ok := resolveOrganizationUUID(r.p.v2, &resp.Diagnostics)
	if !ok {
		return
	}
	body := plan.body()
	body.OrganizationID = orgUUID
	body.DopFlavor = plan.DopFlavor.ValueString()

	var out v2GithubConfiguration
	if err := r.p.v2.do(http.MethodPost, "/github-configurations", nil, body, &out); err != nil {
		addV2Error(&resp.Diagnostics, "Could not create the GitHub configuration", err)
		return
	}
	plan.set(out)
	resp.Diagnostics.Append(resp.State.Set(ctx, plan)...)
}

func (r *resourceGithubConfiguration) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state GithubConfiguration
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	var out v2GithubConfiguration
	err := r.p.v2.do(http.MethodGet, "/github-configurations/"+url.PathEscape(state.ID.ValueString()), nil, nil, &out)
	if errors.Is(err, errV2NotFound) {
		resp.State.RemoveResource(ctx)
		return
	}
	if err != nil {
		addV2Error(&resp.Diagnostics, "Could not read the GitHub configuration", err)
		return
	}
	state.set(out)
	resp.Diagnostics.Append(resp.State.Set(ctx, state)...)
}

func (r *resourceGithubConfiguration) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan, state GithubConfiguration
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if plan.InstallationID.ValueString() == "" {
		resp.Diagnostics.AddAttributeError(path.Root("installation_id"), "Missing installation_id",
			"The SonarCloud API requires the GitHub App installation ID to update a GitHub configuration.")
		return
	}
	body := plan.body()
	body.InstallationID = plan.InstallationID.ValueString()

	var out v2GithubConfiguration
	if err := r.p.v2.mergePatch("/github-configurations/"+url.PathEscape(state.ID.ValueString()), body, &out); err != nil {
		addV2Error(&resp.Diagnostics, "Could not update the GitHub configuration", err)
		return
	}
	plan.set(out)
	resp.Diagnostics.Append(resp.State.Set(ctx, plan)...)
}

func (r *resourceGithubConfiguration) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state GithubConfiguration
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	v2Delete(ctx, r.p.v2, "/github-configurations/"+url.PathEscape(state.ID.ValueString()), resp, "GitHub configuration")
}

func (r *resourceGithubConfiguration) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	importParts(ctx, req, resp, "<id>,<dop_flavor>", "id", "dop_flavor")
}

// GitlabConfiguration

type GitlabConfiguration struct {
	ID                  types.String `tfsdk:"id"`
	OrganizationID      types.String `tfsdk:"organization_id"`
	APIURL              types.String `tfsdk:"api_url"`
	WebURL              types.String `tfsdk:"web_url"`
	PersonalAccessToken types.String `tfsdk:"personal_access_token"`
	Group               types.String `tfsdk:"group"`
}

type v2GitlabConfigurationRequest struct {
	OrganizationID      string  `json:"organizationId,omitempty"`
	APIURL              string  `json:"apiUrl"`
	WebURL              string  `json:"webUrl"`
	PersonalAccessToken *string `json:"personalAccessToken,omitempty"`
	Group               string  `json:"group,omitempty"`
}

type v2GitlabConfiguration struct {
	ID             string `json:"id"`
	OrganizationID string `json:"organizationId"`
	APIURL         string `json:"apiUrl"`
	WebURL         string `json:"webUrl"`
}

func NewGitlabConfigurationResource() resource.Resource {
	return &resourceGitlabConfiguration{}
}

type resourceGitlabConfiguration struct {
	v2Base
}

func (r *resourceGitlabConfiguration) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_gitlab_configuration"
}

func (r *resourceGitlabConfiguration) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "This resource manages the GitLab Self-Managed configuration of the provider's organization " +
			"using the SonarCloud Web API v2 (`/gitlab-configurations`).",
		Attributes: map[string]schema.Attribute{
			"id":              computedIDAttribute("The ID of the GitLab configuration."),
			"organization_id": computedIDAttribute("The UUID of the organization."),
			"api_url": schema.StringAttribute{
				Description: "The API URL of the GitLab Self-Managed instance, for example `https://gitlab.example.com/api/v4`.",
				Required:    true,
			},
			"web_url": schema.StringAttribute{
				Description: "The web URL of the GitLab Self-Managed instance, for example `https://gitlab.example.com`.",
				Required:    true,
			},
			"personal_access_token": sensitiveString("A GitLab personal access token, used by SonarCloud only to validate connectivity when the configuration is created or updated; it is not persisted.", true),
			"group": schema.StringAttribute{
				Description:   "The GitLab group the organization is bound to." + writeOnlyNote,
				Required:      true,
				PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()},
			},
		},
	}
}

func (m *GitlabConfiguration) set(v v2GitlabConfiguration) {
	m.ID = types.StringValue(v.ID)
	m.OrganizationID = types.StringValue(v.OrganizationID)
	m.APIURL = types.StringValue(v.APIURL)
	m.WebURL = types.StringValue(v.WebURL)
}

func (r *resourceGitlabConfiguration) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	if !checkConfigured(r.p, &resp.Diagnostics) {
		return
	}
	var plan GitlabConfiguration
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	orgUUID, ok := resolveOrganizationUUID(r.p.v2, &resp.Diagnostics)
	if !ok {
		return
	}
	body := v2GitlabConfigurationRequest{
		OrganizationID:      orgUUID,
		APIURL:              plan.APIURL.ValueString(),
		WebURL:              plan.WebURL.ValueString(),
		PersonalAccessToken: strPtr(plan.PersonalAccessToken),
		Group:               plan.Group.ValueString(),
	}
	var out v2GitlabConfiguration
	if err := r.p.v2.do(http.MethodPost, "/gitlab-configurations", nil, body, &out); err != nil {
		addV2Error(&resp.Diagnostics, "Could not create the GitLab configuration", err)
		return
	}
	plan.set(out)
	resp.Diagnostics.Append(resp.State.Set(ctx, plan)...)
}

func (r *resourceGitlabConfiguration) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state GitlabConfiguration
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	var out v2GitlabConfiguration
	err := r.p.v2.do(http.MethodGet, "/gitlab-configurations/"+url.PathEscape(state.ID.ValueString()), nil, nil, &out)
	if errors.Is(err, errV2NotFound) {
		resp.State.RemoveResource(ctx)
		return
	}
	if err != nil {
		addV2Error(&resp.Diagnostics, "Could not read the GitLab configuration", err)
		return
	}
	state.set(out)
	resp.Diagnostics.Append(resp.State.Set(ctx, state)...)
}

func (r *resourceGitlabConfiguration) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan, state GitlabConfiguration
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	body := v2GitlabConfigurationRequest{
		APIURL:              plan.APIURL.ValueString(),
		WebURL:              plan.WebURL.ValueString(),
		PersonalAccessToken: strPtr(plan.PersonalAccessToken),
	}
	var out v2GitlabConfiguration
	if err := r.p.v2.mergePatch("/gitlab-configurations/"+url.PathEscape(state.ID.ValueString()), body, &out); err != nil {
		addV2Error(&resp.Diagnostics, "Could not update the GitLab configuration", err)
		return
	}
	plan.set(out)
	resp.Diagnostics.Append(resp.State.Set(ctx, plan)...)
}

func (r *resourceGitlabConfiguration) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state GitlabConfiguration
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	v2Delete(ctx, r.p.v2, "/gitlab-configurations/"+url.PathEscape(state.ID.ValueString()), resp, "GitLab configuration")
}

func (r *resourceGitlabConfiguration) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	resource.ImportStatePassthroughID(ctx, path.Root("id"), req, resp)
}

// AzureConfiguration

type AzureConfiguration struct {
	ID                          types.String `tfsdk:"id"`
	OrganizationID              types.String `tfsdk:"organization_id"`
	EntraTenantID               types.String `tfsdk:"entra_tenant_id"`
	AzureDevOpsOrganizationName types.String `tfsdk:"azure_devops_organization_name"`
}

type v2AzureConfiguration struct {
	ID                          string `json:"id,omitempty"`
	OrganizationID              string `json:"organizationId"`
	EntraTenantID               string `json:"entraTenantId"`
	AzureDevOpsOrganizationName string `json:"azureDevOpsOrganizationName,omitempty"`
}

func NewAzureConfigurationResource() resource.Resource {
	return &resourceAzureConfiguration{}
}

type resourceAzureConfiguration struct {
	v2Base
}

func (r *resourceAzureConfiguration) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_azure_configuration"
}

func (r *resourceAzureConfiguration) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "This resource manages the Azure DevOps service principal configuration (Microsoft Entra tenant) of the provider's organization " +
			"using the SonarCloud Web API v2 (`/azure-configurations`). The API does not support updates, so any change replaces the configuration.",
		Attributes: map[string]schema.Attribute{
			"id":              computedIDAttribute("The ID of the Azure configuration."),
			"organization_id": computedIDAttribute("The UUID of the organization."),
			"entra_tenant_id": immutableStringAttribute("The Microsoft Entra tenant ID (GUID)."),
			"azure_devops_organization_name": schema.StringAttribute{
				Description:   "The name of the Azure DevOps organization the configuration is created for." + writeOnlyNote,
				Required:      true,
				PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()},
			},
		},
	}
}

func (r *resourceAzureConfiguration) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	if !checkConfigured(r.p, &resp.Diagnostics) {
		return
	}
	var plan AzureConfiguration
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	orgUUID, ok := resolveOrganizationUUID(r.p.v2, &resp.Diagnostics)
	if !ok {
		return
	}
	body := v2AzureConfiguration{
		OrganizationID:              orgUUID,
		EntraTenantID:               plan.EntraTenantID.ValueString(),
		AzureDevOpsOrganizationName: plan.AzureDevOpsOrganizationName.ValueString(),
	}
	var out v2AzureConfiguration
	if err := r.p.v2.do(http.MethodPost, "/azure-configurations", nil, body, &out); err != nil {
		addV2Error(&resp.Diagnostics, "Could not create the Azure configuration", err)
		return
	}
	plan.ID = types.StringValue(out.ID)
	plan.OrganizationID = types.StringValue(out.OrganizationID)
	plan.EntraTenantID = types.StringValue(out.EntraTenantID)
	resp.Diagnostics.Append(resp.State.Set(ctx, plan)...)
}

func (r *resourceAzureConfiguration) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state AzureConfiguration
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	var out v2AzureConfiguration
	err := r.p.v2.do(http.MethodGet, "/azure-configurations/"+url.PathEscape(state.ID.ValueString()), nil, nil, &out)
	if errors.Is(err, errV2NotFound) {
		resp.State.RemoveResource(ctx)
		return
	}
	if err != nil {
		addV2Error(&resp.Diagnostics, "Could not read the Azure configuration", err)
		return
	}
	state.OrganizationID = types.StringValue(out.OrganizationID)
	state.EntraTenantID = types.StringValue(out.EntraTenantID)
	resp.Diagnostics.Append(resp.State.Set(ctx, state)...)
}

func (r *resourceAzureConfiguration) Update(_ context.Context, _ resource.UpdateRequest, resp *resource.UpdateResponse) {
	notUpdatable(resp, "sonarcloud_azure_configuration")
}

func (r *resourceAzureConfiguration) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state AzureConfiguration
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	v2Delete(ctx, r.p.v2, "/azure-configurations/"+url.PathEscape(state.ID.ValueString()), resp, "Azure configuration")
}

func (r *resourceAzureConfiguration) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	importParts(ctx, req, resp, "<id>,<azure_devops_organization_name>", "id", "azure_devops_organization_name")
}
