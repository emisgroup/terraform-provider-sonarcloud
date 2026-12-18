package sonarcloud

import (
	"context"
	"fmt"
	"sort"
	"strings"

	"github.com/emisgroup/go-sonarcloud/sonarcloud"
	"github.com/emisgroup/go-sonarcloud/sonarcloud/components"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

var (
	_ resource.Resource                = &resourceProjectTags{}
	_ resource.ResourceWithConfigure   = &resourceProjectTags{}
	_ resource.ResourceWithImportState = &resourceProjectTags{}
)

type ProjectTags struct {
	ID         types.String `tfsdk:"id"`
	ProjectKey types.String `tfsdk:"project_key"`
	Tags       types.Set    `tfsdk:"tags"`
}

// projectTagsSetRequest mirrors project_tags.SetRequest without omitempty, so that an empty tag list can be sent to clear the tags.
type projectTagsSetRequest struct {
	Project string `form:"project"`
	Tags    string `form:"tags"`
}

func NewProjectTagsResource() resource.Resource {
	return &resourceProjectTags{}
}

type resourceProjectTags struct {
	p sonarcloudProvider
}

func (r *resourceProjectTags) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_project_tags"
}

func (r *resourceProjectTags) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "This resource manages the full set of tags of a project. Tags not listed here are removed from the project. " +
			"Destroying the resource removes all tags from the project.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Description: "The key of the project.",
				Computed:    true,
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.UseStateForUnknown(),
				},
			},
			"project_key": schema.StringAttribute{
				Description: "The key of the project. Changing it forces a new resource.",
				Required:    true,
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.RequiresReplace(),
				},
			},
			"tags": schema.SetAttribute{
				Description: "The tags of the project. Tags must be lowercase and may contain only letters, digits, `+`, `#`, `.` and `-`.",
				Required:    true,
				ElementType: types.StringType,
				Validators:  []validator.Set{validTags()},
			},
		},
	}
}

func (r *resourceProjectTags) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	if p := providerFromData(req.ProviderData, &resp.Diagnostics); p != nil {
		r.p = *p
	}
}

func (r *resourceProjectTags) setTags(projectKey string, tags []string) error {
	sort.Strings(tags)
	return sonarcloud.Post(r.p.client, "/project_tags/set", projectTagsSetRequest{
		Project: projectKey,
		Tags:    strings.Join(tags, ","),
	})
}

func (r *resourceProjectTags) getProjectTags(projectKey string) ([]string, error) {
	res, err := r.p.client.Components.Show(components.ShowRequest{Component: projectKey})
	if err != nil {
		return nil, err
	}
	return res.Component.Tags, nil
}

func (r *resourceProjectTags) apply(ctx context.Context, plan *ProjectTags) error {
	tags := []string{}
	if diags := plan.Tags.ElementsAs(ctx, &tags, false); diags.HasError() {
		return fmt.Errorf("could not read tags: %v", diags)
	}
	if err := r.setTags(plan.ProjectKey.ValueString(), tags); err != nil {
		return fmt.Errorf("the Set request returned an error: %+v", err)
	}
	plan.ID = plan.ProjectKey
	return nil
}

func (r *resourceProjectTags) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	if !checkConfigured(r.p, &resp.Diagnostics) {
		return
	}

	var plan ProjectTags
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}

	if err := r.apply(ctx, &plan); err != nil {
		resp.Diagnostics.AddError("Could not set the project tags", err.Error())
		return
	}

	resp.Diagnostics.Append(resp.State.Set(ctx, plan)...)
}

func (r *resourceProjectTags) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state ProjectTags
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	tags, err := r.getProjectTags(state.ProjectKey.ValueString())
	if err != nil {
		if isAPINotFound(err) {
			resp.State.RemoveResource(ctx)
			return
		}
		resp.Diagnostics.AddError(
			"Could not read the project tags",
			fmt.Sprintf("The Show request returned an error: %+v", err),
		)
		return
	}

	tagSet, diags := types.SetValueFrom(ctx, types.StringType, append([]string{}, tags...))
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	state.ID = state.ProjectKey
	state.Tags = tagSet

	resp.Diagnostics.Append(resp.State.Set(ctx, state)...)
}

func (r *resourceProjectTags) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan ProjectTags
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}

	if err := r.apply(ctx, &plan); err != nil {
		resp.Diagnostics.AddError("Could not set the project tags", err.Error())
		return
	}

	resp.Diagnostics.Append(resp.State.Set(ctx, plan)...)
}

func (r *resourceProjectTags) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state ProjectTags
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	if err := r.setTags(state.ProjectKey.ValueString(), nil); err != nil {
		resp.Diagnostics.AddError(
			"Could not remove the project tags",
			fmt.Sprintf("The Set request returned an error: %+v", err),
		)
		return
	}

	resp.State.RemoveResource(ctx)
}

func (r *resourceProjectTags) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), req.ID)...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("project_key"), req.ID)...)
}
