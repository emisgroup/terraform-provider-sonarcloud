package sonarcloud

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"

	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

var (
	_ resource.Resource              = &resourceQualityGateSelection{}
	_ resource.ResourceWithConfigure = &resourceQualityGateSelection{}
)

func NewQualityGateSelectionResource() resource.Resource {
	return &resourceQualityGateSelection{}
}

type resourceQualityGateSelection struct {
	p sonarcloudProvider
}

func (r *resourceQualityGateSelection) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_quality_gate_selection"
}

func (r *resourceQualityGateSelection) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "This resource selects a quality gate for one or more projects using the SonarCloud Web API v2 (`/quality-gates/project-associations`).",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Description: "The implicit ID of the resource",
				Computed:    true,
			},
			"gate_id": schema.StringAttribute{
				Description: "The ID of the quality gate that is selected for the project(s): the numeric `gate_id` of `sonarcloud_quality_gate`. The v2 quality gate ID is also accepted.",
				Required:    true,
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.RequiresReplace(),
				},
			},
			"project_keys": schema.SetAttribute{
				ElementType: types.StringType,
				Description: "The Keys of the projects which have been selected on the referenced quality gate",
				Required:    true,
			},
		},
	}
}

func (r *resourceQualityGateSelection) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	if p := providerFromData(req.ProviderData, &resp.Diagnostics); p != nil {
		r.p = *p
	}
}

func (r *resourceQualityGateSelection) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	if !checkConfigured(r.p, &resp.Diagnostics) {
		return
	}

	var plan Selection
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}

	gate, ok := r.gate(plan.GateId.ValueString(), &resp.Diagnostics)
	if !ok {
		return
	}
	keys := setStrings(ctx, plan.ProjectKeys, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	if err := r.selectProjects(gate.ID, keys); err != nil {
		addV2Error(&resp.Diagnostics, "Could not create the Quality Gate Selection", err)
		return
	}

	plan.ID = plan.GateId
	resp.Diagnostics.Append(resp.State.Set(ctx, plan)...)
}

// gate resolves the gate_id attribute, which holds the legacy numeric ID (or the v2 ID) of the gate.
func (r *resourceQualityGateSelection) gate(ref string, diags *diag.Diagnostics) (v2QualityGate, bool) {
	gates, err := r.p.v2.listQualityGates()
	if err != nil {
		addV2Error(diags, "Could not read the Quality Gates", err)
		return v2QualityGate{}, false
	}
	g, ok := findQualityGateByRef(gates, ref)
	if !ok {
		diags.AddError("Quality Gate not found", fmt.Sprintf("Could not find a quality gate with ID %q.", ref))
	}
	return g, ok
}

// selectProjects associates the projects with the gate, replacing any explicit association to another gate.
func (r *resourceQualityGateSelection) selectProjects(gateID string, keys []string) error {
	if len(keys) == 0 {
		return nil
	}
	ids, err := r.p.v2.projectLegacyIDs(keys)
	if err != nil {
		return err
	}
	projectIDs := make([]string, 0, len(keys))
	for _, k := range keys {
		id, ok := ids[k]
		if !ok {
			return fmt.Errorf("project %q not found", k)
		}
		projectIDs = append(projectIDs, id)
	}
	associations, err := r.p.v2.projectAssociations(projectIDs)
	if err != nil {
		return err
	}
	existing := make(map[string]v2ProjectAssociation, len(associations))
	for _, a := range associations {
		if !a.DefaultFallback {
			existing[a.ProjectID] = a
		}
	}
	for _, id := range projectIDs {
		if a, ok := existing[id]; ok {
			if a.QualityGateID == gateID {
				continue
			}
			if err := r.p.v2.do(http.MethodDelete, "/quality-gates/project-associations/"+url.PathEscape(a.ID), nil, nil, nil); err != nil && !errors.Is(err, errV2NotFound) {
				return err
			}
		}
		body := map[string]string{"qualityGateId": gateID, "projectId": id}
		if err := r.p.v2.do(http.MethodPost, "/quality-gates/project-associations", nil, body, nil); err != nil {
			return err
		}
	}
	return nil
}

// deselectProjects removes the explicit associations of the projects with the gate, so they fall back to the default gate.
func (r *resourceQualityGateSelection) deselectProjects(gateID string, keys []string) error {
	if len(keys) == 0 {
		return nil
	}
	ids, err := r.p.v2.projectLegacyIDs(keys)
	if err != nil {
		return err
	}
	projectIDs := make([]string, 0, len(ids))
	for _, id := range ids {
		projectIDs = append(projectIDs, id)
	}
	if len(projectIDs) == 0 {
		return nil
	}
	associations, err := r.p.v2.projectAssociations(projectIDs)
	if err != nil {
		return err
	}
	for _, a := range associations {
		if a.DefaultFallback || a.QualityGateID != gateID {
			continue
		}
		if err := r.p.v2.do(http.MethodDelete, "/quality-gates/project-associations/"+url.PathEscape(a.ID), nil, nil, nil); err != nil && !errors.Is(err, errV2NotFound) {
			return err
		}
	}
	return nil
}

// selectedKeys returns the keys, out of the given ones, of the projects that use the gate.
func selectedKeys(keys []string, legacyIDs map[string]string, associations []v2ProjectAssociation, gateID string) []string {
	selected := make(map[string]bool, len(associations))
	for _, a := range associations {
		if a.QualityGateID == gateID {
			selected[a.ProjectID] = true
		}
	}
	result := make([]string, 0, len(keys))
	for _, k := range keys {
		if id, ok := legacyIDs[k]; ok && selected[id] {
			result = append(result, k)
		}
	}
	return result
}

func (r *resourceQualityGateSelection) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state Selection
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	gates, err := r.p.v2.listQualityGates()
	if err != nil {
		addV2Error(&resp.Diagnostics, "Could not Read the Quality Gate Selection", err)
		return
	}
	gate, ok := findQualityGateByRef(gates, state.GateId.ValueString())
	if !ok {
		resp.State.RemoveResource(ctx)
		return
	}

	keys := setStrings(ctx, state.ProjectKeys, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	ids, err := r.p.v2.projectLegacyIDs(keys)
	if err != nil {
		addV2Error(&resp.Diagnostics, "Could not Read the Quality Gate Selection", err)
		return
	}
	projectIDs := make([]string, 0, len(ids))
	for _, id := range ids {
		projectIDs = append(projectIDs, id)
	}
	var associations []v2ProjectAssociation
	if len(projectIDs) > 0 {
		associations, err = r.p.v2.projectAssociations(projectIDs)
		if err != nil {
			addV2Error(&resp.Diagnostics, "Could not Read the Quality Gate Selection", err)
			return
		}
	}

	selected := selectedKeys(keys, ids, associations, gate.ID)
	if len(selected) == 0 {
		resp.State.RemoveResource(ctx)
		return
	}
	state.ID = state.GateId
	state.ProjectKeys = stringSet(selected)
	resp.Diagnostics.Append(resp.State.Set(ctx, state)...)
}

func (r *resourceQualityGateSelection) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var state, plan Selection
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}

	gate, ok := r.gate(state.GateId.ValueString(), &resp.Diagnostics)
	if !ok {
		return
	}

	sel, rem := diffSelection(state, plan)
	if err := r.deselectProjects(gate.ID, attrStrings(rem)); err != nil {
		addV2Error(&resp.Diagnostics, "Could not Deselect the Quality Gate", err)
		return
	}
	if err := r.selectProjects(gate.ID, attrStrings(sel)); err != nil {
		addV2Error(&resp.Diagnostics, "Could not Select the Quality Gate", err)
		return
	}

	plan.ID = state.GateId
	plan.GateId = state.GateId
	resp.Diagnostics.Append(resp.State.Set(ctx, plan)...)
}

func (r *resourceQualityGateSelection) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state Selection
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	gates, err := r.p.v2.listQualityGates()
	if err != nil {
		addV2Error(&resp.Diagnostics, "Could not Deselect the Quality Gate Selection", err)
		return
	}
	if gate, ok := findQualityGateByRef(gates, state.GateId.ValueString()); ok {
		keys := setStrings(ctx, state.ProjectKeys, &resp.Diagnostics)
		if err := r.deselectProjects(gate.ID, keys); err != nil {
			addV2Error(&resp.Diagnostics, "Could not Deselect the Quality Gate Selection", err)
			return
		}
	}
	resp.State.RemoveResource(ctx)
}

func attrStrings(values []attr.Value) []string {
	out := make([]string, 0, len(values))
	for _, v := range values {
		out = append(out, v.(types.String).ValueString())
	}
	return out
}

func diffSelection(state, plan Selection) (sel, rem []attr.Value) {
	for _, old := range state.ProjectKeys.Elements() {
		// assume that old is a string
		if !containSelection(plan.ProjectKeys.Elements(), old.(types.String).ValueString()) {
			rem = append(rem, types.StringValue(old.(types.String).ValueString()))
		}
	}
	for _, new := range plan.ProjectKeys.Elements() {
		// assume that new is a string
		if !containSelection(state.ProjectKeys.Elements(), new.(types.String).ValueString()) {
			sel = append(sel, types.StringValue(new.(types.String).ValueString()))
		}
	}

	return sel, rem
}

// Check if a condition is contained in a condition list
func containSelection(list []attr.Value, item string) bool {
	for _, c := range list {
		if c.Equal(types.StringValue(item)) {
			return true
		}
	}
	return false
}
