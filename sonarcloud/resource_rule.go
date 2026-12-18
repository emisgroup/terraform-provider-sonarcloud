package sonarcloud

import (
	"context"
	"fmt"
	"sort"
	"strings"

	"github.com/emisgroup/go-sonarcloud/sonarcloud"
	"github.com/emisgroup/go-sonarcloud/sonarcloud/rules"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

var (
	_ resource.Resource                = &resourceRule{}
	_ resource.ResourceWithConfigure   = &resourceRule{}
	_ resource.ResourceWithImportState = &resourceRule{}
)

type Rule struct {
	ID           types.String `tfsdk:"id"`
	Key          types.String `tfsdk:"key"`
	MarkdownNote types.String `tfsdk:"markdown_note"`
	Tags         types.Set    `tfsdk:"tags"`
}

// ruleUpdateRequest mirrors rules.UpdateRequest without omitempty, so that an empty note or tag list can be sent to clear them.
type ruleUpdateRequest struct {
	Key          string `form:"key"`
	Organization string `form:"organization"`
	MarkdownNote string `form:"markdown_note"`
	Tags         string `form:"tags"`
}

func NewRuleResource() resource.Resource {
	return &resourceRule{}
}

type resourceRule struct {
	p sonarcloudProvider
}

func (r *resourceRule) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_rule"
}

func (r *resourceRule) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "This resource manages the organization-level customization of an existing rule: its note and custom tags. " +
			"Destroying the resource clears the note and the custom tags.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Description: "The key of the rule.",
				Computed:    true,
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.UseStateForUnknown(),
				},
			},
			"key": schema.StringAttribute{
				Description: "The key of the rule, e.g. `go:S1144`. Changing it forces a new resource.",
				Required:    true,
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.RequiresReplace(),
				},
			},
			"markdown_note": schema.StringAttribute{
				Description: "A note on the rule, in markdown format. Omit to remove the note.",
				Optional:    true,
			},
			"tags": schema.SetAttribute{
				Description: "Custom tags of the rule. These are in addition to the built-in system tags. Omit to remove all custom tags. Tags must be lowercase and may contain only letters, digits, `+`, `#`, `.` and `-`.",
				Optional:    true,
				ElementType: types.StringType,
				Validators:  []validator.Set{validTags()},
			},
		},
	}
}

func (r *resourceRule) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	if p := providerFromData(req.ProviderData, &resp.Diagnostics); p != nil {
		r.p = *p
	}
}

func (r *resourceRule) update(key, note string, tags []string) error {
	sort.Strings(tags)
	return sonarcloud.Post(r.p.client, "/rules/update", ruleUpdateRequest{
		Key:          key,
		Organization: r.p.organization,
		MarkdownNote: note,
		Tags:         strings.Join(tags, ","),
	})
}

func (r *resourceRule) apply(ctx context.Context, plan *Rule) error {
	tags := []string{}
	if !plan.Tags.IsNull() && !plan.Tags.IsUnknown() {
		if diags := plan.Tags.ElementsAs(ctx, &tags, false); diags.HasError() {
			return fmt.Errorf("could not read tags: %v", diags)
		}
	}
	if err := r.update(plan.Key.ValueString(), plan.MarkdownNote.ValueString(), tags); err != nil {
		return fmt.Errorf("the Update request returned an error: %+v", err)
	}
	plan.ID = plan.Key
	return nil
}

func (r *resourceRule) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	if !checkConfigured(r.p, &resp.Diagnostics) {
		return
	}

	var plan Rule
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}

	if err := r.apply(ctx, &plan); err != nil {
		resp.Diagnostics.AddError("Could not update the rule", err.Error())
		return
	}

	resp.Diagnostics.Append(resp.State.Set(ctx, plan)...)
}

func (r *resourceRule) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state Rule
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	res, err := r.p.client.Rules.Show(rules.ShowRequest{
		Key: state.Key.ValueString(),
	})
	if err != nil {
		if isAPINotFound(err) {
			resp.State.RemoveResource(ctx)
			return
		}
		resp.Diagnostics.AddError(
			"Could not read the rule",
			fmt.Sprintf("The Show request returned an error: %+v", err),
		)
		return
	}

	state.ID = types.StringValue(res.Rule.Key)
	state.Key = types.StringValue(res.Rule.Key)

	if res.Rule.MdNote == "" {
		state.MarkdownNote = types.StringNull()
	} else {
		state.MarkdownNote = types.StringValue(res.Rule.MdNote)
	}

	// Keep a configured empty set as is, but otherwise represent no tags as null.
	if len(res.Rule.Tags) == 0 && state.Tags.IsNull() {
		state.Tags = types.SetNull(types.StringType)
	} else {
		tags, diags := types.SetValueFrom(ctx, types.StringType, append([]string{}, res.Rule.Tags...))
		resp.Diagnostics.Append(diags...)
		state.Tags = tags
	}

	resp.Diagnostics.Append(resp.State.Set(ctx, state)...)
}

func (r *resourceRule) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan Rule
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}

	if err := r.apply(ctx, &plan); err != nil {
		resp.Diagnostics.AddError("Could not update the rule", err.Error())
		return
	}

	resp.Diagnostics.Append(resp.State.Set(ctx, plan)...)
}

func (r *resourceRule) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state Rule
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	if err := r.update(state.Key.ValueString(), "", nil); err != nil {
		resp.Diagnostics.AddError(
			"Could not clear the note and tags of the rule",
			fmt.Sprintf("The Update request returned an error: %+v", err),
		)
		return
	}

	resp.State.RemoveResource(ctx)
}

func (r *resourceRule) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), req.ID)...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("key"), req.ID)...)
}
