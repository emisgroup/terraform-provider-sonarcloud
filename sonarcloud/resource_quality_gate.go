package sonarcloud

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strconv"

	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/boolplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/float64planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
)

var (
	_ resource.Resource                = &resourceQualityGate{}
	_ resource.ResourceWithConfigure   = &resourceQualityGate{}
	_ resource.ResourceWithImportState = &resourceQualityGate{}
)

func NewQualityGateResource() resource.Resource {
	return &resourceQualityGate{}
}

type resourceQualityGate struct {
	p sonarcloudProvider
}

func (r *resourceQualityGate) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_quality_gate"
}

func (r *resourceQualityGate) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "This resource manages a Quality Gate using the SonarCloud Web API v2 (`/quality-gates`).",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Description: "Implicit Terraform ID",
				Computed:    true,
			},
			"gate_id": schema.Float64Attribute{
				Description: "Id computed by SonarCloud servers",
				Computed:    true,
				PlanModifiers: []planmodifier.Float64{
					float64planmodifier.UseStateForUnknown(),
				},
			},
			"name": schema.StringAttribute{
				Description: "Name of the Quality Gate.",
				Required:    true,
			},
			"is_built_in": schema.BoolAttribute{
				Description: "Defines whether the quality gate is built in.",
				Computed:    true,
				PlanModifiers: []planmodifier.Bool{
					boolplanmodifier.UseStateForUnknown(),
				},
			},
			"is_default": schema.BoolAttribute{
				Description: "Defines whether the quality gate is the default gate for an organization. **WARNING**: Must be assigned to one quality gate per organization at all times.",
				Optional:    true,
				Computed:    true,
				PlanModifiers: []planmodifier.Bool{
					boolplanmodifier.UseStateForUnknown(),
				},
			},
			"conditions": schema.SetNestedAttribute{
				Optional:    true,
				Description: "The conditions of this quality gate. Please query https://sonarcloud.io/api/metrics/search for an up-to-date list of conditions.",
				NestedObject: schema.NestedAttributeObject{
					Attributes: map[string]schema.Attribute{
						"id": schema.Float64Attribute{
							Description: "Index/ID of the Condition.",
							Computed:    true,
							PlanModifiers: []planmodifier.Float64{
								float64planmodifier.UseStateForUnknown(),
							},
						},
						"metric": schema.StringAttribute{
							Description: "The metric on which the condition is based.",
							Required:    true,
							PlanModifiers: []planmodifier.String{
								stringplanmodifier.UseStateForUnknown(),
							},
						},
						"op": schema.StringAttribute{
							Description: "Operation on which the metric is evaluated must be either: LT, GT.",
							Optional:    true,
							Validators: []validator.String{
								allowedOptions("LT", "GT"),
							},
							PlanModifiers: []planmodifier.String{
								stringplanmodifier.UseStateForUnknown(),
							},
						},
						"error": schema.StringAttribute{
							Description: "The value on which the condition errors.",
							Required:    true,
							PlanModifiers: []planmodifier.String{
								stringplanmodifier.UseStateForUnknown(),
							},
						},
					},
				},
			},
		},
	}
}

func (r *resourceQualityGate) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	if p := providerFromData(req.ProviderData, &resp.Diagnostics); p != nil {
		r.p = *p
	}
}

func (r *resourceQualityGate) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	if !checkConfigured(r.p, &resp.Diagnostics) {
		return
	}

	var plan QualityGate
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}

	idx, err := loadMetricIndex(r.p.client)
	if err != nil {
		resp.Diagnostics.AddError("Could not read metrics", err.Error())
		return
	}
	orgID, err := r.p.v2.OrganizationID()
	if err != nil {
		resp.Diagnostics.AddError("Could not resolve organization", err.Error())
		return
	}

	var gate v2QualityGate
	body := map[string]string{"name": plan.Name.ValueString(), "organizationId": orgID}
	if err := r.p.v2.do(http.MethodPost, "/quality-gates/quality-gates", nil, body, &gate); err != nil {
		addV2Error(&resp.Diagnostics, "Could not create the Quality Gate", err)
		return
	}

	if plan.IsDefault.ValueBool() {
		if err := r.p.v2.setDefaultQualityGate(gate.ID); err != nil {
			addV2Error(&resp.Diagnostics, "Could not set Quality Gate as default", err)
		}
	}

	for _, c := range plan.Conditions {
		if err := r.createCondition(gate.ID, c, idx); err != nil {
			addV2Error(&resp.Diagnostics, "Could not create a Condition", err)
			break
		}
	}

	result, err := readQualityGate(r.p.v2, gate, idx, conditionsByMetric(plan.Conditions))
	if err != nil {
		addV2Error(&resp.Diagnostics, "Could not read the Quality Gate", err)
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, result)...)
}

func (r *resourceQualityGate) createCondition(gateID string, c Condition, idx metricIndex) error {
	body, err := idx.conditionRequest(c)
	if err != nil {
		return err
	}
	body.QualityGateID = gateID
	return r.p.v2.do(http.MethodPost, "/quality-gates/conditions", nil, body, nil)
}

// findGate looks the gate up by its legacy ID, or by name when the ID is not known yet (after an import).
func (r *resourceQualityGate) findGate(state QualityGate) (v2QualityGate, bool, error) {
	gates, err := r.p.v2.listQualityGates()
	if err != nil {
		return v2QualityGate{}, false, err
	}
	if !state.GateId.IsNull() && !state.GateId.IsUnknown() {
		g, ok := findQualityGateByRef(gates, strconv.FormatInt(int64(state.GateId.ValueFloat64()), 10))
		return g, ok, nil
	}
	g, ok := findQualityGateByName(gates, state.Name.ValueString())
	return g, ok, nil
}

func (r *resourceQualityGate) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state QualityGate
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	gate, ok, err := r.findGate(state)
	if err != nil {
		addV2Error(&resp.Diagnostics, "Could not read the Quality Gate(s)", err)
		return
	}
	if !ok {
		resp.State.RemoveResource(ctx)
		return
	}
	idx, err := loadMetricIndex(r.p.client)
	if err != nil {
		resp.Diagnostics.AddError("Could not read metrics", err.Error())
		return
	}
	result, err := readQualityGate(r.p.v2, gate, idx, conditionsByMetric(state.Conditions))
	if errors.Is(err, errV2NotFound) {
		resp.State.RemoveResource(ctx)
		return
	}
	if err != nil {
		addV2Error(&resp.Diagnostics, "Could not read the Quality Gate", err)
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, result)...)
}

func (r *resourceQualityGate) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var state, plan QualityGate
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}

	gate, ok, err := r.findGate(state)
	if err != nil {
		addV2Error(&resp.Diagnostics, "Could not read the Quality Gate", err)
		return
	}
	if !ok {
		resp.Diagnostics.AddError("Quality Gate not found", fmt.Sprintf("The quality gate %s no longer exists.", state.ID.ValueString()))
		return
	}

	if !state.Name.Equal(plan.Name) {
		body := map[string]string{"name": plan.Name.ValueString()}
		if err := r.p.v2.do(http.MethodPatch, "/quality-gates/quality-gates/"+url.PathEscape(gate.ID), nil, body, nil); err != nil {
			addV2Error(&resp.Diagnostics, "Could not update Quality Gate Name.", err)
			return
		}
		gate.Name = plan.Name.ValueString()
	}

	if !plan.IsDefault.IsUnknown() && !state.IsDefault.Equal(plan.IsDefault) {
		if plan.IsDefault.ValueBool() {
			err = r.p.v2.setDefaultQualityGate(gate.ID)
		} else {
			err = r.p.v2.resetDefaultQualityGate()
		}
		if err != nil {
			addV2Error(&resp.Diagnostics, "Could not change the default Quality Gate", err)
			return
		}
	}

	idx, err := loadMetricIndex(r.p.client)
	if err != nil {
		resp.Diagnostics.AddError("Could not read metrics", err.Error())
		return
	}
	current, err := r.p.v2.qualityGateConditions(gate.ID)
	if err != nil {
		addV2Error(&resp.Diagnostics, "Could not read the Quality Gate conditions", err)
		return
	}
	toCreate, toUpdate, toDelete, err := diffConditionsV2(current, plan.Conditions, idx)
	if err != nil {
		resp.Diagnostics.AddError("Invalid Quality Gate condition", err.Error())
		return
	}
	for _, c := range toDelete {
		if err := r.p.v2.do(http.MethodDelete, "/quality-gates/conditions/"+url.PathEscape(c.ID), nil, nil, nil); err != nil && !errors.Is(err, errV2NotFound) {
			addV2Error(&resp.Diagnostics, "Could not delete QualityGate condition", err)
			return
		}
	}
	for _, c := range toUpdate {
		id := c.ID
		c.ID = ""
		if err := r.p.v2.do(http.MethodPatch, "/quality-gates/conditions/"+url.PathEscape(id), nil, c, nil); err != nil {
			addV2Error(&resp.Diagnostics, "Could not update QualityGate condition", err)
			return
		}
	}
	for _, c := range toCreate {
		c.QualityGateID = gate.ID
		if err := r.p.v2.do(http.MethodPost, "/quality-gates/conditions", nil, c, nil); err != nil {
			addV2Error(&resp.Diagnostics, "Could not create QualityGate condition", err)
			return
		}
	}

	result, err := readQualityGate(r.p.v2, gate, idx, conditionsByMetric(plan.Conditions))
	if err != nil {
		addV2Error(&resp.Diagnostics, "Could not read the Quality Gate", err)
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, result)...)
}

func (r *resourceQualityGate) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state QualityGate
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	gate, ok, err := r.findGate(state)
	if err != nil {
		addV2Error(&resp.Diagnostics, "Could not read the Quality Gate", err)
		return
	}
	if !ok {
		resp.State.RemoveResource(ctx)
		return
	}

	defaultID, err := r.p.v2.defaultQualityGateID()
	if err != nil {
		addV2Error(&resp.Diagnostics, "Could not read the default Quality Gate", err)
		return
	}
	if defaultID == gate.ID {
		if err := r.p.v2.resetDefaultQualityGate(); err != nil {
			addV2Error(&resp.Diagnostics, "Could not reset Organization's default quality gate pre-delete", err)
			return
		}
	}

	v2Delete(ctx, r.p.v2, "/quality-gates/quality-gates/"+url.PathEscape(gate.ID), resp, "quality gate")
}

func (r *resourceQualityGate) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	resource.ImportStatePassthroughID(ctx, path.Root("name"), req, resp)
}

// diffConditionsV2 returns the requests needed to turn the current conditions of a gate into the planned ones.
// Conditions are matched by metric. Updated conditions carry the ID of the existing condition.
func diffConditionsV2(current []v2QualityGateCondition, planned []Condition, idx metricIndex) (create, update, remove []v2QualityGateCondition, err error) {
	existing := make(map[int64]v2QualityGateCondition, len(current))
	for _, c := range current {
		existing[c.LegacyMetricID] = c
	}
	wanted := make(map[int64]bool, len(planned))
	for _, p := range planned {
		want, err := idx.conditionRequest(p)
		if err != nil {
			return nil, nil, nil, err
		}
		wanted[want.LegacyMetricID] = true
		have, ok := existing[want.LegacyMetricID]
		switch {
		case !ok:
			create = append(create, want)
		case have.Operator != want.Operator || have.Threshold != want.Threshold:
			want.ID = have.ID
			update = append(update, want)
		}
	}
	for _, c := range current {
		if !wanted[c.LegacyMetricID] {
			remove = append(remove, c)
		}
	}
	return create, update, remove, nil
}
