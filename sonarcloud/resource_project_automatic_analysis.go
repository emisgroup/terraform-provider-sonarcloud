package sonarcloud

import (
	"context"
	"fmt"
	"strconv"

	"github.com/emisgroup/go-sonarcloud/sonarcloud/autoscan"
	"github.com/emisgroup/go-sonarcloud/sonarcloud/components"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/booldefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

var (
	_ resource.Resource                = &resourceProjectAutomaticAnalysis{}
	_ resource.ResourceWithConfigure   = &resourceProjectAutomaticAnalysis{}
	_ resource.ResourceWithImportState = &resourceProjectAutomaticAnalysis{}
)

type ProjectAutomaticAnalysis struct {
	ID         types.String `tfsdk:"id"`
	ProjectKey types.String `tfsdk:"project_key"`
	Enabled    types.Bool   `tfsdk:"enabled"`
}

func NewProjectAutomaticAnalysisResource() resource.Resource {
	return &resourceProjectAutomaticAnalysis{}
}

type resourceProjectAutomaticAnalysis struct {
	p sonarcloudProvider
}

func (r *resourceProjectAutomaticAnalysis) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_project_automatic_analysis"
}

func (r *resourceProjectAutomaticAnalysis) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "This resource manages Automatic Analysis (autoscan) for a project. " +
			"Automatic Analysis is only available for projects imported from, or bound to, a GitHub repository. " +
			"SonarCloud has no API to read the current state, so drift made outside Terraform is not detected. " +
			"Destroying the resource disables Automatic Analysis.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Description: "The key of the project.",
				Computed:    true,
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.UseStateForUnknown(),
				},
			},
			"project_key": schema.StringAttribute{
				Description: "The key of the project.",
				Required:    true,
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.RequiresReplace(),
				},
			},
			"enabled": schema.BoolAttribute{
				Description: "Whether Automatic Analysis is enabled. Defaults to `true`.",
				Optional:    true,
				Computed:    true,
				Default:     booldefault.StaticBool(true),
			},
		},
	}
}

func (r *resourceProjectAutomaticAnalysis) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	if p := providerFromData(req.ProviderData, &resp.Diagnostics); p != nil {
		r.p = *p
	}
}

func (r *resourceProjectAutomaticAnalysis) activate(projectKey string, enable bool) error {
	return r.p.client.Autoscan.Activation(autoscan.ActivationRequest{
		ProjectKey: projectKey,
		Enable:     strconv.FormatBool(enable),
	})
}

func (r *resourceProjectAutomaticAnalysis) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	if !checkConfigured(r.p, &resp.Diagnostics) {
		return
	}

	var plan ProjectAutomaticAnalysis
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}

	if err := r.activate(plan.ProjectKey.ValueString(), plan.Enabled.ValueBool()); err != nil {
		resp.Diagnostics.AddError(
			"Could not set Automatic Analysis",
			fmt.Sprintf("The Activation request returned an error: %+v", err),
		)
		return
	}

	plan.ID = plan.ProjectKey
	resp.Diagnostics.Append(resp.State.Set(ctx, plan)...)
}

// Read only checks that the project still exists, because SonarCloud has no API to read the Automatic Analysis state.
func (r *resourceProjectAutomaticAnalysis) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state ProjectAutomaticAnalysis
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	if _, err := r.p.client.Components.Show(components.ShowRequest{Component: state.ProjectKey.ValueString()}); err != nil {
		if isAPINotFound(err) {
			resp.State.RemoveResource(ctx)
			return
		}
		resp.Diagnostics.AddError(
			"Could not read the project",
			fmt.Sprintf("The Show request returned an error: %+v", err),
		)
		return
	}
	if state.Enabled.IsNull() {
		state.Enabled = types.BoolValue(true)
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, state)...)
}

func (r *resourceProjectAutomaticAnalysis) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan ProjectAutomaticAnalysis
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}

	if err := r.activate(plan.ProjectKey.ValueString(), plan.Enabled.ValueBool()); err != nil {
		resp.Diagnostics.AddError(
			"Could not set Automatic Analysis",
			fmt.Sprintf("The Activation request returned an error: %+v", err),
		)
		return
	}

	plan.ID = plan.ProjectKey
	resp.Diagnostics.Append(resp.State.Set(ctx, plan)...)
}

func (r *resourceProjectAutomaticAnalysis) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state ProjectAutomaticAnalysis
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	if err := r.activate(state.ProjectKey.ValueString(), false); err != nil && !isAPINotFound(err) {
		resp.Diagnostics.AddError(
			"Could not disable Automatic Analysis",
			fmt.Sprintf("The Activation request returned an error: %+v", err),
		)
		return
	}

	resp.State.RemoveResource(ctx)
}

func (r *resourceProjectAutomaticAnalysis) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), req.ID)...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("project_key"), req.ID)...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("enabled"), true)...)
}
