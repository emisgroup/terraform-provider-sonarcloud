package sonarcloud

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"

	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/boolplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringdefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

var (
	_ resource.Resource                   = &resourceOrganizationSettings{}
	_ resource.ResourceWithConfigure      = &resourceOrganizationSettings{}
	_ resource.ResourceWithImportState    = &resourceOrganizationSettings{}
	_ resource.ResourceWithValidateConfig = &resourceOrganizationSettings{}
	_ resource.Resource                   = &resourceOrganizationContact{}
	_ resource.ResourceWithConfigure      = &resourceOrganizationContact{}
	_ resource.ResourceWithImportState    = &resourceOrganizationContact{}
)

// OrganizationSettings

type OrganizationSettings struct {
	ID                    types.String `tfsdk:"id"`
	Name                  types.String `tfsdk:"name"`
	Description           types.String `tfsdk:"description"`
	URL                   types.String `tfsdk:"url"`
	NewProjectPrivate     types.Bool   `tfsdk:"new_project_private"`
	OnlyPrivateProjects   types.Bool   `tfsdk:"only_private_projects"`
	DefaultLeakPeriod     types.String `tfsdk:"default_leak_period"`
	DefaultLeakPeriodType types.String `tfsdk:"default_leak_period_type"`
}

type v2OrganizationPatch struct {
	Name                  *string `json:"name,omitempty"`
	Description           *string `json:"description,omitempty"`
	URL                   *string `json:"url,omitempty"`
	NewProjectPrivate     *bool   `json:"newProjectPrivate,omitempty"`
	OnlyPrivateProjects   *bool   `json:"onlyPrivateProjects,omitempty"`
	DefaultLeakPeriod     *string `json:"defaultLeakPeriod,omitempty"`
	DefaultLeakPeriodType *string `json:"defaultLeakPeriodType,omitempty"`
}

type v2Organization struct {
	ID                    string `json:"id"`
	Key                   string `json:"key"`
	Name                  string `json:"name"`
	Description           string `json:"description"`
	URL                   string `json:"url"`
	NewProjectPrivate     bool   `json:"newProjectPrivate"`
	OnlyPrivateProjects   bool   `json:"onlyPrivateProjects"`
	DefaultLeakPeriod     string `json:"defaultLeakPeriod"`
	DefaultLeakPeriodType string `json:"defaultLeakPeriodType"`
}

func NewOrganizationSettingsResource() resource.Resource {
	return &resourceOrganizationSettings{}
}

type resourceOrganizationSettings struct {
	v2Base
}

func (r *resourceOrganizationSettings) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_organization_settings"
}

func optionalComputedString(description string) schema.StringAttribute {
	return schema.StringAttribute{
		Description:   description + " Left unchanged when not set.",
		Optional:      true,
		Computed:      true,
		PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
	}
}

func optionalComputedBool(description string) schema.BoolAttribute {
	return schema.BoolAttribute{
		Description:   description + " Left unchanged when not set.",
		Optional:      true,
		Computed:      true,
		PlanModifiers: []planmodifier.Bool{boolplanmodifier.UseStateForUnknown()},
	}
}

func (r *resourceOrganizationSettings) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	leakType := optionalComputedString("How new code is defined by default: `previous_version`, `days` or `date`.")
	leakType.Validators = []validator.String{allowedOptions("previous_version", "days", "date")}
	resp.Schema = schema.Schema{
		Description: "This resource manages the settings of the provider's organization using the SonarCloud Web API v2 " +
			"(`PATCH /organizations/organizations/{id}`). There is only one instance per organization. " +
			"Destroying the resource only removes it from the Terraform state; the settings are left as they are.",
		Attributes: map[string]schema.Attribute{
			"id":                       computedIDAttribute("The key of the organization."),
			"name":                     optionalComputedString("The display name of the organization."),
			"description":              optionalComputedString("The description of the organization."),
			"url":                      optionalComputedString("The URL of the organization's website."),
			"new_project_private":      optionalComputedBool("Whether new projects are private by default."),
			"only_private_projects":    optionalComputedBool("Whether only private projects can be created."),
			"default_leak_period":      optionalComputedString("The default new code period value, for example the number of days or a date, depending on `default_leak_period_type`. Must be set together with `default_leak_period_type`."),
			"default_leak_period_type": leakType,
		},
	}
}

func (r *resourceOrganizationSettings) ValidateConfig(ctx context.Context, req resource.ValidateConfigRequest, resp *resource.ValidateConfigResponse) {
	var period, periodType types.String
	resp.Diagnostics.Append(req.Config.GetAttribute(ctx, path.Root("default_leak_period"), &period)...)
	resp.Diagnostics.Append(req.Config.GetAttribute(ctx, path.Root("default_leak_period_type"), &periodType)...)
	if resp.Diagnostics.HasError() || period.IsUnknown() || periodType.IsUnknown() {
		return
	}
	if period.IsNull() != periodType.IsNull() {
		resp.Diagnostics.AddAttributeError(path.Root("default_leak_period"), "Incomplete new code period",
			"`default_leak_period` and `default_leak_period_type` must be set together.")
	}
}

func (m *OrganizationSettings) set(v v2Organization) {
	m.ID = types.StringValue(v.Key)
	m.Name = types.StringValue(v.Name)
	m.Description = types.StringValue(v.Description)
	m.URL = types.StringValue(v.URL)
	m.NewProjectPrivate = types.BoolValue(v.NewProjectPrivate)
	m.OnlyPrivateProjects = types.BoolValue(v.OnlyPrivateProjects)
	m.DefaultLeakPeriod = types.StringValue(v.DefaultLeakPeriod)
	m.DefaultLeakPeriodType = types.StringValue(v.DefaultLeakPeriodType)
}

// patch applies the configured settings and returns the resulting organization.
func (r *resourceOrganizationSettings) patch(plan OrganizationSettings) (v2Organization, error) {
	var out v2Organization
	orgID, err := r.p.v2.OrganizationID()
	if err != nil {
		return out, err
	}
	body := v2OrganizationPatch{
		Name:                strPtr(plan.Name),
		Description:         strPtr(plan.Description),
		URL:                 strPtr(plan.URL),
		NewProjectPrivate:   boolPtr(plan.NewProjectPrivate),
		OnlyPrivateProjects: boolPtr(plan.OnlyPrivateProjects),
	}
	// The API expects the new code period as a pair, and the organization may not have one yet.
	if period, periodType := plan.DefaultLeakPeriod.ValueString(), plan.DefaultLeakPeriodType.ValueString(); period != "" && periodType != "" {
		body.DefaultLeakPeriod = &period
		body.DefaultLeakPeriodType = &periodType
	}
	err = r.p.v2.do(http.MethodPatch, "/organizations/organizations/"+url.PathEscape(orgID), nil, body, &out)
	return out, err
}

func (r *resourceOrganizationSettings) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	if !checkConfigured(r.p, &resp.Diagnostics) {
		return
	}
	var plan OrganizationSettings
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	out, err := r.patch(plan)
	if err != nil {
		addV2Error(&resp.Diagnostics, "Could not update the organization settings", err)
		return
	}
	plan.set(out)
	resp.Diagnostics.Append(resp.State.Set(ctx, plan)...)
}

func (r *resourceOrganizationSettings) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state OrganizationSettings
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if state.ID.ValueString() != r.p.organization {
		resp.Diagnostics.AddError("Organization mismatch",
			fmt.Sprintf("The resource belongs to organization %q but the provider is configured for %q.", state.ID.ValueString(), r.p.organization))
		return
	}

	orgID, err := r.p.v2.OrganizationID()
	if err != nil {
		resp.Diagnostics.AddError("Could not resolve organization", err.Error())
		return
	}
	var out v2Organization
	err = r.p.v2.do(http.MethodGet, "/organizations/organizations/"+url.PathEscape(orgID), nil, nil, &out)
	if errors.Is(err, errV2NotFound) {
		resp.State.RemoveResource(ctx)
		return
	}
	if err != nil {
		addV2Error(&resp.Diagnostics, "Could not read the organization settings", err)
		return
	}
	state.set(out)
	resp.Diagnostics.Append(resp.State.Set(ctx, state)...)
}

func (r *resourceOrganizationSettings) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan OrganizationSettings
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	out, err := r.patch(plan)
	if err != nil {
		addV2Error(&resp.Diagnostics, "Could not update the organization settings", err)
		return
	}
	plan.set(out)
	resp.Diagnostics.Append(resp.State.Set(ctx, plan)...)
}

func (r *resourceOrganizationSettings) Delete(ctx context.Context, _ resource.DeleteRequest, resp *resource.DeleteResponse) {
	resp.State.RemoveResource(ctx)
}

func (r *resourceOrganizationSettings) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	resource.ImportStatePassthroughID(ctx, path.Root("id"), req, resp)
}

// OrganizationContact

type OrganizationContact struct {
	ID          types.String `tfsdk:"id"`
	Email       types.String `tfsdk:"email"`
	ContactType types.String `tfsdk:"contact_type"`
}

type v2Contact struct {
	ID             string `json:"id,omitempty"`
	OrganizationID string `json:"organizationId,omitempty"`
	Email          string `json:"email"`
	ContactType    string `json:"contactType,omitempty"`
}

func NewOrganizationContactResource() resource.Resource {
	return &resourceOrganizationContact{}
}

type resourceOrganizationContact struct {
	v2Base
}

func (r *resourceOrganizationContact) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_organization_contact"
}

func (r *resourceOrganizationContact) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "This resource manages a contact of the provider's organization, such as the security contact, " +
			"using the SonarCloud Web API v2 (`/organizations/contacts`).",
		Attributes: map[string]schema.Attribute{
			"id": computedIDAttribute("The UUID of the contact."),
			"email": schema.StringAttribute{
				Description: "The email address of the contact.",
				Required:    true,
			},
			"contact_type": schema.StringAttribute{
				Description:   "The type of contact. Only `security` is supported. Defaults to `security`.",
				Optional:      true,
				Computed:      true,
				Default:       stringdefault.StaticString("security"),
				Validators:    []validator.String{allowedOptions("security")},
				PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()},
			},
		},
	}
}

func (m *OrganizationContact) set(v v2Contact) {
	m.ID = types.StringValue(v.ID)
	m.Email = types.StringValue(v.Email)
	m.ContactType = types.StringValue(v.ContactType)
}

func (r *resourceOrganizationContact) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	if !checkConfigured(r.p, &resp.Diagnostics) {
		return
	}
	var plan OrganizationContact
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	orgUUID, ok := resolveOrganizationUUID(r.p.v2, &resp.Diagnostics)
	if !ok {
		return
	}

	body := v2Contact{OrganizationID: orgUUID, Email: plan.Email.ValueString(), ContactType: plan.ContactType.ValueString()}
	var out v2Contact
	if err := r.p.v2.do(http.MethodPost, "/organizations/contacts", nil, body, &out); err != nil {
		addV2Error(&resp.Diagnostics, "Could not create the organization contact", err)
		return
	}
	plan.set(out)
	resp.Diagnostics.Append(resp.State.Set(ctx, plan)...)
}

func (r *resourceOrganizationContact) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state OrganizationContact
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	var out v2Contact
	err := r.p.v2.do(http.MethodGet, "/organizations/contacts/"+url.PathEscape(state.ID.ValueString()), nil, nil, &out)
	if errors.Is(err, errV2NotFound) {
		resp.State.RemoveResource(ctx)
		return
	}
	if err != nil {
		addV2Error(&resp.Diagnostics, "Could not read the organization contact", err)
		return
	}
	state.set(out)
	resp.Diagnostics.Append(resp.State.Set(ctx, state)...)
}

func (r *resourceOrganizationContact) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan, state OrganizationContact
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	var out v2Contact
	body := v2Contact{Email: plan.Email.ValueString()}
	if err := r.p.v2.do(http.MethodPatch, "/organizations/contacts/"+url.PathEscape(state.ID.ValueString()), nil, body, &out); err != nil {
		addV2Error(&resp.Diagnostics, "Could not update the organization contact", err)
		return
	}
	plan.set(out)
	resp.Diagnostics.Append(resp.State.Set(ctx, plan)...)
}

func (r *resourceOrganizationContact) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state OrganizationContact
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	v2Delete(ctx, r.p.v2, "/organizations/contacts/"+url.PathEscape(state.ID.ValueString()), resp, "organization contact")
}

func (r *resourceOrganizationContact) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	resource.ImportStatePassthroughID(ctx, path.Root("id"), req, resp)
}
