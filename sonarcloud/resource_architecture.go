package sonarcloud

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"reflect"

	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

var (
	_ resource.Resource                = &resourceProjectIntendedArchitecture{}
	_ resource.ResourceWithConfigure   = &resourceProjectIntendedArchitecture{}
	_ resource.ResourceWithImportState = &resourceProjectIntendedArchitecture{}
	_ resource.Resource                = &resourceProjectDirective{}
	_ resource.ResourceWithConfigure   = &resourceProjectDirective{}
	_ resource.ResourceWithImportState = &resourceProjectDirective{}
)

var architectureEcosystems = []string{"java", "js", "ts", "py", "cs", "go", "rust", "kotlin", "c", "cpp"}

// ProjectIntendedArchitecture

type ProjectIntendedArchitecture struct {
	ID           types.String `tfsdk:"id"`
	ProjectID    types.String `tfsdk:"project_id"`
	Perspectives types.String `tfsdk:"perspectives"`
}

type v2IntendedArchitecture struct {
	ID           string          `json:"id,omitempty"`
	ProjectID    string          `json:"projectId,omitempty"`
	Perspectives json.RawMessage `json:"perspectives"`
}

func NewProjectIntendedArchitectureResource() resource.Resource {
	return &resourceProjectIntendedArchitecture{}
}

type resourceProjectIntendedArchitecture struct {
	v2Base
}

func (r *resourceProjectIntendedArchitecture) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_project_intended_architecture"
}

func (r *resourceProjectIntendedArchitecture) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "This resource manages the intended architecture model of a project using the SonarCloud Web API v2 " +
			"(`/project-intended-architectures`). A project has at most one intended architecture.",
		Attributes: map[string]schema.Attribute{
			"id":         computedIDAttribute("The UUID of the intended architecture."),
			"project_id": immutableStringAttribute("The ID of the project (the project entity ID, `id` in `GET /projects/projects`)."),
			"perspectives": schema.StringAttribute{
				Description: "The full set of perspectives, one per language, as a JSON array (use `jsonencode`). Each perspective has " +
					"`qualifiers` (`file` or `namespace`), `language`, `groups`, `constraints` and optionally `label` and `description`; " +
					"see the `CreateIntendedArchitectureRequest` schema of the SonarCloud architecture API. Differences in formatting, " +
					"key order and `null` values are ignored.",
				Required:   true,
				Validators: []validator.String{jsonArrayValidator{}},
			},
		},
	}
}

// normalizeJSON decodes a JSON document and removes object keys whose value is null, so that documents differing only
// in formatting, key order or explicit nulls compare as equal.
func normalizeJSON(s string) (any, error) {
	var v any
	if err := json.Unmarshal([]byte(s), &v); err != nil {
		return nil, err
	}
	return stripNulls(v), nil
}

func stripNulls(v any) any {
	switch t := v.(type) {
	case map[string]any:
		for k, e := range t {
			if e == nil {
				delete(t, k)
				continue
			}
			t[k] = stripNulls(e)
		}
	case []any:
		for i, e := range t {
			t[i] = stripNulls(e)
		}
	}
	return v
}

// jsonSemanticValue returns prev when it is semantically equal to the JSON returned by the API, so formatting
// differences do not show as drift.
func jsonSemanticValue(api json.RawMessage, prev types.String) types.String {
	if !prev.IsNull() && !prev.IsUnknown() {
		a, errA := normalizeJSON(string(api))
		b, errB := normalizeJSON(prev.ValueString())
		if errA == nil && errB == nil && reflect.DeepEqual(a, b) {
			return prev
		}
	}
	return types.StringValue(string(api))
}

type jsonArrayValidator struct{}

func (v jsonArrayValidator) Description(_ context.Context) string {
	return "value must be a JSON array"
}

func (v jsonArrayValidator) MarkdownDescription(ctx context.Context) string {
	return v.Description(ctx)
}

func (v jsonArrayValidator) ValidateString(_ context.Context, req validator.StringRequest, resp *validator.StringResponse) {
	if req.ConfigValue.IsNull() || req.ConfigValue.IsUnknown() {
		return
	}
	var a []json.RawMessage
	if err := json.Unmarshal([]byte(req.ConfigValue.ValueString()), &a); err != nil {
		resp.Diagnostics.AddAttributeError(req.Path, "Invalid JSON array", err.Error())
	}
}

func (r *resourceProjectIntendedArchitecture) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	if !checkConfigured(r.p, &resp.Diagnostics) {
		return
	}
	var plan ProjectIntendedArchitecture
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	body := v2IntendedArchitecture{ProjectID: plan.ProjectID.ValueString(), Perspectives: json.RawMessage(plan.Perspectives.ValueString())}
	var out v2IntendedArchitecture
	if err := r.p.v2.do(http.MethodPost, "/project-intended-architectures", nil, body, &out); err != nil {
		addV2Error(&resp.Diagnostics, "Could not create the project intended architecture", err)
		return
	}
	plan.ID = types.StringValue(out.ID)
	resp.Diagnostics.Append(resp.State.Set(ctx, plan)...)
}

func (r *resourceProjectIntendedArchitecture) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state ProjectIntendedArchitecture
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	var out struct {
		IntendedArchitectures []v2IntendedArchitecture `json:"intendedArchitectures"`
	}
	err := r.p.v2.do(http.MethodGet, "/project-intended-architectures", url.Values{"projectId": {state.ProjectID.ValueString()}}, nil, &out)
	if err != nil && !errors.Is(err, errV2NotFound) {
		addV2Error(&resp.Diagnostics, "Could not read the project intended architecture", err)
		return
	}
	for _, a := range out.IntendedArchitectures {
		if state.ID.IsNull() || state.ID.ValueString() == "" || a.ID == state.ID.ValueString() {
			state.ID = types.StringValue(a.ID)
			state.Perspectives = jsonSemanticValue(a.Perspectives, state.Perspectives)
			resp.Diagnostics.Append(resp.State.Set(ctx, state)...)
			return
		}
	}
	resp.State.RemoveResource(ctx)
}

func (r *resourceProjectIntendedArchitecture) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan, state ProjectIntendedArchitecture
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	body := v2IntendedArchitecture{Perspectives: json.RawMessage(plan.Perspectives.ValueString())}
	if err := r.p.v2.mergePatch("/project-intended-architectures/"+url.PathEscape(state.ID.ValueString()), body, nil); err != nil {
		addV2Error(&resp.Diagnostics, "Could not update the project intended architecture", err)
		return
	}
	plan.ID = state.ID
	resp.Diagnostics.Append(resp.State.Set(ctx, plan)...)
}

func (r *resourceProjectIntendedArchitecture) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state ProjectIntendedArchitecture
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	v2Delete(ctx, r.p.v2, "/project-intended-architectures/"+url.PathEscape(state.ID.ValueString()), resp, "project intended architecture")
}

func (r *resourceProjectIntendedArchitecture) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	resource.ImportStatePassthroughID(ctx, path.Root("project_id"), req, resp)
}

// ProjectDirective

type ProjectDirective struct {
	ID               types.String `tfsdk:"id"`
	ProjectID        types.String `tfsdk:"project_id"`
	Type             types.String `tfsdk:"type"`
	Ecosystem        types.String `tfsdk:"ecosystem"`
	GraphType        types.String `tfsdk:"graph_type"`
	FromNodeKey      types.String `tfsdk:"from_node_key"`
	ToNodeKey        types.String `tfsdk:"to_node_key"`
	GraphPerspective types.String `tfsdk:"graph_perspective"`
	Description      types.String `tfsdk:"description"`
	Origin           types.String `tfsdk:"origin"`
}

type v2ProjectDirective struct {
	ID               string  `json:"id,omitempty"`
	ProjectID        string  `json:"projectId,omitempty"`
	Type             string  `json:"type"`
	Ecosystem        string  `json:"ecosystem"`
	GraphType        string  `json:"graphType"`
	FromNodeKey      string  `json:"fromNodeKey"`
	ToNodeKey        string  `json:"toNodeKey"`
	GraphPerspective *string `json:"graphPerspective,omitempty"`
	Description      *string `json:"description,omitempty"`
	Origin           *string `json:"origin,omitempty"`
}

func NewProjectDirectiveResource() resource.Resource {
	return &resourceProjectDirective{}
}

type resourceProjectDirective struct {
	v2Base
}

func (r *resourceProjectDirective) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_project_directive"
}

func (r *resourceProjectDirective) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "This resource manages an architecture directive (an edit of the dependency graph, such as removing an edge) " +
			"of a project using the SonarCloud Web API v2 (`/project-directives`).",
		Attributes: map[string]schema.Attribute{
			"id":         computedIDAttribute("The UUID of the directive."),
			"project_id": immutableStringAttribute("The ID of the project (the project entity ID, `id` in `GET /projects/projects`)."),
			"type": schema.StringAttribute{
				Description: "The kind of graph edit: `REMOVE_EDGE`, `RENAME_NODE` or `MOVE_NODE`.",
				Required:    true,
				Validators:  []validator.String{allowedOptions("REMOVE_EDGE", "RENAME_NODE", "MOVE_NODE")},
			},
			"ecosystem": schema.StringAttribute{
				Description: "The programming language of the graph.",
				Required:    true,
				Validators:  []validator.String{allowedOptions(architectureEcosystems...)},
			},
			"graph_type": schema.StringAttribute{
				Description: "The type of graph: `file_graph` or `namespace_graph`.",
				Required:    true,
				Validators:  []validator.String{allowedOptions("file_graph", "namespace_graph")},
			},
			"from_node_key": schema.StringAttribute{
				Description: "The key of the dependency source node.",
				Required:    true,
			},
			"to_node_key": schema.StringAttribute{
				Description: "The key of the dependency target node.",
				Required:    true,
			},
			"graph_perspective": schema.StringAttribute{
				Description: "The key of the graph perspective the node keys refer to.",
				Optional:    true,
			},
			"description": schema.StringAttribute{
				Description: "A human-readable description of the directive.",
				Optional:    true,
			},
			"origin": schema.StringAttribute{
				Description: "A provenance tag for the directive.",
				Optional:    true,
			},
		},
	}
}

func (m *ProjectDirective) createBody() v2ProjectDirective {
	return v2ProjectDirective{
		Type:             m.Type.ValueString(),
		Ecosystem:        m.Ecosystem.ValueString(),
		GraphType:        m.GraphType.ValueString(),
		FromNodeKey:      m.FromNodeKey.ValueString(),
		ToNodeKey:        m.ToNodeKey.ValueString(),
		GraphPerspective: strPtr(m.GraphPerspective),
		Description:      strPtr(m.Description),
		Origin:           strPtr(m.Origin),
	}
}

func ptrKeepNull(v *string, prev types.String) types.String {
	if v == nil {
		return keepNullString("", prev)
	}
	return keepNullString(*v, prev)
}

func (m *ProjectDirective) set(v v2ProjectDirective) {
	m.ID = types.StringValue(v.ID)
	m.ProjectID = types.StringValue(v.ProjectID)
	m.Type = types.StringValue(v.Type)
	m.Ecosystem = types.StringValue(v.Ecosystem)
	m.GraphType = types.StringValue(v.GraphType)
	m.FromNodeKey = types.StringValue(v.FromNodeKey)
	m.ToNodeKey = types.StringValue(v.ToNodeKey)
	m.GraphPerspective = ptrKeepNull(v.GraphPerspective, m.GraphPerspective)
	m.Description = ptrKeepNull(v.Description, m.Description)
	m.Origin = ptrKeepNull(v.Origin, m.Origin)
}

func (r *resourceProjectDirective) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	if !checkConfigured(r.p, &resp.Diagnostics) {
		return
	}
	var plan ProjectDirective
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	body := plan.createBody()
	body.ProjectID = plan.ProjectID.ValueString()
	var out v2ProjectDirective
	if err := r.p.v2.do(http.MethodPost, "/project-directives", nil, body, &out); err != nil {
		addV2Error(&resp.Diagnostics, "Could not create the project directive", err)
		return
	}
	plan.set(out)
	resp.Diagnostics.Append(resp.State.Set(ctx, plan)...)
}

func (r *resourceProjectDirective) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state ProjectDirective
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	var out v2ProjectDirective
	err := r.p.v2.do(http.MethodGet, "/project-directives/"+url.PathEscape(state.ID.ValueString()), nil, nil, &out)
	if errors.Is(err, errV2NotFound) {
		resp.State.RemoveResource(ctx)
		return
	}
	if err != nil {
		addV2Error(&resp.Diagnostics, "Could not read the project directive", err)
		return
	}
	state.set(out)
	resp.Diagnostics.Append(resp.State.Set(ctx, state)...)
}

func (r *resourceProjectDirective) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan, state ProjectDirective
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	// Explicit nulls clear optional fields that were removed from the configuration.
	body := map[string]any{
		"type":             plan.Type.ValueString(),
		"ecosystem":        plan.Ecosystem.ValueString(),
		"graphType":        plan.GraphType.ValueString(),
		"fromNodeKey":      plan.FromNodeKey.ValueString(),
		"toNodeKey":        plan.ToNodeKey.ValueString(),
		"graphPerspective": strPtr(plan.GraphPerspective),
		"description":      strPtr(plan.Description),
		"origin":           strPtr(plan.Origin),
	}
	var out v2ProjectDirective
	if err := r.p.v2.mergePatch("/project-directives/"+url.PathEscape(state.ID.ValueString()), body, &out); err != nil {
		addV2Error(&resp.Diagnostics, "Could not update the project directive", err)
		return
	}
	plan.set(out)
	resp.Diagnostics.Append(resp.State.Set(ctx, plan)...)
}

func (r *resourceProjectDirective) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state ProjectDirective
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	v2Delete(ctx, r.p.v2, "/project-directives/"+url.PathEscape(state.ID.ValueString()), resp, "project directive")
}

func (r *resourceProjectDirective) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	resource.ImportStatePassthroughID(ctx, path.Root("id"), req, resp)
}
