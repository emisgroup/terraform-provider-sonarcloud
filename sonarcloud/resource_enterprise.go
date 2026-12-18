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
	_ resource.Resource                = &resourceEnterpriseOrganization{}
	_ resource.ResourceWithConfigure   = &resourceEnterpriseOrganization{}
	_ resource.ResourceWithImportState = &resourceEnterpriseOrganization{}
	_ resource.Resource                = &resourceEnterpriseMember{}
	_ resource.ResourceWithConfigure   = &resourceEnterpriseMember{}
	_ resource.ResourceWithImportState = &resourceEnterpriseMember{}
	_ resource.Resource                = &resourceEnterpriseDashboard{}
	_ resource.ResourceWithConfigure   = &resourceEnterpriseDashboard{}
	_ resource.ResourceWithImportState = &resourceEnterpriseDashboard{}
	_ resource.Resource                = &resourceProjectReportSubscription{}
	_ resource.ResourceWithConfigure   = &resourceProjectReportSubscription{}
	_ resource.ResourceWithImportState = &resourceProjectReportSubscription{}
)

// EnterpriseOrganization

const enterpriseOrganizationImportFormat = "<id>,<enterprise_id>"

type EnterpriseOrganization struct {
	ID               types.String `tfsdk:"id"`
	EnterpriseID     types.String `tfsdk:"enterprise_id"`
	OrganizationID   types.String `tfsdk:"organization_id"`
	OrganizationUUID types.String `tfsdk:"organization_uuid"`
}

type v2EnterpriseOrganization struct {
	EnterpriseOrganizationID string `json:"enterpriseOrganizationId,omitempty"`
	EnterpriseID             string `json:"enterpriseId"`
	OrganizationID           string `json:"organizationId"`
	OrganizationUUIDV4       string `json:"organizationUuidV4,omitempty"`
}

func NewEnterpriseOrganizationResource() resource.Resource {
	return &resourceEnterpriseOrganization{}
}

type resourceEnterpriseOrganization struct {
	v2Base
}

func (r *resourceEnterpriseOrganization) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_enterprise_organization"
}

func (r *resourceEnterpriseOrganization) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "This resource adds an organization to an enterprise using the SonarCloud Web API v2 (`/enterprises/enterprise-organizations`). " +
			"Requires enterprise admin permissions. Destroying the resource removes the organization from the enterprise.",
		Attributes: map[string]schema.Attribute{
			"id":              computedIDAttribute("The UUID of the enterprise organization link."),
			"enterprise_id":   immutableStringAttribute("The UUID of the enterprise."),
			"organization_id": immutableStringAttribute("The ID of the organization (the `id` returned by the v2 `/organizations/organizations` endpoint, not its key)."),
			"organization_uuid": schema.StringAttribute{
				Description:   "The UUID (uuidV4) of the organization.",
				Computed:      true,
				PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
		},
	}
}

func (r *resourceEnterpriseOrganization) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	if !checkConfigured(r.p, &resp.Diagnostics) {
		return
	}
	var plan EnterpriseOrganization
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}

	body := v2EnterpriseOrganization{EnterpriseID: plan.EnterpriseID.ValueString(), OrganizationID: plan.OrganizationID.ValueString()}
	var out v2EnterpriseOrganization
	if err := r.p.v2.do(http.MethodPost, "/enterprises/enterprise-organizations", nil, body, &out); err != nil {
		addV2Error(&resp.Diagnostics, "Could not add the organization to the enterprise", err)
		return
	}
	plan.ID = types.StringValue(out.EnterpriseOrganizationID)
	plan.OrganizationUUID = types.StringValue(out.OrganizationUUIDV4)
	resp.Diagnostics.Append(resp.State.Set(ctx, plan)...)
}

func (r *resourceEnterpriseOrganization) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state EnterpriseOrganization
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	var links []v2EnterpriseOrganization
	err := r.p.v2.do(http.MethodGet, "/enterprises/enterprise-organizations", url.Values{"enterpriseId": {state.EnterpriseID.ValueString()}}, nil, &links)
	if err != nil && !errors.Is(err, errV2NotFound) {
		addV2Error(&resp.Diagnostics, "Could not read the enterprise organizations", err)
		return
	}
	for _, l := range links {
		if l.EnterpriseOrganizationID == state.ID.ValueString() {
			state.EnterpriseID = types.StringValue(l.EnterpriseID)
			state.OrganizationID = types.StringValue(l.OrganizationID)
			state.OrganizationUUID = types.StringValue(l.OrganizationUUIDV4)
			resp.Diagnostics.Append(resp.State.Set(ctx, state)...)
			return
		}
	}
	resp.State.RemoveResource(ctx)
}

func (r *resourceEnterpriseOrganization) Update(_ context.Context, _ resource.UpdateRequest, resp *resource.UpdateResponse) {
	notUpdatable(resp, "sonarcloud_enterprise_organization")
}

func (r *resourceEnterpriseOrganization) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state EnterpriseOrganization
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	v2Delete(ctx, r.p.v2, "/enterprises/enterprise-organizations/"+url.PathEscape(state.ID.ValueString()), resp, "enterprise organization")
}

func (r *resourceEnterpriseOrganization) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	importParts(ctx, req, resp, enterpriseOrganizationImportFormat, "id", "enterprise_id")
}

// EnterpriseMember

const enterpriseMemberImportFormat = "<id>,<enterprise_id>,<user_id>"

type EnterpriseMember struct {
	ID           types.String `tfsdk:"id"`
	EnterpriseID types.String `tfsdk:"enterprise_id"`
	UserID       types.String `tfsdk:"user_id"`
	Role         types.String `tfsdk:"role"`
}

type v2EnterpriseMemberRole struct {
	ID           string `json:"id,omitempty"`
	UserID       string `json:"userId,omitempty"`
	EnterpriseID string `json:"enterpriseId,omitempty"`
	Role         string `json:"role"`
}

type v2EnterpriseMember struct {
	UserID       string                   `json:"userId"`
	EnterpriseID string                   `json:"enterpriseId"`
	Roles        []v2EnterpriseMemberRole `json:"roles"`
}

func NewEnterpriseMemberResource() resource.Resource {
	return &resourceEnterpriseMember{}
}

type resourceEnterpriseMember struct {
	v2Base
}

func (r *resourceEnterpriseMember) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_enterprise_member"
}

func (r *resourceEnterpriseMember) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "This resource grants an enterprise role to a user using the SonarCloud Web API v2 (`/enterprises/enterprise-members`). " +
			"Requires enterprise admin permissions. A role assignment cannot be updated, so any change replaces it.",
		Attributes: map[string]schema.Attribute{
			"id":            computedIDAttribute("The UUID of the enterprise member role assignment."),
			"enterprise_id": enterpriseIDAttribute(),
			"user_id":       immutableStringAttribute("The UUID of the user."),
			"role": schema.StringAttribute{
				Description:   "The enterprise role: `admin` or `createPortfolio`.",
				Required:      true,
				Validators:    []validator.String{allowedOptions("admin", "createPortfolio")},
				PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()},
			},
		},
	}
}

func (r *resourceEnterpriseMember) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	if !checkConfigured(r.p, &resp.Diagnostics) {
		return
	}
	var plan EnterpriseMember
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	enterpriseID, ok := resolveEnterpriseID(r.p.v2, plan.EnterpriseID, &resp.Diagnostics)
	if !ok {
		return
	}

	body := v2EnterpriseMemberRole{UserID: plan.UserID.ValueString(), EnterpriseID: enterpriseID, Role: plan.Role.ValueString()}
	var out v2EnterpriseMemberRole
	if err := r.p.v2.do(http.MethodPost, "/enterprises/enterprise-members", nil, body, &out); err != nil {
		addV2Error(&resp.Diagnostics, "Could not create the enterprise member role", err)
		return
	}
	plan.ID = types.StringValue(out.ID)
	plan.EnterpriseID = types.StringValue(enterpriseID)
	resp.Diagnostics.Append(resp.State.Set(ctx, plan)...)
}

func (r *resourceEnterpriseMember) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state EnterpriseMember
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	query := url.Values{"enterpriseId": {state.EnterpriseID.ValueString()}, "userIds": {state.UserID.ValueString()}}
	members, err := v2ListAll[v2EnterpriseMember](r.p.v2, "/enterprises/enterprise-members", query, "enterpriseMembers")
	if err != nil && !errors.Is(err, errV2NotFound) {
		addV2Error(&resp.Diagnostics, "Could not read the enterprise members", err)
		return
	}
	for _, m := range members {
		for _, role := range m.Roles {
			if role.ID == state.ID.ValueString() {
				state.UserID = types.StringValue(m.UserID)
				state.Role = types.StringValue(role.Role)
				resp.Diagnostics.Append(resp.State.Set(ctx, state)...)
				return
			}
		}
	}
	resp.State.RemoveResource(ctx)
}

func (r *resourceEnterpriseMember) Update(_ context.Context, _ resource.UpdateRequest, resp *resource.UpdateResponse) {
	notUpdatable(resp, "sonarcloud_enterprise_member")
}

func (r *resourceEnterpriseMember) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state EnterpriseMember
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	v2Delete(ctx, r.p.v2, "/enterprises/enterprise-members/"+url.PathEscape(state.ID.ValueString()), resp, "enterprise member role")
}

func (r *resourceEnterpriseMember) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	importParts(ctx, req, resp, enterpriseMemberImportFormat, "id", "enterprise_id", "user_id")
}

// EnterpriseDashboard

type EnterpriseDashboard struct {
	ID           types.String `tfsdk:"id"`
	Name         types.String `tfsdk:"name"`
	Description  types.String `tfsdk:"description"`
	Layout       types.String `tfsdk:"layout"`
	ResourceType types.String `tfsdk:"resource_type"`
	ResourceID   types.String `tfsdk:"resource_id"`
}

type v2Dashboard struct {
	ID           string  `json:"id,omitempty"`
	Name         string  `json:"name"`
	Layout       string  `json:"layout"`
	Description  *string `json:"description,omitempty"`
	ResourceType string  `json:"resourceType,omitempty"`
	ResourceID   string  `json:"resourceId,omitempty"`
}

func NewEnterpriseDashboardResource() resource.Resource {
	return &resourceEnterpriseDashboard{}
}

type resourceEnterpriseDashboard struct {
	v2Base
}

func (r *resourceEnterpriseDashboard) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_enterprise_dashboard"
}

func (r *resourceEnterpriseDashboard) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "This resource manages a custom dashboard for a project or portfolio using the SonarCloud Web API v2 (`/enterprises/dashboards`).",
		Attributes: map[string]schema.Attribute{
			"id": computedIDAttribute("The UUID of the dashboard."),
			"name": schema.StringAttribute{
				Description: "The name of the dashboard.",
				Required:    true,
			},
			"description": schema.StringAttribute{
				Description: "The description of the dashboard.",
				Optional:    true,
			},
			"layout": schema.StringAttribute{
				Description: "The layout of the dashboard, as the string accepted by the API (a serialized JSON document). " +
					"Use one of the built-in dashboards (`/enterprises/dashboards/built-ins/{key}`) as a starting point.",
				Required: true,
			},
			"resource_type": schema.StringAttribute{
				Description:   "The type of the resource the dashboard belongs to: `project` or `portfolio`.",
				Required:      true,
				Validators:    []validator.String{allowedOptions("project", "portfolio")},
				PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()},
			},
			"resource_id": immutableStringAttribute("The UUID of the project or portfolio."),
		},
	}
}

func (m *EnterpriseDashboard) set(v v2Dashboard) {
	m.ID = types.StringValue(v.ID)
	m.Name = types.StringValue(v.Name)
	desc := ""
	if v.Description != nil {
		desc = *v.Description
	}
	m.Description = keepNullString(desc, m.Description)
	m.Layout = types.StringValue(v.Layout)
	m.ResourceType = types.StringValue(v.ResourceType)
	m.ResourceID = types.StringValue(v.ResourceID)
}

func (r *resourceEnterpriseDashboard) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	if !checkConfigured(r.p, &resp.Diagnostics) {
		return
	}
	var plan EnterpriseDashboard
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}

	body := v2Dashboard{
		Name:         plan.Name.ValueString(),
		Layout:       plan.Layout.ValueString(),
		Description:  strPtr(plan.Description),
		ResourceType: plan.ResourceType.ValueString(),
		ResourceID:   plan.ResourceID.ValueString(),
	}
	var out v2Dashboard
	if err := r.p.v2.do(http.MethodPost, "/enterprises/dashboards", nil, body, &out); err != nil {
		addV2Error(&resp.Diagnostics, "Could not create the dashboard", err)
		return
	}
	plan.set(out)
	resp.Diagnostics.Append(resp.State.Set(ctx, plan)...)
}

func (r *resourceEnterpriseDashboard) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state EnterpriseDashboard
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	var out v2Dashboard
	err := r.p.v2.do(http.MethodGet, "/enterprises/dashboards/"+url.PathEscape(state.ID.ValueString()), nil, nil, &out)
	if errors.Is(err, errV2NotFound) {
		resp.State.RemoveResource(ctx)
		return
	}
	if err != nil {
		addV2Error(&resp.Diagnostics, "Could not read the dashboard", err)
		return
	}
	state.set(out)
	resp.Diagnostics.Append(resp.State.Set(ctx, state)...)
}

func (r *resourceEnterpriseDashboard) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan, state EnterpriseDashboard
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	desc := plan.Description.ValueString()
	body := v2Dashboard{Name: plan.Name.ValueString(), Layout: plan.Layout.ValueString(), Description: &desc}
	var out v2Dashboard
	if err := r.p.v2.do(http.MethodPatch, "/enterprises/dashboards/"+url.PathEscape(state.ID.ValueString()), nil, body, &out); err != nil {
		addV2Error(&resp.Diagnostics, "Could not update the dashboard", err)
		return
	}
	plan.set(out)
	resp.Diagnostics.Append(resp.State.Set(ctx, plan)...)
}

func (r *resourceEnterpriseDashboard) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state EnterpriseDashboard
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	v2Delete(ctx, r.p.v2, "/enterprises/dashboards/"+url.PathEscape(state.ID.ValueString()), resp, "dashboard")
}

func (r *resourceEnterpriseDashboard) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	resource.ImportStatePassthroughID(ctx, path.Root("id"), req, resp)
}

// ProjectReportSubscription

const projectReportSubscriptionImportFormat = "<project_key>,<branch_key>"

type ProjectReportSubscription struct {
	ID         types.String `tfsdk:"id"`
	ProjectKey types.String `tfsdk:"project_key"`
	BranchKey  types.String `tfsdk:"branch_key"`
}

func NewProjectReportSubscriptionResource() resource.Resource {
	return &resourceProjectReportSubscription{}
}

type resourceProjectReportSubscription struct {
	v2Base
}

func (r *resourceProjectReportSubscription) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_project_report_subscription"
}

func (r *resourceProjectReportSubscription) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "This resource subscribes the user the provider authenticates as to the periodic report of a project branch, " +
			"using the SonarCloud Web API v2 (`/enterprises/project-report-subscriptions`). Subscriptions are per user, so this is only " +
			"useful with a token of the user who should receive the report.",
		Attributes: map[string]schema.Attribute{
			"id":          computedIDAttribute("The ID of the subscription, in the format `<project_key>,<branch_key>`."),
			"project_key": immutableStringAttribute("The key of the project."),
			"branch_key":  immutableStringAttribute("The key (name) of the branch."),
		},
	}
}

func (m *ProjectReportSubscription) query() url.Values {
	return url.Values{"projectKey": {m.ProjectKey.ValueString()}, "branchKey": {m.BranchKey.ValueString()}}
}

func (r *resourceProjectReportSubscription) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	if !checkConfigured(r.p, &resp.Diagnostics) {
		return
	}
	var plan ProjectReportSubscription
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}

	if err := r.p.v2.do(http.MethodPost, "/enterprises/project-report-subscriptions", plan.query(), nil, nil); err != nil {
		addV2Error(&resp.Diagnostics, "Could not subscribe to the project report", err)
		return
	}
	plan.ID = types.StringValue(joinID(plan.ProjectKey.ValueString(), plan.BranchKey.ValueString()))
	resp.Diagnostics.Append(resp.State.Set(ctx, plan)...)
}

func (r *resourceProjectReportSubscription) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state ProjectReportSubscription
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	var out struct {
		Subscribed bool `json:"subscribed"`
	}
	err := r.p.v2.do(http.MethodGet, "/enterprises/project-report-subscriptions", state.query(), nil, &out)
	if errors.Is(err, errV2NotFound) || (err == nil && !out.Subscribed) {
		resp.State.RemoveResource(ctx)
		return
	}
	if err != nil {
		addV2Error(&resp.Diagnostics, "Could not read the project report subscription", err)
		return
	}
	state.ID = types.StringValue(joinID(state.ProjectKey.ValueString(), state.BranchKey.ValueString()))
	resp.Diagnostics.Append(resp.State.Set(ctx, state)...)
}

func (r *resourceProjectReportSubscription) Update(_ context.Context, _ resource.UpdateRequest, resp *resource.UpdateResponse) {
	notUpdatable(resp, "sonarcloud_project_report_subscription")
}

func (r *resourceProjectReportSubscription) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state ProjectReportSubscription
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	err := r.p.v2.do(http.MethodDelete, "/enterprises/project-report-subscriptions", state.query(), nil, nil)
	if err != nil && !errors.Is(err, errV2NotFound) {
		addV2Error(&resp.Diagnostics, "Could not unsubscribe from the project report", err)
		return
	}
	resp.State.RemoveResource(ctx)
}

func (r *resourceProjectReportSubscription) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	importParts(ctx, req, resp, projectReportSubscriptionImportFormat, "project_key", "branch_key")
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), req.ID)...)
}
