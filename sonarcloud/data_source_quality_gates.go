package sonarcloud

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"

	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

var (
	_ datasource.DataSource              = &dataSourceQualityGates{}
	_ datasource.DataSourceWithConfigure = &dataSourceQualityGates{}
)

func NewQualityGatesDataSource() datasource.DataSource {
	return &dataSourceQualityGates{}
}

type dataSourceQualityGates struct {
	p sonarcloudProvider
}

func (d *dataSourceQualityGates) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_quality_gates"
}

func (d *dataSourceQualityGates) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "This data source retrieves all Quality Gates for the configured organization.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Description: "The index of the Quality Gate",
				Computed:    true,
			},
			"quality_gates": schema.ListNestedAttribute{
				Computed:    true,
				Description: "A quality gate",
				NestedObject: schema.NestedAttributeObject{
					Attributes: map[string]schema.Attribute{
						"id": schema.StringAttribute{
							Description: "Id for Terraform backend",
							Computed:    true,
						},
						"gate_id": schema.Float64Attribute{
							Description: "Id created by SonarCloud",
							Computed:    true,
						},
						"name": schema.StringAttribute{
							Description: "Name of the Quality Gate",
							Computed:    true,
						},
						"is_default": schema.BoolAttribute{
							Description: "Is this the default Quality gate for this project?",
							Computed:    true,
						},
						"is_built_in": schema.BoolAttribute{
							Description: "Is this Quality gate built in?",
							Computed:    true,
						},
						"conditions": schema.ListNestedAttribute{
							Optional:    true,
							Computed:    true,
							Description: "The conditions of this quality gate.",
							NestedObject: schema.NestedAttributeObject{
								Attributes: map[string]schema.Attribute{
									"id": schema.Float64Attribute{
										Description: "ID of the Condition.",
										Computed:    true,
									},
									"metric": schema.StringAttribute{
										Description: "The metric on which the condition is based. Must be one of: https://docs.sonarqube.org/latest/user-guide/metric-definitions/",
										Computed:    true,
										Validators: []validator.String{
											allowedOptions("security_rating", "ncloc_language_distribution", "test_execution_time", "statements", "lines_to_cover", "quality_gate_details", "new_reliabillity_remediation_effort", "tests", "security_review_rating", "new_xxx_violations", "conditions_by_line", "new_violations", "ncloc", "duplicated_lines", "test_failures", "test_errors", "reopened_issues", "new_vulnerabilities", "duplicated_lines_density", "test_success_density", "sqale_debt_ratio", "security_hotspots_reviewed", "security_remediation_effort", "covered_conditions_by_line", "classes", "sqale_rating", "xxx_violations", "true_positive_issues", "violations", "new_security_review_rating", "new_security_remediation_effort", "vulnerabillities", "new_uncovered_conditions", "files", "branch_coverage_hits_data", "uncovered_lines", "comment_lines_density", "new_uncovered_lines", "complexty", "cognitive_complexity", "uncovered_conditions", "functions", "new_technical_debt", "new_coverage", "coverage", "new_branch_coverage", "confirmed_issues", "reliabillity_remediation_effort", "projects", "coverage_line_hits_data", "code_smells", "directories", "lines", "bugs", "line_coverage", "new_line_coverage", "reliability_rating", "duplicated_blocks", "branch_coverage", "new_code_smells", "new_sqale_debt_ratio", "open_issues", "sqale_index", "new_lines_to_cover", "comment_lines", "skipped_tests"),
										},
									},
									"op": schema.StringAttribute{
										Description: "Operation on which the metric is evaluated must be either: LT, GT",
										Optional:    true,
										Validators: []validator.String{
											allowedOptions("LT", "GT"),
										},
									},
									"error": schema.StringAttribute{
										Description: "The value on which the condition errors.",
										Computed:    true,
									},
								},
							},
						},
					},
				},
			},
		},
	}
}

func (d *dataSourceQualityGates) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	if p := providerFromData(req.ProviderData, &resp.Diagnostics); p != nil {
		d.p = *p
	}
}

func (d *dataSourceQualityGates) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var diags diag.Diagnostics

	gates, err := d.p.v2.listQualityGates()
	if err != nil {
		addV2Error(&resp.Diagnostics, "Could not read the Quality Gates", err)
		return
	}
	idx, err := loadMetricIndex(d.p.client)
	if err != nil {
		resp.Diagnostics.AddError("Could not read metrics", err.Error())
		return
	}
	defaultID, err := d.p.v2.defaultQualityGateID()
	if err != nil {
		addV2Error(&resp.Diagnostics, "Could not read the default Quality Gate", err)
		return
	}

	result := QualityGates{}
	var allQualityGates []QualityGate
	for _, gate := range gates {
		conditions, err := d.p.v2.qualityGateConditions(gate.ID)
		if err != nil {
			addV2Error(&resp.Diagnostics, "Could not read the Quality Gate conditions", err)
			return
		}
		allQualityGates = append(allQualityGates, qualityGateModel(gate, conditions, defaultID, idx, nil))
	}
	result.QualityGates = allQualityGates
	result.ID = types.StringValue(d.p.organization)

	diags = resp.State.Set(ctx, result)

	resp.Diagnostics.Append(diags...)
}
