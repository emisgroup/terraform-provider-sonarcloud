package sonarcloud

import (
	"context"
	"fmt"

	"github.com/emisgroup/go-sonarcloud/sonarcloud/qualityprofiles"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

var (
	_ resource.Resource                = &resourceQualityProfileProjectAssociation{}
	_ resource.ResourceWithConfigure   = &resourceQualityProfileProjectAssociation{}
	_ resource.ResourceWithImportState = &resourceQualityProfileProjectAssociation{}
)

const qualityProfileProjectAssociationIDFormat = "language,name,project_key"

type QualityProfileProjectAssociation struct {
	ID         types.String `tfsdk:"id"`
	Language   types.String `tfsdk:"language"`
	Name       types.String `tfsdk:"name"`
	ProjectKey types.String `tfsdk:"project_key"`
}

func NewQualityProfileProjectAssociationResource() resource.Resource {
	return &resourceQualityProfileProjectAssociation{}
}

type resourceQualityProfileProjectAssociation struct {
	p sonarcloudProvider
}

func (r *resourceQualityProfileProjectAssociation) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_quality_profile_project_association"
}

func (r *resourceQualityProfileProjectAssociation) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "This resource associates a quality profile with a project, so the project uses it instead of the default profile for that language. " +
			"Destroying the resource makes the project use the default quality profile for the language again.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Description: "The ID of the association, in the format `" + qualityProfileProjectAssociationIDFormat + "`.",
				Computed:    true,
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.UseStateForUnknown(),
				},
			},
			"language": schema.StringAttribute{
				Description: "The language key of the quality profile, e.g. `go` or `java`. Changing it forces a new resource.",
				Required:    true,
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.RequiresReplace(),
				},
			},
			"name": schema.StringAttribute{
				Description: "The name of the quality profile. Changing it forces a new resource.",
				Required:    true,
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.RequiresReplace(),
				},
			},
			"project_key": schema.StringAttribute{
				Description: "The key of the project. Changing it forces a new resource.",
				Required:    true,
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.RequiresReplace(),
				},
			},
		},
	}
}

func (r *resourceQualityProfileProjectAssociation) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	if p := providerFromData(req.ProviderData, &resp.Diagnostics); p != nil {
		r.p = *p
	}
}

func (r *resourceQualityProfileProjectAssociation) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	if !checkConfigured(r.p, &resp.Diagnostics) {
		return
	}

	var plan QualityProfileProjectAssociation
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}

	err := r.p.client.Qualityprofiles.AddProject(qualityprofiles.AddProjectRequest{
		Organization:   r.p.organization,
		Language:       plan.Language.ValueString(),
		QualityProfile: plan.Name.ValueString(),
		Project:        plan.ProjectKey.ValueString(),
	})
	if err != nil {
		resp.Diagnostics.AddError(
			"Could not associate the quality profile with the project",
			fmt.Sprintf("The AddProject request returned an error: %+v", err),
		)
		return
	}

	plan.ID = types.StringValue(joinID(plan.Language.ValueString(), plan.Name.ValueString(), plan.ProjectKey.ValueString()))
	resp.Diagnostics.Append(resp.State.Set(ctx, plan)...)
}

func (r *resourceQualityProfileProjectAssociation) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state QualityProfileProjectAssociation
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	key, err := findQualityProfileKey(r.p.client, state.Language.ValueString(), state.Name.ValueString())
	if err != nil {
		resp.Diagnostics.AddError(
			"Could not read the quality profile",
			fmt.Sprintf("The Search request returned an error: %+v", err),
		)
		return
	}
	if key == "" {
		resp.State.RemoveResource(ctx)
		return
	}

	res, err := r.p.client.Qualityprofiles.ProjectsAll(qualityprofiles.ProjectsRequest{
		Key:      key,
		Selected: "selected",
	})
	if err != nil {
		resp.Diagnostics.AddError(
			"Could not read the projects of the quality profile",
			fmt.Sprintf("The ProjectsAll request returned an error: %+v", err),
		)
		return
	}

	for _, project := range res.Results {
		if project.Key == state.ProjectKey.ValueString() {
			state.ID = types.StringValue(joinID(state.Language.ValueString(), state.Name.ValueString(), state.ProjectKey.ValueString()))
			resp.Diagnostics.Append(resp.State.Set(ctx, state)...)
			return
		}
	}

	resp.State.RemoveResource(ctx)
}

// Update is never called because all attributes force replacement.
func (r *resourceQualityProfileProjectAssociation) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan QualityProfileProjectAssociation
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, plan)...)
}

func (r *resourceQualityProfileProjectAssociation) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state QualityProfileProjectAssociation
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	err := r.p.client.Qualityprofiles.RemoveProject(qualityprofiles.RemoveProjectRequest{
		Organization:   r.p.organization,
		Language:       state.Language.ValueString(),
		QualityProfile: state.Name.ValueString(),
		Project:        state.ProjectKey.ValueString(),
	})
	if err != nil {
		resp.Diagnostics.AddError(
			"Could not remove the quality profile from the project",
			fmt.Sprintf("The RemoveProject request returned an error: %+v", err),
		)
		return
	}

	resp.State.RemoveResource(ctx)
}

func (r *resourceQualityProfileProjectAssociation) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	parts, err := splitID(req.ID, 3, qualityProfileProjectAssociationIDFormat)
	if err != nil {
		resp.Diagnostics.AddError("Invalid import ID", err.Error())
		return
	}
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), req.ID)...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("language"), parts[0])...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("name"), parts[1])...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("project_key"), parts[2])...)
}
