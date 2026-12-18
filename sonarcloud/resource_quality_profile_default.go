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
	_ resource.Resource                = &resourceQualityProfileDefault{}
	_ resource.ResourceWithConfigure   = &resourceQualityProfileDefault{}
	_ resource.ResourceWithImportState = &resourceQualityProfileDefault{}
)

type QualityProfileDefault struct {
	ID       types.String `tfsdk:"id"`
	Language types.String `tfsdk:"language"`
	Name     types.String `tfsdk:"name"`
}

func NewQualityProfileDefaultResource() resource.Resource {
	return &resourceQualityProfileDefault{}
}

type resourceQualityProfileDefault struct {
	p sonarcloudProvider
}

func (r *resourceQualityProfileDefault) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_quality_profile_default"
}

func (r *resourceQualityProfileDefault) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "This resource manages which quality profile is the default for a language in the organization. " +
			"There is always a default quality profile for each language, so destroying this resource only removes it from the Terraform state " +
			"and leaves the current default in place.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Description: "The language key.",
				Computed:    true,
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.UseStateForUnknown(),
				},
			},
			"language": schema.StringAttribute{
				Description: "The language key, e.g. `go` or `java` (see `api/languages/list`). Changing it forces a new resource.",
				Required:    true,
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.RequiresReplace(),
				},
			},
			"name": schema.StringAttribute{
				Description: "The name of the quality profile to set as the default for the language.",
				Required:    true,
			},
		},
	}
}

func (r *resourceQualityProfileDefault) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	if p := providerFromData(req.ProviderData, &resp.Diagnostics); p != nil {
		r.p = *p
	}
}

func (r *resourceQualityProfileDefault) setDefault(plan QualityProfileDefault) error {
	return r.p.client.Qualityprofiles.SetDefault(qualityprofiles.SetDefaultRequest{
		Organization:   r.p.organization,
		Language:       plan.Language.ValueString(),
		QualityProfile: plan.Name.ValueString(),
	})
}

func (r *resourceQualityProfileDefault) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	if !checkConfigured(r.p, &resp.Diagnostics) {
		return
	}

	var plan QualityProfileDefault
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}

	if err := r.setDefault(plan); err != nil {
		resp.Diagnostics.AddError(
			"Could not set the default quality profile",
			fmt.Sprintf("The SetDefault request returned an error: %+v", err),
		)
		return
	}

	plan.ID = plan.Language
	resp.Diagnostics.Append(resp.State.Set(ctx, plan)...)
}

func (r *resourceQualityProfileDefault) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state QualityProfileDefault
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	res, err := r.p.client.Qualityprofiles.Search(qualityprofiles.SearchRequest{
		Defaults: "true",
		Language: state.Language.ValueString(),
	})
	if err != nil {
		resp.Diagnostics.AddError(
			"Could not read the default quality profile",
			fmt.Sprintf("The Search request returned an error: %+v", err),
		)
		return
	}

	for _, profile := range res.Profiles {
		if profile.IsDefault && profile.Language == state.Language.ValueString() {
			state.ID = types.StringValue(profile.Language)
			state.Name = types.StringValue(profile.Name)
			resp.Diagnostics.Append(resp.State.Set(ctx, state)...)
			return
		}
	}

	resp.State.RemoveResource(ctx)
}

func (r *resourceQualityProfileDefault) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan QualityProfileDefault
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}

	if err := r.setDefault(plan); err != nil {
		resp.Diagnostics.AddError(
			"Could not set the default quality profile",
			fmt.Sprintf("The SetDefault request returned an error: %+v", err),
		)
		return
	}

	plan.ID = plan.Language
	resp.Diagnostics.Append(resp.State.Set(ctx, plan)...)
}

// Delete only removes the resource from state, because a language always has a default quality profile.
func (r *resourceQualityProfileDefault) Delete(ctx context.Context, _ resource.DeleteRequest, resp *resource.DeleteResponse) {
	resp.State.RemoveResource(ctx)
}

func (r *resourceQualityProfileDefault) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), req.ID)...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("language"), req.ID)...)
}
