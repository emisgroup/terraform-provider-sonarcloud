package sonarcloud

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strconv"

	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

var (
	_ resource.Resource                = &resourceRole{}
	_ resource.ResourceWithConfigure   = &resourceRole{}
	_ resource.ResourceWithImportState = &resourceRole{}
)

const roleImportFormat = "<id>,<principal_type>,<principal_id>,<resource_type>,<resource_id>"

type Role struct {
	ID            types.String `tfsdk:"id"`
	PrincipalID   types.String `tfsdk:"principal_id"`
	PrincipalType types.String `tfsdk:"principal_type"`
	ResourceType  types.String `tfsdk:"resource_type"`
	ResourceID    types.String `tfsdk:"resource_id"`
	Role          types.String `tfsdk:"role"`
}

type v2Role struct {
	ID            string `json:"id,omitempty"`
	PrincipalID   string `json:"principalId"`
	PrincipalType string `json:"principalType"`
	ResourceID    string `json:"resourceId"`
	ResourceType  string `json:"resourceType"`
	Role          string `json:"role"`
}

func NewRoleResource() resource.Resource {
	return &resourceRole{}
}

type resourceRole struct {
	p sonarcloudProvider
}

func (r *resourceRole) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_role"
}

func (r *resourceRole) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "This resource assigns a role on a resource to a principal using the SonarCloud Web API v2 (`/users/roles`). " +
			"Requires organization admin permissions. SonarCloud currently only supports this API for `organizationToken` principals " +
			"(scoped organization tokens) and has deprecated it in favour of token definitions. " +
			"A role assignment cannot be updated, so any change replaces it.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Description: "The UUID of the role assignment.",
				Computed:    true,
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.UseStateForUnknown(),
				},
			},
			"principal_id": schema.StringAttribute{
				Description: "The UUID of the principal (user, group or organization token) the role is assigned to.",
				Required:    true,
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.RequiresReplace(),
				},
			},
			"principal_type": schema.StringAttribute{
				Description: "The type of the principal. One of `user`, `group` or `organizationToken`.",
				Required:    true,
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.RequiresReplace(),
				},
			},
			"resource_type": schema.StringAttribute{
				Description: "The type of the resource the role applies to, for example `organization`, `project` or `portfolio`.",
				Required:    true,
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.RequiresReplace(),
				},
			},
			"resource_id": schema.StringAttribute{
				Description: "The UUID of the resource the role applies to. " +
					"Defaults to the UUID of the provider's organization when `resource_type` is `organization`; required otherwise.",
				Optional: true,
				Computed: true,
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.UseStateForUnknown(),
					stringplanmodifier.RequiresReplace(),
				},
			},
			"role": schema.StringAttribute{
				Description: "The role to assign, for example `admin`.",
				Required:    true,
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.RequiresReplace(),
				},
			},
		},
	}
}

func (r *resourceRole) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	if p := providerFromData(req.ProviderData, &resp.Diagnostics); p != nil {
		r.p = *p
	}
}

func (m *Role) set(v v2Role) {
	m.ID = types.StringValue(v.ID)
	m.PrincipalID = types.StringValue(v.PrincipalID)
	m.PrincipalType = types.StringValue(v.PrincipalType)
	m.ResourceType = types.StringValue(v.ResourceType)
	m.ResourceID = types.StringValue(v.ResourceID)
	m.Role = types.StringValue(v.Role)
}

func (r *resourceRole) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	if !checkConfigured(r.p, &resp.Diagnostics) {
		return
	}

	var plan Role
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}

	resourceID := plan.ResourceID.ValueString()
	if plan.ResourceID.IsNull() || plan.ResourceID.IsUnknown() || resourceID == "" {
		if plan.ResourceType.ValueString() != "organization" {
			resp.Diagnostics.AddAttributeError(path.Root("resource_id"), "Missing resource_id",
				"resource_id is required unless resource_type is \"organization\".")
			return
		}
		orgID, err := r.p.v2.OrganizationID()
		if err != nil {
			resp.Diagnostics.AddError("Could not resolve organization", err.Error())
			return
		}
		resourceID = orgID
	}

	body := v2Role{
		PrincipalID:   plan.PrincipalID.ValueString(),
		PrincipalType: plan.PrincipalType.ValueString(),
		ResourceID:    resourceID,
		ResourceType:  plan.ResourceType.ValueString(),
		Role:          plan.Role.ValueString(),
	}
	var out v2Role
	if err := r.p.v2.do(http.MethodPost, "/users/roles", nil, body, &out); err != nil {
		resp.Diagnostics.AddError(
			"Could not create the role assignment",
			fmt.Sprintf("The create request returned an error: %+v", err),
		)
		return
	}

	plan.ID = types.StringValue(out.ID)
	plan.ResourceID = types.StringValue(resourceID)
	resp.Diagnostics.Append(resp.State.Set(ctx, plan)...)
}

// findRole pages through the roles of the principal and returns the one with the given id, or nil when absent.
func (r *resourceRole) findRole(state Role) (*v2Role, error) {
	query := url.Values{
		"resourceType":  {state.ResourceType.ValueString()},
		"principalIds":  {state.PrincipalID.ValueString()},
		"principalType": {state.PrincipalType.ValueString()},
		"pageSize":      {"100"},
	}
	if v := state.ResourceID.ValueString(); v != "" {
		query.Set("resourceId", v)
	}
	if v := state.Role.ValueString(); v != "" {
		query.Set("role", v)
	}

	for page := 1; ; page++ {
		query.Set("pageIndex", strconv.Itoa(page))
		var out struct {
			Roles []v2Role `json:"roles"`
			Page  struct {
				PageIndex int   `json:"pageIndex"`
				PageSize  int   `json:"pageSize"`
				Total     int64 `json:"total"`
			} `json:"page"`
		}
		if err := r.p.v2.do(http.MethodGet, "/users/roles", query, nil, &out); err != nil {
			if errors.Is(err, errV2NotFound) {
				return nil, nil
			}
			return nil, err
		}
		for i := range out.Roles {
			if out.Roles[i].ID == state.ID.ValueString() {
				return &out.Roles[i], nil
			}
		}
		if len(out.Roles) == 0 || out.Page.PageSize <= 0 || int64(page*out.Page.PageSize) >= out.Page.Total {
			return nil, nil
		}
	}
}

func (r *resourceRole) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state Role
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	role, err := r.findRole(state)
	if err != nil {
		resp.Diagnostics.AddError(
			"Could not read the role assignment",
			fmt.Sprintf("The list request returned an error: %+v", err),
		)
		return
	}
	if role == nil {
		resp.State.RemoveResource(ctx)
		return
	}

	state.set(*role)
	resp.Diagnostics.Append(resp.State.Set(ctx, state)...)
}

func (r *resourceRole) Update(_ context.Context, _ resource.UpdateRequest, resp *resource.UpdateResponse) {
	resp.Diagnostics.AddError("Update not supported", "All attributes of sonarcloud_role require replacement.")
}

func (r *resourceRole) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state Role
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	err := r.p.v2.do(http.MethodDelete, "/users/roles/"+url.PathEscape(state.ID.ValueString()), nil, nil, nil)
	if err != nil && !errors.Is(err, errV2NotFound) {
		resp.Diagnostics.AddError(
			"Could not delete the role assignment",
			fmt.Sprintf("The delete request returned an error: %+v", err),
		)
		return
	}

	resp.State.RemoveResource(ctx)
}

// ImportState needs the principal and resource besides the id because the list endpoint requires them.
func (r *resourceRole) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	parts, err := splitID(req.ID, 5, roleImportFormat)
	if err != nil {
		resp.Diagnostics.AddError("Invalid import ID", err.Error())
		return
	}
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), parts[0])...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("principal_type"), parts[1])...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("principal_id"), parts[2])...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("resource_type"), parts[3])...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("resource_id"), parts[4])...)
}
