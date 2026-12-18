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
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

var (
	_ resource.Resource                = &resourceIdpGroupMapping{}
	_ resource.ResourceWithConfigure   = &resourceIdpGroupMapping{}
	_ resource.ResourceWithImportState = &resourceIdpGroupMapping{}
)

type IdpGroupMapping struct {
	ID             types.String `tfsdk:"id"`
	IdpGroupID     types.String `tfsdk:"idp_group_id"`
	OrganizationID types.String `tfsdk:"organization_id"`
	CreatedAt      types.String `tfsdk:"created_at"`
}

type v2IdpGroupMapping struct {
	ID             string `json:"id,omitempty"`
	OrganizationID string `json:"organizationId"`
	IdpGroupID     string `json:"idpGroupId"`
	CreatedAt      string `json:"createdAt,omitempty"`
}

func NewIdpGroupMappingResource() resource.Resource {
	return &resourceIdpGroupMapping{}
}

type resourceIdpGroupMapping struct {
	p sonarcloudProvider
}

func (r *resourceIdpGroupMapping) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_idp_group_mapping"
}

func (r *resourceIdpGroupMapping) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "This resource maps an Identity Provider (SCIM) group of the enterprise to the configured organization, " +
			"so the group's members become members of the organization. Requires enterprise admin permissions. " +
			"Uses the SonarCloud Web API v2 (`/users/idp-group-mappings`). A mapping cannot be updated, so any change replaces it.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Description: "The UUID of the IdP group mapping.",
				Computed:    true,
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.UseStateForUnknown(),
				},
			},
			"idp_group_id": schema.StringAttribute{
				Description: "The UUID of the IdP (SCIM) group to map, as returned by the v2 `/users/idp-groups` endpoint. This is not the group's display name.",
				Required:    true,
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.RequiresReplace(),
				},
			},
			"organization_id": schema.StringAttribute{
				Description: "The UUID of the organization the group is mapped to. Resolved automatically from the provider's organization.",
				Computed:    true,
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.UseStateForUnknown(),
				},
			},
			"created_at": schema.StringAttribute{
				Description: "The date and time the mapping was created.",
				Computed:    true,
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.UseStateForUnknown(),
				},
			},
		},
	}
}

func (r *resourceIdpGroupMapping) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	if p := providerFromData(req.ProviderData, &resp.Diagnostics); p != nil {
		r.p = *p
	}
}

func (m *IdpGroupMapping) set(v v2IdpGroupMapping) {
	m.ID = types.StringValue(v.ID)
	m.IdpGroupID = types.StringValue(v.IdpGroupID)
	m.OrganizationID = types.StringValue(v.OrganizationID)
	m.CreatedAt = types.StringValue(v.CreatedAt)
}

func (r *resourceIdpGroupMapping) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	if !checkConfigured(r.p, &resp.Diagnostics) {
		return
	}

	var plan IdpGroupMapping
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}

	orgID, err := r.p.v2.OrganizationID()
	if err != nil {
		resp.Diagnostics.AddError("Could not resolve organization", err.Error())
		return
	}

	var out v2IdpGroupMapping
	body := v2IdpGroupMapping{OrganizationID: orgID, IdpGroupID: plan.IdpGroupID.ValueString()}
	if err := r.p.v2.do(http.MethodPost, "/users/idp-group-mappings", nil, body, &out); err != nil {
		resp.Diagnostics.AddError(
			"Could not create the IdP group mapping",
			fmt.Sprintf("The create request returned an error: %+v", err),
		)
		return
	}

	plan.set(out)
	resp.Diagnostics.Append(resp.State.Set(ctx, plan)...)
}

func (r *resourceIdpGroupMapping) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state IdpGroupMapping
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	orgID, err := r.p.v2.OrganizationID()
	if err != nil {
		resp.Diagnostics.AddError("Could not resolve organization", err.Error())
		return
	}

	// The list endpoint is not paginated.
	var out struct {
		IdpGroupMappings []v2IdpGroupMapping `json:"idpGroupMappings"`
	}
	if err := r.p.v2.do(http.MethodGet, "/users/idp-group-mappings", url.Values{"organizationId": {orgID}}, nil, &out); err != nil {
		resp.Diagnostics.AddError(
			"Could not read the IdP group mappings",
			fmt.Sprintf("The list request returned an error: %+v", err),
		)
		return
	}

	for _, m := range out.IdpGroupMappings {
		if m.ID == state.ID.ValueString() {
			state.set(m)
			resp.Diagnostics.Append(resp.State.Set(ctx, state)...)
			return
		}
	}
	resp.State.RemoveResource(ctx)
}

func (r *resourceIdpGroupMapping) Update(_ context.Context, _ resource.UpdateRequest, resp *resource.UpdateResponse) {
	resp.Diagnostics.AddError("Update not supported", "All attributes of sonarcloud_idp_group_mapping require replacement.")
}

func (r *resourceIdpGroupMapping) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state IdpGroupMapping
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	err := r.p.v2.do(http.MethodDelete, "/users/idp-group-mappings/"+url.PathEscape(state.ID.ValueString()), nil, nil, nil)
	if err != nil && !errors.Is(err, errV2NotFound) {
		resp.Diagnostics.AddError(
			"Could not delete the IdP group mapping",
			fmt.Sprintf("The delete request returned an error: %+v", err),
		)
		return
	}

	resp.State.RemoveResource(ctx)
}

func (r *resourceIdpGroupMapping) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	resource.ImportStatePassthroughID(ctx, path.Root("id"), req, resp)
}
