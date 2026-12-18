package sonarcloud

import (
	"context"
	"errors"
	"net/http"
	"net/url"

	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

var (
	_ resource.Resource                = &resourcePortfolioGroupRole{}
	_ resource.ResourceWithConfigure   = &resourcePortfolioGroupRole{}
	_ resource.ResourceWithImportState = &resourcePortfolioGroupRole{}
	_ resource.Resource                = &resourcePortfolioUserRole{}
	_ resource.ResourceWithConfigure   = &resourcePortfolioUserRole{}
	_ resource.ResourceWithImportState = &resourcePortfolioUserRole{}
)

var portfolioRoles = []string{"admin", "view", "edit"}

func portfolioRoleAttribute() schema.StringAttribute {
	return schema.StringAttribute{
		Description:   "The portfolio role: `admin`, `edit` or `view`.",
		Required:      true,
		Validators:    []validator.String{allowedOptions(portfolioRoles...)},
		PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()},
	}
}

// PortfolioGroupRole

const portfolioGroupRoleImportFormat = "<id>,<portfolio_id>,<group_id>"

type PortfolioGroupRole struct {
	ID          types.String `tfsdk:"id"`
	PortfolioID types.String `tfsdk:"portfolio_id"`
	GroupID     types.String `tfsdk:"group_id"`
	Role        types.String `tfsdk:"role"`
}

type v2PortfolioGroupRole struct {
	ID          string `json:"id,omitempty"`
	PortfolioID string `json:"portfolioId,omitempty"`
	GroupID     string `json:"groupId"`
	Role        string `json:"role"`
}

func NewPortfolioGroupRoleResource() resource.Resource {
	return &resourcePortfolioGroupRole{}
}

type resourcePortfolioGroupRole struct {
	v2Base
}

func (r *resourcePortfolioGroupRole) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_portfolio_group_role"
}

func (r *resourcePortfolioGroupRole) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "This resource grants a role on a portfolio to a group using the SonarCloud Web API v2 (`/enterprises/portfolio-group-roles`). " +
			"A role assignment cannot be updated, so any change replaces it.",
		Attributes: map[string]schema.Attribute{
			"id":           computedIDAttribute("The UUID of the role assignment."),
			"portfolio_id": immutableStringAttribute("The UUID of the portfolio."),
			"group_id":     immutableStringAttribute("The UUID of the group."),
			"role":         portfolioRoleAttribute(),
		},
	}
}

func (r *resourcePortfolioGroupRole) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	if !checkConfigured(r.p, &resp.Diagnostics) {
		return
	}
	var plan PortfolioGroupRole
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}

	body := v2PortfolioGroupRole{
		PortfolioID: plan.PortfolioID.ValueString(),
		GroupID:     plan.GroupID.ValueString(),
		Role:        plan.Role.ValueString(),
	}
	var out v2PortfolioGroupRole
	if err := r.p.v2.do(http.MethodPost, "/enterprises/portfolio-group-roles", nil, body, &out); err != nil {
		addV2Error(&resp.Diagnostics, "Could not create the portfolio group role", err)
		return
	}
	plan.ID = types.StringValue(out.ID)
	resp.Diagnostics.Append(resp.State.Set(ctx, plan)...)
}

func (r *resourcePortfolioGroupRole) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state PortfolioGroupRole
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	query := url.Values{"portfolioId": {state.PortfolioID.ValueString()}, "groupIds": {state.GroupID.ValueString()}}
	roles, err := v2ListAll[v2PortfolioGroupRole](r.p.v2, "/enterprises/portfolio-group-roles", query, "portfolioGroupRoles")
	if err != nil && !errors.Is(err, errV2NotFound) {
		addV2Error(&resp.Diagnostics, "Could not read the portfolio group roles", err)
		return
	}
	for _, role := range roles {
		if role.ID == state.ID.ValueString() {
			state.GroupID = types.StringValue(role.GroupID)
			state.Role = types.StringValue(role.Role)
			resp.Diagnostics.Append(resp.State.Set(ctx, state)...)
			return
		}
	}
	resp.State.RemoveResource(ctx)
}

func (r *resourcePortfolioGroupRole) Update(_ context.Context, _ resource.UpdateRequest, resp *resource.UpdateResponse) {
	notUpdatable(resp, "sonarcloud_portfolio_group_role")
}

func (r *resourcePortfolioGroupRole) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state PortfolioGroupRole
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	v2Delete(ctx, r.p.v2, "/enterprises/portfolio-group-roles/"+url.PathEscape(state.ID.ValueString()), resp, "portfolio group role")
}

func (r *resourcePortfolioGroupRole) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	importParts(ctx, req, resp, portfolioGroupRoleImportFormat, "id", "portfolio_id", "group_id")
}

// PortfolioUserRole

const portfolioUserRoleImportFormat = "<id>,<portfolio_id>,<user_id>"

type PortfolioUserRole struct {
	ID          types.String `tfsdk:"id"`
	PortfolioID types.String `tfsdk:"portfolio_id"`
	UserID      types.String `tfsdk:"user_id"`
	Role        types.String `tfsdk:"role"`
}

type v2PortfolioUserRoleRequest struct {
	UserID      string `json:"userId"`
	PortfolioID string `json:"portfolioId"`
	Role        string `json:"role"`
}

type v2PortfolioUserRole struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

type v2PortfolioUser struct {
	UserID      string                `json:"userId"`
	PortfolioID string                `json:"portfolioId"`
	Roles       []v2PortfolioUserRole `json:"roles"`
}

func NewPortfolioUserRoleResource() resource.Resource {
	return &resourcePortfolioUserRole{}
}

type resourcePortfolioUserRole struct {
	v2Base
}

func (r *resourcePortfolioUserRole) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_portfolio_user_role"
}

func (r *resourcePortfolioUserRole) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "This resource grants a role on a portfolio to a user using the SonarCloud Web API v2 (`/enterprises/portfolio-users`). " +
			"A role assignment cannot be updated, so any change replaces it.",
		Attributes: map[string]schema.Attribute{
			"id":           computedIDAttribute("The UUID of the role assignment."),
			"portfolio_id": immutableStringAttribute("The UUID of the portfolio."),
			"user_id":      immutableStringAttribute("The UUID of the user."),
			"role":         portfolioRoleAttribute(),
		},
	}
}

func (r *resourcePortfolioUserRole) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	if !checkConfigured(r.p, &resp.Diagnostics) {
		return
	}
	var plan PortfolioUserRole
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}

	body := v2PortfolioUserRoleRequest{
		UserID:      plan.UserID.ValueString(),
		PortfolioID: plan.PortfolioID.ValueString(),
		Role:        plan.Role.ValueString(),
	}
	var out v2PortfolioUserRole
	if err := r.p.v2.do(http.MethodPost, "/enterprises/portfolio-users", nil, body, &out); err != nil {
		addV2Error(&resp.Diagnostics, "Could not create the portfolio user role", err)
		return
	}
	plan.ID = types.StringValue(out.ID)
	resp.Diagnostics.Append(resp.State.Set(ctx, plan)...)
}

func (r *resourcePortfolioUserRole) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state PortfolioUserRole
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	query := url.Values{"portfolioId": {state.PortfolioID.ValueString()}, "userIds": {state.UserID.ValueString()}}
	users, err := v2ListAll[v2PortfolioUser](r.p.v2, "/enterprises/portfolio-users", query, "users")
	if err != nil && !errors.Is(err, errV2NotFound) {
		addV2Error(&resp.Diagnostics, "Could not read the portfolio users", err)
		return
	}
	for _, u := range users {
		for _, role := range u.Roles {
			if role.ID == state.ID.ValueString() {
				state.UserID = types.StringValue(u.UserID)
				state.Role = types.StringValue(role.Name)
				resp.Diagnostics.Append(resp.State.Set(ctx, state)...)
				return
			}
		}
	}
	resp.State.RemoveResource(ctx)
}

func (r *resourcePortfolioUserRole) Update(_ context.Context, _ resource.UpdateRequest, resp *resource.UpdateResponse) {
	notUpdatable(resp, "sonarcloud_portfolio_user_role")
}

func (r *resourcePortfolioUserRole) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state PortfolioUserRole
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	v2Delete(ctx, r.p.v2, "/enterprises/portfolio-users/"+url.PathEscape(state.ID.ValueString()), resp, "portfolio user role")
}

func (r *resourcePortfolioUserRole) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	importParts(ctx, req, resp, portfolioUserRoleImportFormat, "id", "portfolio_id", "user_id")
}
