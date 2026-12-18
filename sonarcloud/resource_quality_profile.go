package sonarcloud

import (
	"context"
	"fmt"

	"github.com/emisgroup/go-sonarcloud/sonarcloud"
	"github.com/emisgroup/go-sonarcloud/sonarcloud/qualityprofiles"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/boolplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

var (
	_ resource.Resource                = &resourceQualityProfile{}
	_ resource.ResourceWithConfigure   = &resourceQualityProfile{}
	_ resource.ResourceWithImportState = &resourceQualityProfile{}
)

type QualityProfile struct {
	ID        types.String `tfsdk:"id"`
	Key       types.String `tfsdk:"key"`
	Name      types.String `tfsdk:"name"`
	Language  types.String `tfsdk:"language"`
	Parent    types.String `tfsdk:"parent"`
	IsDefault types.Bool   `tfsdk:"is_default"`
}

func NewQualityProfileResource() resource.Resource {
	return &resourceQualityProfile{}
}

type resourceQualityProfile struct {
	p sonarcloudProvider
}

func (r *resourceQualityProfile) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_quality_profile"
}

func (r *resourceQualityProfile) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "This resource manages a quality profile in the organization. " +
			"A quality profile that is the default for its language, or that has child profiles, can't be deleted until that is changed.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Description: "The key of the quality profile.",
				Computed:    true,
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.UseStateForUnknown(),
				},
			},
			"key": schema.StringAttribute{
				Description: "The key of the quality profile.",
				Computed:    true,
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.UseStateForUnknown(),
				},
			},
			"name": schema.StringAttribute{
				Description: "The name of the quality profile. Changing it renames the profile in place.",
				Required:    true,
			},
			"language": schema.StringAttribute{
				Description: "The language key of the quality profile, e.g. `go` or `java` (see `api/languages/list`). Changing it forces a new resource.",
				Required:    true,
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.RequiresReplace(),
				},
			},
			"parent": schema.StringAttribute{
				Description: "The name of the parent quality profile to inherit rules from. The parent must use the same language. " +
					"Omit to not inherit from any profile; removing it breaks the inheritance link, deactivating all inherited rules that are not overridden.",
				Optional: true,
			},
			"is_default": schema.BoolAttribute{
				Description: "Whether this quality profile is the default for its language. Use `sonarcloud_quality_profile_default` to change it.",
				Computed:    true,
				PlanModifiers: []planmodifier.Bool{
					boolplanmodifier.UseStateForUnknown(),
				},
			},
		},
	}
}

func (r *resourceQualityProfile) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	if p := providerFromData(req.ProviderData, &resp.Diagnostics); p != nil {
		r.p = *p
	}
}

func (r *resourceQualityProfile) changeParent(state QualityProfile) error {
	return r.p.client.Qualityprofiles.ChangeParent(qualityprofiles.ChangeParentRequest{
		Organization:         r.p.organization,
		Language:             state.Language.ValueString(),
		QualityProfile:       state.Name.ValueString(),
		ParentQualityProfile: state.Parent.ValueString(),
	})
}

func (r *resourceQualityProfile) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	if !checkConfigured(r.p, &resp.Diagnostics) {
		return
	}

	var plan QualityProfile
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}

	res, err := r.p.client.Qualityprofiles.Create(qualityprofiles.CreateRequest{
		Organization: r.p.organization,
		Language:     plan.Language.ValueString(),
		Name:         plan.Name.ValueString(),
	})
	if err != nil {
		resp.Diagnostics.AddError(
			"Could not create the quality profile",
			fmt.Sprintf("The Create request returned an error: %+v", err),
		)
		return
	}

	plan.Key = types.StringValue(res.Profile.Key)
	plan.ID = plan.Key
	plan.IsDefault = types.BoolValue(res.Profile.IsDefault)

	if plan.Parent.ValueString() != "" {
		if err := r.changeParent(plan); err != nil {
			// Save the created profile so that it isn't orphaned.
			plan.Parent = types.StringNull()
			resp.Diagnostics.Append(resp.State.Set(ctx, plan)...)
			resp.Diagnostics.AddError(
				"Could not set the parent of the quality profile",
				fmt.Sprintf("The ChangeParent request returned an error: %+v", err),
			)
			return
		}
	}

	resp.Diagnostics.Append(resp.State.Set(ctx, plan)...)
}

func (r *resourceQualityProfile) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state QualityProfile
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	res, err := r.p.client.Qualityprofiles.Search(qualityprofiles.SearchRequest{
		Language: state.Language.ValueString(),
	})
	if err != nil {
		resp.Diagnostics.AddError(
			"Could not read the quality profile",
			fmt.Sprintf("The Search request returned an error: %+v", err),
		)
		return
	}

	key := state.Key.ValueString()
	if key == "" {
		key = state.ID.ValueString()
	}

	found := false
	for _, profile := range res.Profiles {
		if profile.Key != key {
			continue
		}
		found = true
		state.ID = types.StringValue(profile.Key)
		state.Key = types.StringValue(profile.Key)
		state.Name = types.StringValue(profile.Name)
		state.Language = types.StringValue(profile.Language)
		state.IsDefault = types.BoolValue(profile.IsDefault)

		parent := profile.ParentName
		if parent == "" && profile.ParentKey != "" {
			for _, candidate := range res.Profiles {
				if candidate.Key == profile.ParentKey {
					parent = candidate.Name
					break
				}
			}
		}
		if parent == "" {
			state.Parent = types.StringNull()
		} else {
			state.Parent = types.StringValue(parent)
		}
		break
	}

	if !found {
		resp.State.RemoveResource(ctx)
		return
	}

	resp.Diagnostics.Append(resp.State.Set(ctx, state)...)
}

func (r *resourceQualityProfile) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan, state QualityProfile
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	if !plan.Name.Equal(state.Name) {
		err := r.p.client.Qualityprofiles.Rename(qualityprofiles.RenameRequest{
			Key:  state.Key.ValueString(),
			Name: plan.Name.ValueString(),
		})
		if err != nil {
			resp.Diagnostics.AddError(
				"Could not rename the quality profile",
				fmt.Sprintf("The Rename request returned an error: %+v", err),
			)
			return
		}
	}

	if plan.Parent.ValueString() != state.Parent.ValueString() {
		if err := r.changeParent(plan); err != nil {
			resp.Diagnostics.AddError(
				"Could not change the parent of the quality profile",
				fmt.Sprintf("The ChangeParent request returned an error: %+v", err),
			)
			return
		}
	}

	plan.ID = state.Key
	plan.Key = state.Key
	if plan.IsDefault.IsUnknown() {
		plan.IsDefault = state.IsDefault
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, plan)...)
}

func (r *resourceQualityProfile) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state QualityProfile
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	err := r.p.client.Qualityprofiles.Delete(qualityprofiles.DeleteRequest{
		Organization:   r.p.organization,
		Language:       state.Language.ValueString(),
		QualityProfile: state.Name.ValueString(),
	})
	if err != nil {
		resp.Diagnostics.AddError(
			"Could not delete the quality profile",
			fmt.Sprintf("The Delete request returned an error: %+v", err),
		)
		return
	}

	resp.State.RemoveResource(ctx)
}

func (r *resourceQualityProfile) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), req.ID)...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("key"), req.ID)...)
}

// findQualityProfileKey returns the key of the quality profile with the given language and name, or "" if it doesn't exist.
func findQualityProfileKey(client *sonarcloud.Client, language, name string) (string, error) {
	res, err := client.Qualityprofiles.Search(qualityprofiles.SearchRequest{
		Language:       language,
		QualityProfile: name,
	})
	if err != nil {
		if isAPINotFound(err) {
			return "", nil
		}
		return "", err
	}
	for _, profile := range res.Profiles {
		if profile.Language == language && profile.Name == name {
			return profile.Key, nil
		}
	}
	return "", nil
}
