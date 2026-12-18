package sonarcloud

import (
	"context"
	"fmt"
	"sort"
	"strings"

	"github.com/emisgroup/go-sonarcloud/sonarcloud/qualityprofiles"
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
	_ resource.Resource                = &resourceQualityProfileRule{}
	_ resource.ResourceWithConfigure   = &resourceQualityProfileRule{}
	_ resource.ResourceWithImportState = &resourceQualityProfileRule{}
)

const qualityProfileRuleIDFormat = "profile_key,rule"

type QualityProfileRule struct {
	ID         types.String `tfsdk:"id"`
	ProfileKey types.String `tfsdk:"profile_key"`
	Rule       types.String `tfsdk:"rule"`
	Severity   types.String `tfsdk:"severity"`
	Params     types.Map    `tfsdk:"params"`
}

func NewQualityProfileRuleResource() resource.Resource {
	return &resourceQualityProfileRule{}
}

type resourceQualityProfileRule struct {
	p sonarcloudProvider
}

func (r *resourceQualityProfileRule) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_quality_profile_rule"
}

func (r *resourceQualityProfileRule) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "This resource activates a rule in a quality profile, optionally overriding its severity and parameters. " +
			"Destroying the resource deactivates the rule in the quality profile.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Description: "The ID of the activation, in the format `" + qualityProfileRuleIDFormat + "`.",
				Computed:    true,
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.UseStateForUnknown(),
				},
			},
			"profile_key": schema.StringAttribute{
				Description: "The key of the quality profile. Changing it forces a new resource.",
				Required:    true,
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.RequiresReplace(),
				},
			},
			"rule": schema.StringAttribute{
				Description: "The key of the rule to activate, e.g. `go:S1144`. Changing it forces a new resource.",
				Required:    true,
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.RequiresReplace(),
				},
			},
			"severity": schema.StringAttribute{
				Description: "The severity of the rule in the quality profile. One of `INFO`, `MINOR`, `MAJOR`, `CRITICAL` or `BLOCKER`. " +
					"Defaults to the severity of the rule.",
				Optional: true,
				Computed: true,
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.UseStateForUnknown(),
				},
				Validators: []validator.String{
					allowedOptions("INFO", "MINOR", "MAJOR", "CRITICAL", "BLOCKER"),
				},
			},
			"params": schema.MapAttribute{
				Description: "Parameters of the rule, as a map of parameter key to value. Parameters that aren't set keep their default value. " +
					"Only the parameters set here are tracked for drift.",
				Optional:    true,
				ElementType: types.StringType,
			},
		},
	}
}

func (r *resourceQualityProfileRule) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	if p := providerFromData(req.ProviderData, &resp.Diagnostics); p != nil {
		r.p = *p
	}
}

// encodeRuleParams encodes parameters as a semicolon separated list of key=value pairs, sorted by key.
func encodeRuleParams(params map[string]string) string {
	keys := make([]string, 0, len(params))
	for k := range params {
		keys = append(keys, k)
	}
	sort.Strings(keys)

	pairs := make([]string, 0, len(keys))
	for _, k := range keys {
		pairs = append(pairs, k+"="+params[k])
	}
	return strings.Join(pairs, ";")
}

type activeRule struct {
	severity string
	params   map[string]string
}

// findActiveRule returns the activation of the rule in the quality profile, or nil when the rule isn't active in it.
func (r *resourceQualityProfileRule) findActiveRule(profileKey, rule string) (*activeRule, error) {
	res, err := r.p.client.Rules.Show(rules.ShowRequest{
		Key:     rule,
		Actives: "true",
	})
	if err != nil {
		if isAPINotFound(err) {
			return nil, nil
		}
		return nil, err
	}

	for _, active := range res.Actives {
		if active.QProfile != profileKey {
			continue
		}
		params := make(map[string]string, len(active.Params))
		for _, p := range active.Params {
			params[p.Key] = p.Value
		}
		return &activeRule{severity: active.Severity, params: params}, nil
	}
	return nil, nil
}

func (r *resourceQualityProfileRule) activate(ctx context.Context, plan *QualityProfileRule) error {
	params := map[string]string{}
	if !plan.Params.IsNull() && !plan.Params.IsUnknown() {
		if diags := plan.Params.ElementsAs(ctx, &params, false); diags.HasError() {
			return fmt.Errorf("could not read params: %v", diags)
		}
	}

	severity := ""
	if !plan.Severity.IsUnknown() {
		severity = plan.Severity.ValueString()
	}

	err := r.p.client.Qualityprofiles.ActivateRule(qualityprofiles.ActivateRuleRequest{
		Key:      plan.ProfileKey.ValueString(),
		Rule:     plan.Rule.ValueString(),
		Severity: severity,
		Params:   encodeRuleParams(params),
	})
	if err != nil {
		return fmt.Errorf("the ActivateRule request returned an error: %+v", err)
	}

	active, err := r.findActiveRule(plan.ProfileKey.ValueString(), plan.Rule.ValueString())
	if err != nil {
		return fmt.Errorf("could not read the activated rule: %+v", err)
	}
	if active == nil {
		return fmt.Errorf("rule %q is not active in quality profile %q after activating it", plan.Rule.ValueString(), plan.ProfileKey.ValueString())
	}

	plan.ID = types.StringValue(joinID(plan.ProfileKey.ValueString(), plan.Rule.ValueString()))
	plan.Severity = types.StringValue(active.severity)
	return nil
}

func (r *resourceQualityProfileRule) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	if !checkConfigured(r.p, &resp.Diagnostics) {
		return
	}

	var plan QualityProfileRule
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}

	if err := r.activate(ctx, &plan); err != nil {
		resp.Diagnostics.AddError("Could not activate the rule in the quality profile", err.Error())
		return
	}

	resp.Diagnostics.Append(resp.State.Set(ctx, plan)...)
}

func (r *resourceQualityProfileRule) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state QualityProfileRule
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	active, err := r.findActiveRule(state.ProfileKey.ValueString(), state.Rule.ValueString())
	if err != nil {
		resp.Diagnostics.AddError(
			"Could not read the rule activation",
			fmt.Sprintf("The Show request returned an error: %+v", err),
		)
		return
	}
	if active == nil {
		resp.State.RemoveResource(ctx)
		return
	}

	state.ID = types.StringValue(joinID(state.ProfileKey.ValueString(), state.Rule.ValueString()))
	state.Severity = types.StringValue(active.severity)

	// Only track the parameters that are managed, because the API also returns every defaulted parameter.
	if !state.Params.IsNull() {
		prior := map[string]string{}
		resp.Diagnostics.Append(state.Params.ElementsAs(ctx, &prior, false)...)
		if resp.Diagnostics.HasError() {
			return
		}
		current := make(map[string]string, len(prior))
		for k := range prior {
			if v, ok := active.params[k]; ok {
				current[k] = v
			}
		}
		params, diags := types.MapValueFrom(ctx, types.StringType, current)
		resp.Diagnostics.Append(diags...)
		state.Params = params
	}

	resp.Diagnostics.Append(resp.State.Set(ctx, state)...)
}

func (r *resourceQualityProfileRule) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan QualityProfileRule
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}

	if err := r.activate(ctx, &plan); err != nil {
		resp.Diagnostics.AddError("Could not update the rule in the quality profile", err.Error())
		return
	}

	resp.Diagnostics.Append(resp.State.Set(ctx, plan)...)
}

func (r *resourceQualityProfileRule) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state QualityProfileRule
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	err := r.p.client.Qualityprofiles.DeactivateRule(qualityprofiles.DeactivateRuleRequest{
		Key:  state.ProfileKey.ValueString(),
		Rule: state.Rule.ValueString(),
	})
	if err != nil {
		resp.Diagnostics.AddError(
			"Could not deactivate the rule in the quality profile",
			fmt.Sprintf("The DeactivateRule request returned an error: %+v", err),
		)
		return
	}

	resp.State.RemoveResource(ctx)
}

func (r *resourceQualityProfileRule) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	parts, err := splitID(req.ID, 2, qualityProfileRuleIDFormat)
	if err != nil {
		resp.Diagnostics.AddError("Invalid import ID", err.Error())
		return
	}
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), req.ID)...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("profile_key"), parts[0])...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("rule"), parts[1])...)
}
