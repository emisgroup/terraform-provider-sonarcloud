package sonarcloud

import (
	"context"
	"errors"
	"net/http"
	"net/url"

	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringdefault"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

var (
	_ resource.Resource                = &resourcePortfolio{}
	_ resource.ResourceWithConfigure   = &resourcePortfolio{}
	_ resource.ResourceWithImportState = &resourcePortfolio{}
)

type Portfolio struct {
	ID                types.String `tfsdk:"id"`
	EnterpriseID      types.String `tfsdk:"enterprise_id"`
	Name              types.String `tfsdk:"name"`
	Description       types.String `tfsdk:"description"`
	Selection         types.String `tfsdk:"selection"`
	Tags              types.Set    `tfsdk:"tags"`
	ProjectBranchIDs  types.Set    `tfsdk:"project_branch_ids"`
	OrganizationIDs   types.Set    `tfsdk:"organization_ids"`
	RegularExpression types.String `tfsdk:"regular_expression"`
	BranchKey         types.String `tfsdk:"branch_key"`
	RootPortfolioID   types.String `tfsdk:"root_portfolio_id"`
}

type v2PortfolioProject struct {
	BranchID string `json:"branchId"`
}

// v2PortfolioRequest is used for both POST and PATCH; the PATCH endpoint ignores enterpriseId.
type v2PortfolioRequest struct {
	EnterpriseID      string               `json:"enterpriseId,omitempty"`
	Name              string               `json:"name"`
	Description       string               `json:"description"`
	Selection         string               `json:"selection"`
	Tags              []string             `json:"tags"`
	Projects          []v2PortfolioProject `json:"projects"`
	OrganizationIDs   []string             `json:"organizationIds"`
	RegularExpression *string              `json:"regularExpression,omitempty"`
	BranchKey         *string              `json:"branchKey,omitempty"`
}

type v2Portfolio struct {
	ID                string               `json:"id"`
	EnterpriseID      string               `json:"enterpriseId"`
	RootPortfolioID   string               `json:"rootPortfolioId"`
	Name              string               `json:"name"`
	Description       string               `json:"description"`
	Selection         string               `json:"selection"`
	Tags              []string             `json:"tags"`
	Projects          []v2PortfolioProject `json:"projects"`
	OrganizationIDs   []string             `json:"organizationIds"`
	RegularExpression string               `json:"regularExpression"`
	BranchKey         string               `json:"branchKey"`
}

func NewPortfolioResource() resource.Resource {
	return &resourcePortfolio{}
}

type resourcePortfolio struct {
	v2Base
}

func (r *resourcePortfolio) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_portfolio"
}

func (r *resourcePortfolio) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "This resource manages a root enterprise portfolio using the SonarCloud Web API v2 (`/enterprises/portfolios`). " +
			"Requires the enterprise admin or portfolio creator role. Sub-portfolios are not supported: the API only creates them " +
			"by replacing a whole portfolio hierarchy.",
		Attributes: map[string]schema.Attribute{
			"id":            computedIDAttribute("The UUID of the portfolio."),
			"enterprise_id": enterpriseIDAttribute(),
			"name": schema.StringAttribute{
				Description: "The name of the portfolio.",
				Required:    true,
			},
			"description": schema.StringAttribute{
				Description: "The description of the portfolio.",
				Optional:    true,
				Computed:    true,
				Default:     stringdefault.StaticString(""),
			},
			"selection": schema.StringAttribute{
				Description: "How projects are selected: `projects`, `tags`, `organizations`, `regex` or `none`.",
				Required:    true,
				Validators:  []validator.String{allowedOptions("projects", "tags", "organizations", "regex", "none")},
			},
			"tags": schema.SetAttribute{
				Description: "The project tags to select, when `selection` is `tags`.",
				ElementType: types.StringType,
				Optional:    true,
			},
			"project_branch_ids": schema.SetAttribute{
				Description: "The UUIDs of the project branches to select, when `selection` is `projects`.",
				ElementType: types.StringType,
				Optional:    true,
			},
			"organization_ids": schema.SetAttribute{
				Description: "The UUIDs of the organizations whose projects are selected, when `selection` is `organizations`.",
				ElementType: types.StringType,
				Optional:    true,
			},
			"regular_expression": schema.StringAttribute{
				Description: "The regular expression matched against project names and keys, when `selection` is `regex`.",
				Optional:    true,
			},
			"branch_key": schema.StringAttribute{
				Description: "The branch to use for the selected projects, when selecting by tags, organizations or regex. Defaults to the main branch.",
				Optional:    true,
			},
			"root_portfolio_id": computedIDAttribute("The UUID of the root portfolio of the hierarchy."),
		},
	}
}

func (m *Portfolio) request(ctx context.Context, diags *diag.Diagnostics) v2PortfolioRequest {
	projects := []v2PortfolioProject{}
	for _, b := range setStrings(ctx, m.ProjectBranchIDs, diags) {
		projects = append(projects, v2PortfolioProject{BranchID: b})
	}
	return v2PortfolioRequest{
		Name:              m.Name.ValueString(),
		Description:       m.Description.ValueString(),
		Selection:         m.Selection.ValueString(),
		Tags:              setStrings(ctx, m.Tags, diags),
		Projects:          projects,
		OrganizationIDs:   setStrings(ctx, m.OrganizationIDs, diags),
		RegularExpression: strPtr(m.RegularExpression),
		BranchKey:         strPtr(m.BranchKey),
	}
}

func (m *Portfolio) set(v v2Portfolio) {
	m.ID = types.StringValue(v.ID)
	m.EnterpriseID = types.StringValue(v.EnterpriseID)
	m.Name = types.StringValue(v.Name)
	m.Description = types.StringValue(v.Description)
	m.Selection = types.StringValue(v.Selection)
	m.Tags = keepNullSet(v.Tags, m.Tags)
	branches := make([]string, 0, len(v.Projects))
	for _, p := range v.Projects {
		branches = append(branches, p.BranchID)
	}
	m.ProjectBranchIDs = keepNullSet(branches, m.ProjectBranchIDs)
	m.OrganizationIDs = keepNullSet(v.OrganizationIDs, m.OrganizationIDs)
	m.RegularExpression = keepNullString(v.RegularExpression, m.RegularExpression)
	m.BranchKey = keepNullString(v.BranchKey, m.BranchKey)
	m.RootPortfolioID = types.StringValue(v.RootPortfolioID)
}

func (r *resourcePortfolio) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	if !checkConfigured(r.p, &resp.Diagnostics) {
		return
	}
	var plan Portfolio
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	enterpriseID, ok := resolveEnterpriseID(r.p.v2, plan.EnterpriseID, &resp.Diagnostics)
	if !ok {
		return
	}

	body := plan.request(ctx, &resp.Diagnostics)
	body.EnterpriseID = enterpriseID
	if resp.Diagnostics.HasError() {
		return
	}

	var out v2Portfolio
	if err := r.p.v2.do(http.MethodPost, "/enterprises/portfolios", nil, body, &out); err != nil {
		addV2Error(&resp.Diagnostics, "Could not create the portfolio", err)
		return
	}
	plan.set(out)
	resp.Diagnostics.Append(resp.State.Set(ctx, plan)...)
}

func (r *resourcePortfolio) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state Portfolio
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	var out v2Portfolio
	err := r.p.v2.do(http.MethodGet, "/enterprises/portfolios/"+url.PathEscape(state.ID.ValueString()), nil, nil, &out)
	if errors.Is(err, errV2NotFound) {
		resp.State.RemoveResource(ctx)
		return
	}
	if err != nil {
		addV2Error(&resp.Diagnostics, "Could not read the portfolio", err)
		return
	}
	state.set(out)
	resp.Diagnostics.Append(resp.State.Set(ctx, state)...)
}

func (r *resourcePortfolio) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan, state Portfolio
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	body := plan.request(ctx, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	var out v2Portfolio
	if err := r.p.v2.do(http.MethodPatch, "/enterprises/portfolios/"+url.PathEscape(state.ID.ValueString()), nil, body, &out); err != nil {
		addV2Error(&resp.Diagnostics, "Could not update the portfolio", err)
		return
	}
	plan.set(out)
	resp.Diagnostics.Append(resp.State.Set(ctx, plan)...)
}

func (r *resourcePortfolio) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state Portfolio
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	v2Delete(ctx, r.p.v2, "/enterprises/portfolios/"+url.PathEscape(state.ID.ValueString()), resp, "portfolio")
}

func (r *resourcePortfolio) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	resource.ImportStatePassthroughID(ctx, path.Root("id"), req, resp)
}
