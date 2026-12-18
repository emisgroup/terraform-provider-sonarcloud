package sonarcloud

import (
	"context"
	"errors"
	"net/http"
	"net/url"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/boolplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/setplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

var (
	_ resource.Resource                = &resourceScopedToken{}
	_ resource.ResourceWithConfigure   = &resourceScopedToken{}
	_ resource.ResourceWithImportState = &resourceScopedToken{}
	_ resource.Resource                = &resourceScopedTokenProjectLink{}
	_ resource.ResourceWithConfigure   = &resourceScopedTokenProjectLink{}
	_ resource.ResourceWithImportState = &resourceScopedTokenProjectLink{}
	_ resource.Resource                = &resourceIPAllowlist{}
	_ resource.ResourceWithConfigure   = &resourceIPAllowlist{}
	_ resource.ResourceWithImportState = &resourceIPAllowlist{}
)

// ScopedToken

type ScopedToken struct {
	ID                          types.String `tfsdk:"id"`
	OrganizationID              types.String `tfsdk:"organization_id"`
	Name                        types.String `tfsdk:"name"`
	Description                 types.String `tfsdk:"description"`
	ExpiresAt                   types.String `tfsdk:"expires_at"`
	RoleAssignments             types.Set    `tfsdk:"role_assignments"`
	AutoGrantProjectPermissions types.Bool   `tfsdk:"auto_grant_project_permissions"`
	Token                       types.String `tfsdk:"token"`
	CreatedAt                   types.String `tfsdk:"created_at"`
}

type ScopedTokenRoleAssignment struct {
	ResourceType types.String `tfsdk:"resource_type"`
	Roles        types.Set    `tfsdk:"roles"`
}

var scopedTokenRoleAssignmentType = types.ObjectType{AttrTypes: map[string]attr.Type{
	"resource_type": types.StringType,
	"roles":         types.SetType{ElemType: types.StringType},
}}

type v2TokenRoleAssignment struct {
	ResourceType string   `json:"resourceType"`
	Roles        []string `json:"roles"`
}

type v2TokenDefinitionRequest struct {
	Name                        string                  `json:"name"`
	Description                 string                  `json:"description,omitempty"`
	OrganizationID              string                  `json:"organizationId"`
	ExpiresAt                   *string                 `json:"expiresAt,omitempty"`
	RoleAssignments             []v2TokenRoleAssignment `json:"roleAssignments,omitempty"`
	AutoGrantProjectPermissions bool                    `json:"autoGrantProjectPermissions"`
}

type v2TokenDefinition struct {
	ID                          string                  `json:"id"`
	Name                        string                  `json:"name"`
	Description                 string                  `json:"description"`
	Token                       string                  `json:"token"`
	OrganizationID              string                  `json:"organizationId"`
	CreatedAt                   string                  `json:"createdAt"`
	ExpiresAt                   *string                 `json:"expiresAt"`
	RoleAssignments             []v2TokenRoleAssignment `json:"roleAssignments"`
	AutoGrantProjectPermissions bool                    `json:"autoGrantProjectPermissions"`
}

func NewScopedTokenResource() resource.Resource {
	return &resourceScopedToken{}
}

type resourceScopedToken struct {
	v2Base
}

func (r *resourceScopedToken) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_scoped_token"
}

func (r *resourceScopedToken) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "This resource manages a scoped organization token (token definition) of the provider's organization " +
			"using the SonarCloud Web API v2 (`/token-definitions`). The API cannot update tokens, so any change replaces the token. " +
			"The token value is only returned when the token is created, so it is not available after an import.",
		Attributes: map[string]schema.Attribute{
			"id":              computedIDAttribute("The UUID of the token definition."),
			"organization_id": computedIDAttribute("The UUID of the organization."),
			"name":            immutableStringAttribute("The name of the token."),
			"description": schema.StringAttribute{
				Description:   "The description of the token.",
				Optional:      true,
				PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()},
			},
			"expires_at": schema.StringAttribute{
				Description: "The expiration date in ISO 8601 format, for example `2026-12-31T00:00:00Z`. The token does not expire when not set. " +
					"The configured value is kept in the state as written.",
				Optional:      true,
				PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()},
			},
			"role_assignments": schema.SetNestedAttribute{
				Description: "The roles granted to the token, grouped by resource type.",
				Optional:    true,
				NestedObject: schema.NestedAttributeObject{
					Attributes: map[string]schema.Attribute{
						"resource_type": schema.StringAttribute{
							Description: "The type of resource the roles apply to: `project` or `organization`.",
							Required:    true,
							Validators:  []validator.String{allowedOptions("project", "organization")},
						},
						"roles": schema.SetAttribute{
							Description: "The roles granted on the resource type: `user`, `scan`, `admin` or `provisioning`.",
							Required:    true,
							ElementType: types.StringType,
							Validators:  []validator.Set{allowedSetOptions("user", "scan", "admin", "provisioning")},
						},
					},
				},
				PlanModifiers: []planmodifier.Set{setplanmodifier.RequiresReplace()},
			},
			"auto_grant_project_permissions": schema.BoolAttribute{
				Description: "Whether the token is automatically granted access to the projects it creates. Requires the organization-level " +
					"`provisioning` role and one or more project-level roles. Defaults to `false`.",
				Optional:      true,
				Computed:      true,
				PlanModifiers: []planmodifier.Bool{boolplanmodifier.RequiresReplace(), boolplanmodifier.UseStateForUnknown()},
			},
			"token": schema.StringAttribute{
				Description:   "The generated token. Only available when the token was created by Terraform.",
				Computed:      true,
				Sensitive:     true,
				PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"created_at": computedIDAttribute("The creation date of the token."),
		},
	}
}

func roleAssignmentsToAPI(ctx context.Context, s types.Set, diags *diag.Diagnostics) []v2TokenRoleAssignment {
	if s.IsNull() || s.IsUnknown() {
		return nil
	}
	var items []ScopedTokenRoleAssignment
	diags.Append(s.ElementsAs(ctx, &items, false)...)
	out := make([]v2TokenRoleAssignment, 0, len(items))
	for _, i := range items {
		out = append(out, v2TokenRoleAssignment{
			ResourceType: i.ResourceType.ValueString(),
			Roles:        setStrings(ctx, i.Roles, diags),
		})
	}
	return out
}

func roleAssignmentsFromAPI(ctx context.Context, items []v2TokenRoleAssignment, prev types.Set, diags *diag.Diagnostics) types.Set {
	if len(items) == 0 && (prev.IsNull() || prev.IsUnknown()) {
		return types.SetNull(scopedTokenRoleAssignmentType)
	}
	values := make([]ScopedTokenRoleAssignment, 0, len(items))
	for _, i := range items {
		values = append(values, ScopedTokenRoleAssignment{
			ResourceType: types.StringValue(i.ResourceType),
			Roles:        stringSet(i.Roles),
		})
	}
	s, d := types.SetValueFrom(ctx, scopedTokenRoleAssignmentType, values)
	diags.Append(d...)
	return s
}

func (m *ScopedToken) set(ctx context.Context, v v2TokenDefinition, diags *diag.Diagnostics) {
	m.ID = types.StringValue(v.ID)
	m.OrganizationID = types.StringValue(v.OrganizationID)
	m.Name = types.StringValue(v.Name)
	m.Description = keepNullString(v.Description, m.Description)
	m.RoleAssignments = roleAssignmentsFromAPI(ctx, v.RoleAssignments, m.RoleAssignments, diags)
	m.AutoGrantProjectPermissions = types.BoolValue(v.AutoGrantProjectPermissions)
	m.CreatedAt = types.StringValue(v.CreatedAt)
	// The API may normalise the timestamp format, so only track whether an expiry is set.
	if v.ExpiresAt == nil {
		m.ExpiresAt = types.StringNull()
	} else if m.ExpiresAt.IsNull() || m.ExpiresAt.IsUnknown() {
		m.ExpiresAt = types.StringValue(*v.ExpiresAt)
	}
	if m.Token.IsUnknown() {
		m.Token = types.StringNull()
	}
}

func (r *resourceScopedToken) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	if !checkConfigured(r.p, &resp.Diagnostics) {
		return
	}
	var plan ScopedToken
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	orgUUID, ok := resolveOrganizationUUID(r.p.v2, &resp.Diagnostics)
	if !ok {
		return
	}
	body := v2TokenDefinitionRequest{
		Name:                        plan.Name.ValueString(),
		Description:                 plan.Description.ValueString(),
		OrganizationID:              orgUUID,
		ExpiresAt:                   strPtr(plan.ExpiresAt),
		RoleAssignments:             roleAssignmentsToAPI(ctx, plan.RoleAssignments, &resp.Diagnostics),
		AutoGrantProjectPermissions: plan.AutoGrantProjectPermissions.ValueBool(),
	}
	if resp.Diagnostics.HasError() {
		return
	}

	var out v2TokenDefinition
	if err := r.p.v2.do(http.MethodPost, "/token-definitions", nil, body, &out); err != nil {
		addV2Error(&resp.Diagnostics, "Could not create the scoped token", err)
		return
	}
	plan.Token = types.StringValue(out.Token)
	plan.set(ctx, out, &resp.Diagnostics)
	resp.Diagnostics.Append(resp.State.Set(ctx, plan)...)
}

func (r *resourceScopedToken) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state ScopedToken
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	orgUUID, ok := resolveOrganizationUUID(r.p.v2, &resp.Diagnostics)
	if !ok {
		return
	}
	items, err := v2ListAll[v2TokenDefinition](r.p.v2, "/token-definitions", url.Values{"organizationId": {orgUUID}}, "tokenDefinitions")
	if err != nil && !errors.Is(err, errV2NotFound) {
		addV2Error(&resp.Diagnostics, "Could not read the scoped token", err)
		return
	}
	for _, i := range items {
		if i.ID == state.ID.ValueString() {
			state.set(ctx, i, &resp.Diagnostics)
			resp.Diagnostics.Append(resp.State.Set(ctx, state)...)
			return
		}
	}
	resp.State.RemoveResource(ctx)
}

func (r *resourceScopedToken) Update(_ context.Context, _ resource.UpdateRequest, resp *resource.UpdateResponse) {
	notUpdatable(resp, "sonarcloud_scoped_token")
}

func (r *resourceScopedToken) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state ScopedToken
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	v2Delete(ctx, r.p.v2, "/token-definitions/"+url.PathEscape(state.ID.ValueString()), resp, "scoped token")
}

func (r *resourceScopedToken) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	resource.ImportStatePassthroughID(ctx, path.Root("id"), req, resp)
}

// ScopedTokenProjectLink

type ScopedTokenProjectLink struct {
	ID            types.String `tfsdk:"id"`
	ScopedTokenID types.String `tfsdk:"scoped_token_id"`
	ProjectID     types.String `tfsdk:"project_id"`
}

type v2TokenResourceLink struct {
	ID                  string `json:"id,omitempty"`
	OrganizationTokenID string `json:"organizationTokenId"`
	ResourceType        string `json:"resourceType"`
	ResourceID          string `json:"resourceId"`
}

func NewScopedTokenProjectLinkResource() resource.Resource {
	return &resourceScopedTokenProjectLink{}
}

type resourceScopedTokenProjectLink struct {
	v2Base
}

func (r *resourceScopedTokenProjectLink) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_scoped_token_project_link"
}

func (r *resourceScopedTokenProjectLink) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "This resource binds a scoped organization token to a project using the SonarCloud Web API v2 (`/token-resource-links`).",
		Attributes: map[string]schema.Attribute{
			"id":              computedIDAttribute("The UUID of the token resource link."),
			"scoped_token_id": immutableStringAttribute("The UUID of the scoped token (`sonarcloud_scoped_token.id`)."),
			"project_id":      immutableStringAttribute("The UUID of the project, as returned by `GET /projects/projects` (`id`)."),
		},
	}
}

func (r *resourceScopedTokenProjectLink) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	if !checkConfigured(r.p, &resp.Diagnostics) {
		return
	}
	var plan ScopedTokenProjectLink
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	body := v2TokenResourceLink{
		OrganizationTokenID: plan.ScopedTokenID.ValueString(),
		ResourceType:        "project",
		ResourceID:          plan.ProjectID.ValueString(),
	}
	var out v2TokenResourceLink
	if err := r.p.v2.do(http.MethodPost, "/token-resource-links", nil, body, &out); err != nil {
		addV2Error(&resp.Diagnostics, "Could not create the scoped token project link", err)
		return
	}
	plan.ID = types.StringValue(out.ID)
	resp.Diagnostics.Append(resp.State.Set(ctx, plan)...)
}

func (r *resourceScopedTokenProjectLink) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state ScopedTokenProjectLink
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	q := url.Values{"organizationTokenId": {state.ScopedTokenID.ValueString()}, "resourceType": {"project"}}
	items, err := v2ListAll[v2TokenResourceLink](r.p.v2, "/token-resource-links", q, "tokenResourceLinks")
	if err != nil && !errors.Is(err, errV2NotFound) {
		addV2Error(&resp.Diagnostics, "Could not read the scoped token project link", err)
		return
	}
	for _, i := range items {
		if i.ID == state.ID.ValueString() {
			state.ProjectID = types.StringValue(i.ResourceID)
			resp.Diagnostics.Append(resp.State.Set(ctx, state)...)
			return
		}
	}
	resp.State.RemoveResource(ctx)
}

func (r *resourceScopedTokenProjectLink) Update(_ context.Context, _ resource.UpdateRequest, resp *resource.UpdateResponse) {
	notUpdatable(resp, "sonarcloud_scoped_token_project_link")
}

func (r *resourceScopedTokenProjectLink) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state ScopedTokenProjectLink
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	v2Delete(ctx, r.p.v2, "/token-resource-links/"+url.PathEscape(state.ID.ValueString()), resp, "scoped token project link")
}

func (r *resourceScopedTokenProjectLink) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	importParts(ctx, req, resp, "<id>,<scoped_token_id>", "id", "scoped_token_id")
}

// IPAllowlist

type IPAllowlist struct {
	ID           types.String `tfsdk:"id"`
	EnterpriseID types.String `tfsdk:"enterprise_id"`
	IPRanges     types.Set    `tfsdk:"ip_ranges"`
}

type v2IPAllowlist struct {
	ID           string   `json:"id"`
	EnterpriseID string   `json:"enterpriseId"`
	IPRanges     []string `json:"ipRanges"`
}

type v2IPAllowlistPatch struct {
	IPRanges []string `json:"ipRanges"`
}

func NewIPAllowlistResource() resource.Resource {
	return &resourceIPAllowlist{}
}

type resourceIPAllowlist struct {
	v2Base
}

func (r *resourceIPAllowlist) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_ip_allowlist"
}

func (r *resourceIPAllowlist) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "This resource manages the IP allowlist of an enterprise using the SonarCloud Web API v2 (`/ip-allowlists`). " +
			"There is only one allowlist per enterprise. Destroying the resource only removes it from the Terraform state; " +
			"the allowlist is left as it is to avoid locking users out.",
		Attributes: map[string]schema.Attribute{
			"id":            computedIDAttribute("The UUID of the IP allowlist."),
			"enterprise_id": enterpriseIDAttribute(),
			"ip_ranges": schema.SetAttribute{
				Description: "The allowed IP addresses or CIDR blocks. An empty set allows all addresses.",
				Required:    true,
				ElementType: types.StringType,
			},
		},
	}
}

func (r *resourceIPAllowlist) find(enterpriseID string) (*v2IPAllowlist, error) {
	var out struct {
		IPAllowlists []v2IPAllowlist `json:"ipAllowlists"`
	}
	if err := r.p.v2.do(http.MethodGet, "/ip-allowlists", url.Values{"enterpriseId": {enterpriseID}}, nil, &out); err != nil {
		return nil, err
	}
	if len(out.IPAllowlists) == 0 {
		return nil, errV2NotFound
	}
	return &out.IPAllowlists[0], nil
}

func (r *resourceIPAllowlist) apply(ctx context.Context, plan *IPAllowlist, diags *diag.Diagnostics) {
	enterpriseID, ok := resolveEnterpriseID(r.p.v2, plan.EnterpriseID, diags)
	if !ok {
		return
	}
	id := plan.ID.ValueString()
	if plan.ID.IsNull() || plan.ID.IsUnknown() {
		existing, err := r.find(enterpriseID)
		if err != nil {
			addV2Error(diags, "Could not find the IP allowlist of the enterprise", err)
			return
		}
		id = existing.ID
	}
	body := v2IPAllowlistPatch{IPRanges: setStrings(ctx, plan.IPRanges, diags)}
	if diags.HasError() {
		return
	}
	var out v2IPAllowlist
	if err := r.p.v2.do(http.MethodPatch, "/ip-allowlists/"+url.PathEscape(id), nil, body, &out); err != nil {
		addV2Error(diags, "Could not update the IP allowlist", err)
		return
	}
	plan.ID = types.StringValue(id)
	plan.EnterpriseID = types.StringValue(enterpriseID)
	if out.IPRanges != nil {
		plan.IPRanges = stringSet(out.IPRanges)
	}
}

func (r *resourceIPAllowlist) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	if !checkConfigured(r.p, &resp.Diagnostics) {
		return
	}
	var plan IPAllowlist
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	r.apply(ctx, &plan, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, plan)...)
}

func (r *resourceIPAllowlist) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state IPAllowlist
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	out, err := r.find(state.EnterpriseID.ValueString())
	if errors.Is(err, errV2NotFound) {
		resp.State.RemoveResource(ctx)
		return
	}
	if err != nil {
		addV2Error(&resp.Diagnostics, "Could not read the IP allowlist", err)
		return
	}
	state.ID = types.StringValue(out.ID)
	state.IPRanges = stringSet(out.IPRanges)
	resp.Diagnostics.Append(resp.State.Set(ctx, state)...)
}

func (r *resourceIPAllowlist) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan IPAllowlist
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	r.apply(ctx, &plan, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, plan)...)
}

func (r *resourceIPAllowlist) Delete(ctx context.Context, _ resource.DeleteRequest, resp *resource.DeleteResponse) {
	resp.State.RemoveResource(ctx)
}

func (r *resourceIPAllowlist) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	resource.ImportStatePassthroughID(ctx, path.Root("enterprise_id"), req, resp)
}
