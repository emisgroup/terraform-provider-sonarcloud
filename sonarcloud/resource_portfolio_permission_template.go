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
	_ resource.Resource                = &resourcePortfolioPermissionTemplate{}
	_ resource.ResourceWithConfigure   = &resourcePortfolioPermissionTemplate{}
	_ resource.ResourceWithImportState = &resourcePortfolioPermissionTemplate{}
	_ resource.Resource                = &resourcePortfolioPermissionTemplateRole{}
	_ resource.ResourceWithConfigure   = &resourcePortfolioPermissionTemplateRole{}
	_ resource.ResourceWithImportState = &resourcePortfolioPermissionTemplateRole{}
)

// PortfolioPermissionTemplate

type PortfolioPermissionTemplate struct {
	ID           types.String `tfsdk:"id"`
	EnterpriseID types.String `tfsdk:"enterprise_id"`
	Name         types.String `tfsdk:"name"`
	Description  types.String `tfsdk:"description"`
}

type v2PortfolioPermissionTemplate struct {
	ID           string  `json:"id,omitempty"`
	EnterpriseID string  `json:"enterpriseId,omitempty"`
	Name         string  `json:"name"`
	Description  *string `json:"description,omitempty"`
}

func NewPortfolioPermissionTemplateResource() resource.Resource {
	return &resourcePortfolioPermissionTemplate{}
}

type resourcePortfolioPermissionTemplate struct {
	v2Base
}

func (r *resourcePortfolioPermissionTemplate) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_portfolio_permission_template"
}

func (r *resourcePortfolioPermissionTemplate) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "This resource manages a portfolio permission template of an enterprise using the SonarCloud Web API v2 " +
			"(`/enterprises/portfolio-permission-templates`). Requires enterprise admin permissions.",
		Attributes: map[string]schema.Attribute{
			"id":            computedIDAttribute("The UUID of the permission template."),
			"enterprise_id": enterpriseIDAttribute(),
			"name": schema.StringAttribute{
				Description: "The name of the permission template.",
				Required:    true,
			},
			"description": schema.StringAttribute{
				Description: "The description of the permission template.",
				Optional:    true,
			},
		},
	}
}

func (m *PortfolioPermissionTemplate) set(v v2PortfolioPermissionTemplate) {
	m.ID = types.StringValue(v.ID)
	m.EnterpriseID = types.StringValue(v.EnterpriseID)
	m.Name = types.StringValue(v.Name)
	desc := ""
	if v.Description != nil {
		desc = *v.Description
	}
	m.Description = keepNullString(desc, m.Description)
}

func (r *resourcePortfolioPermissionTemplate) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	if !checkConfigured(r.p, &resp.Diagnostics) {
		return
	}
	var plan PortfolioPermissionTemplate
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	enterpriseID, ok := resolveEnterpriseID(r.p.v2, plan.EnterpriseID, &resp.Diagnostics)
	if !ok {
		return
	}

	body := v2PortfolioPermissionTemplate{EnterpriseID: enterpriseID, Name: plan.Name.ValueString(), Description: strPtr(plan.Description)}
	var out v2PortfolioPermissionTemplate
	if err := r.p.v2.do(http.MethodPost, "/enterprises/portfolio-permission-templates", nil, body, &out); err != nil {
		addV2Error(&resp.Diagnostics, "Could not create the portfolio permission template", err)
		return
	}
	plan.set(out)
	resp.Diagnostics.Append(resp.State.Set(ctx, plan)...)
}

func (r *resourcePortfolioPermissionTemplate) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state PortfolioPermissionTemplate
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	var out v2PortfolioPermissionTemplate
	err := r.p.v2.do(http.MethodGet, "/enterprises/portfolio-permission-templates/"+url.PathEscape(state.ID.ValueString()), nil, nil, &out)
	if errors.Is(err, errV2NotFound) {
		resp.State.RemoveResource(ctx)
		return
	}
	if err != nil {
		addV2Error(&resp.Diagnostics, "Could not read the portfolio permission template", err)
		return
	}
	state.set(out)
	resp.Diagnostics.Append(resp.State.Set(ctx, state)...)
}

func (r *resourcePortfolioPermissionTemplate) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan, state PortfolioPermissionTemplate
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	desc := plan.Description.ValueString()
	body := v2PortfolioPermissionTemplate{Name: plan.Name.ValueString(), Description: &desc}
	var out v2PortfolioPermissionTemplate
	if err := r.p.v2.do(http.MethodPatch, "/enterprises/portfolio-permission-templates/"+url.PathEscape(state.ID.ValueString()), nil, body, &out); err != nil {
		addV2Error(&resp.Diagnostics, "Could not update the portfolio permission template", err)
		return
	}
	plan.set(out)
	resp.Diagnostics.Append(resp.State.Set(ctx, plan)...)
}

func (r *resourcePortfolioPermissionTemplate) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state PortfolioPermissionTemplate
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	v2Delete(ctx, r.p.v2, "/enterprises/portfolio-permission-templates/"+url.PathEscape(state.ID.ValueString()), resp, "portfolio permission template")
}

func (r *resourcePortfolioPermissionTemplate) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	resource.ImportStatePassthroughID(ctx, path.Root("id"), req, resp)
}

// PortfolioPermissionTemplateRole

const portfolioPermissionTemplateRoleImportFormat = "<id>,<permission_template_id>,<principal_type>,<principal_id>"

type PortfolioPermissionTemplateRole struct {
	ID                   types.String `tfsdk:"id"`
	PermissionTemplateID types.String `tfsdk:"permission_template_id"`
	PrincipalType        types.String `tfsdk:"principal_type"`
	PrincipalID          types.String `tfsdk:"principal_id"`
	Role                 types.String `tfsdk:"role"`
}

type v2PortfolioPermissionTemplateRole struct {
	ID                            string `json:"id,omitempty"`
	PortfolioPermissionTemplateID string `json:"portfolioPermissionTemplateId,omitempty"`
	PrincipalID                   string `json:"principalId"`
	PrincipalType                 string `json:"principalType"`
	Role                          string `json:"role"`
}

func NewPortfolioPermissionTemplateRoleResource() resource.Resource {
	return &resourcePortfolioPermissionTemplateRole{}
}

type resourcePortfolioPermissionTemplateRole struct {
	v2Base
}

func (r *resourcePortfolioPermissionTemplateRole) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_portfolio_permission_template_role"
}

func (r *resourcePortfolioPermissionTemplateRole) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "This resource adds a role for a user or group to a portfolio permission template using the SonarCloud Web API v2 " +
			"(`/enterprises/portfolio-permission-template-roles`). A role cannot be updated, so any change replaces it.",
		Attributes: map[string]schema.Attribute{
			"id":                     computedIDAttribute("The UUID of the template role."),
			"permission_template_id": immutableStringAttribute("The UUID of the portfolio permission template."),
			"principal_type": schema.StringAttribute{
				Description:   "The type of the principal: `user` or `group`.",
				Required:      true,
				Validators:    []validator.String{allowedOptions("user", "group")},
				PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()},
			},
			"principal_id": immutableStringAttribute("The UUID of the user or group."),
			"role":         portfolioRoleAttribute(),
		},
	}
}

func (r *resourcePortfolioPermissionTemplateRole) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	if !checkConfigured(r.p, &resp.Diagnostics) {
		return
	}
	var plan PortfolioPermissionTemplateRole
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}

	body := v2PortfolioPermissionTemplateRole{
		PortfolioPermissionTemplateID: plan.PermissionTemplateID.ValueString(),
		PrincipalID:                   plan.PrincipalID.ValueString(),
		PrincipalType:                 plan.PrincipalType.ValueString(),
		Role:                          plan.Role.ValueString(),
	}
	var out v2PortfolioPermissionTemplateRole
	if err := r.p.v2.do(http.MethodPost, "/enterprises/portfolio-permission-template-roles", nil, body, &out); err != nil {
		addV2Error(&resp.Diagnostics, "Could not create the portfolio permission template role", err)
		return
	}
	plan.ID = types.StringValue(out.ID)
	resp.Diagnostics.Append(resp.State.Set(ctx, plan)...)
}

func (r *resourcePortfolioPermissionTemplateRole) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state PortfolioPermissionTemplateRole
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	query := url.Values{
		"portfolioPermissionTemplateId": {state.PermissionTemplateID.ValueString()},
		"principalType":                 {state.PrincipalType.ValueString()},
		"principalIds":                  {state.PrincipalID.ValueString()},
	}
	roles, err := v2ListAll[v2PortfolioPermissionTemplateRole](r.p.v2, "/enterprises/portfolio-permission-template-roles", query, "portfolioPermissionTemplateRoles")
	if err != nil && !errors.Is(err, errV2NotFound) {
		addV2Error(&resp.Diagnostics, "Could not read the portfolio permission template roles", err)
		return
	}
	for _, role := range roles {
		if role.ID == state.ID.ValueString() {
			state.PrincipalID = types.StringValue(role.PrincipalID)
			state.PrincipalType = types.StringValue(role.PrincipalType)
			state.Role = types.StringValue(role.Role)
			resp.Diagnostics.Append(resp.State.Set(ctx, state)...)
			return
		}
	}
	resp.State.RemoveResource(ctx)
}

func (r *resourcePortfolioPermissionTemplateRole) Update(_ context.Context, _ resource.UpdateRequest, resp *resource.UpdateResponse) {
	notUpdatable(resp, "sonarcloud_portfolio_permission_template_role")
}

func (r *resourcePortfolioPermissionTemplateRole) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state PortfolioPermissionTemplateRole
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	v2Delete(ctx, r.p.v2, "/enterprises/portfolio-permission-template-roles/"+url.PathEscape(state.ID.ValueString()), resp, "portfolio permission template role")
}

func (r *resourcePortfolioPermissionTemplateRole) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	importParts(ctx, req, resp, portfolioPermissionTemplateRoleImportFormat, "id", "permission_template_id", "principal_type", "principal_id")
}
