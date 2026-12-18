package sonarcloud

import (
	"context"
	"fmt"

	"github.com/emisgroup/go-sonarcloud/sonarcloud/project_branches"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

var (
	_ datasource.DataSource              = &dataSourceProjectBranch{}
	_ datasource.DataSourceWithConfigure = &dataSourceProjectBranch{}
)

func NewProjectBranchDataSource() datasource.DataSource {
	return &dataSourceProjectBranch{}
}

type dataSourceProjectBranch struct {
	p sonarcloudProvider
}

type DataProjectBranch struct {
	ID         types.String `tfsdk:"id"`
	ProjectKey types.String `tfsdk:"project_key"`
	Name       types.String `tfsdk:"name"`
	IsMain     types.Bool   `tfsdk:"is_main"`
}

func (d *dataSourceProjectBranch) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_project_branch"
}

func (d *dataSourceProjectBranch) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "This datasource retrieves a branch of a project, including the UUID that portfolios use to select it.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:    true,
				Description: "The UUID of the branch, as used by `sonarcloud_portfolio.project_branch_ids`.",
			},
			"project_key": schema.StringAttribute{
				Required:    true,
				Description: "The key of the project.",
			},
			"name": schema.StringAttribute{
				Optional:    true,
				Computed:    true,
				Description: "The name of the branch. Defaults to the main branch.",
			},
			"is_main": schema.BoolAttribute{
				Computed:    true,
				Description: "Whether the branch is the project's main branch.",
			},
		},
	}
}

func (d *dataSourceProjectBranch) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	if p := providerFromData(req.ProviderData, &resp.Diagnostics); p != nil {
		d.p = *p
	}
}

func (d *dataSourceProjectBranch) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var config DataProjectBranch
	resp.Diagnostics.Append(req.Config.Get(ctx, &config)...)
	if resp.Diagnostics.HasError() {
		return
	}

	response, err := d.p.client.ProjectBranches.List(project_branches.ListRequest{
		Project: config.ProjectKey.ValueString(),
	})
	if err != nil {
		resp.Diagnostics.AddError(
			"Could not read the project branches",
			fmt.Sprintf("The List request returned an error: %+v", err),
		)
		return
	}

	name := config.Name.ValueString()
	for _, b := range response.Branches {
		if (name == "" && b.IsMain) || (name != "" && b.Name == name) {
			config.ID = types.StringValue(b.BranchId)
			config.Name = types.StringValue(b.Name)
			config.IsMain = types.BoolValue(b.IsMain)
			resp.Diagnostics.Append(resp.State.Set(ctx, config)...)
			return
		}
	}

	branch := "main branch"
	if name != "" {
		branch = fmt.Sprintf("branch %q", name)
	}
	resp.Diagnostics.AddError(
		"Could not find the project branch",
		fmt.Sprintf("Project %q has no %s.", config.ProjectKey.ValueString(), branch),
	)
}
