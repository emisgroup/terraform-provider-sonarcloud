package sonarcloud

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/emisgroup/go-sonarcloud/sonarcloud"
	"github.com/emisgroup/go-sonarcloud/sonarcloud/settings"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

var (
	_ resource.Resource                   = &resourceSetting{}
	_ resource.ResourceWithConfigure      = &resourceSetting{}
	_ resource.ResourceWithImportState    = &resourceSetting{}
	_ resource.ResourceWithValidateConfig = &resourceSetting{}
)

type Setting struct {
	ID        types.String `tfsdk:"id"`
	Key       types.String `tfsdk:"key"`
	Component types.String `tfsdk:"component"`
	Value     types.String `tfsdk:"value"`
	Values    types.List   `tfsdk:"values"`
}

func NewSettingResource() resource.Resource {
	return &resourceSetting{}
}

type resourceSetting struct {
	p sonarcloudProvider
}

func (r *resourceSetting) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_setting"
}

func (r *resourceSetting) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "This resource manages a SonarCloud setting for a project, or for the organization when `component` is not set. " +
			"Setting organization-level settings through the API requires the Enterprise plan. " +
			"Exactly one of `value` or `values` must be set. Settings with field values (property sets) are not supported. " +
			"Destroying the resource resets the setting to its inherited or default value.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Description: "The ID of the setting: `key` for organization-level settings, or `component,key` for project-level settings.",
				Computed:    true,
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.UseStateForUnknown(),
				},
			},
			"key": schema.StringAttribute{
				Description: "The key of the setting, e.g. `sonar.exclusions`.",
				Required:    true,
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.RequiresReplace(),
				},
			},
			"component": schema.StringAttribute{
				Description: "The key of the project the setting applies to. When not set, the setting applies to the organization " +
					"(requires the Enterprise plan).",
				Optional: true,
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.RequiresReplace(),
				},
			},
			"value": schema.StringAttribute{
				Description: "The value of a single-value setting. Conflicts with `values`.",
				Optional:    true,
			},
			"values": schema.ListAttribute{
				Description: "The values of a multi-value setting. Conflicts with `value`.",
				Optional:    true,
				ElementType: types.StringType,
			},
		},
	}
}

func (r *resourceSetting) ValidateConfig(ctx context.Context, req resource.ValidateConfigRequest, resp *resource.ValidateConfigResponse) {
	var config Setting
	resp.Diagnostics.Append(req.Config.Get(ctx, &config)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if config.Value.IsUnknown() || config.Values.IsUnknown() {
		return
	}
	if config.Value.IsNull() == config.Values.IsNull() {
		resp.Diagnostics.AddAttributeError(
			path.Root("value"),
			"Invalid attribute combination",
			"Exactly one of `value` or `values` must be set.",
		)
	}
}

func (r *resourceSetting) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	if p := providerFromData(req.ProviderData, &resp.Diagnostics); p != nil {
		r.p = *p
	}
}

func settingID(component, key string) string {
	if component == "" {
		return key
	}
	return joinID(component, key)
}

func (r *resourceSetting) set(ctx context.Context, plan Setting) error {
	request := settings.SetRequest{
		Key:       plan.Key.ValueString(),
		Component: plan.Component.ValueString(),
		Value:     plan.Value.ValueString(),
	}
	if plan.Component.IsNull() {
		request.Organization = r.p.organization
	}
	if !plan.Values.IsNull() {
		var values []string
		if diags := plan.Values.ElementsAs(ctx, &values, false); diags.HasError() {
			return fmt.Errorf("could not read values: %v", diags)
		}
		request.Values = values
	}
	return r.p.client.Settings.Set(request)
}

// values calls settings/values directly because the client always adds the organization to GET requests,
// and the API does not accept both a component and an organization.
func (r *resourceSetting) values(key, component string) (*settings.ValuesResponse, error) {
	params := []string{"keys", key}
	if component != "" {
		params = append(params, "component", component)
	}

	req, err := r.p.client.GetRequest(sonarcloud.API+"/settings/values", params...)
	if err != nil {
		return nil, fmt.Errorf("could not create request: %+v", err)
	}
	if component != "" {
		q := req.URL.Query()
		q.Del("organization")
		req.URL.RawQuery = q.Encode()
	}

	res, err := r.p.client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("error trying to execute request: %+v", err)
	}
	defer res.Body.Close()

	if res.StatusCode >= 300 {
		errorResponse, err := sonarcloud.ErrorResponseFrom(res)
		if err != nil {
			return nil, fmt.Errorf("received non 2xx status code (%d), but could not decode error response: %+v", res.StatusCode, err)
		}
		return nil, errorResponse
	}

	response := &settings.ValuesResponse{}
	if err := json.NewDecoder(res.Body).Decode(response); err != nil {
		return nil, fmt.Errorf("could not decode response: %+v", err)
	}
	return response, nil
}

func (r *resourceSetting) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	if !checkConfigured(r.p, &resp.Diagnostics) {
		return
	}

	var plan Setting
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}

	if err := r.set(ctx, plan); err != nil {
		resp.Diagnostics.AddError(
			"Could not set the setting",
			fmt.Sprintf("The Set request returned an error: %+v", err),
		)
		return
	}

	plan.ID = types.StringValue(settingID(plan.Component.ValueString(), plan.Key.ValueString()))
	resp.Diagnostics.Append(resp.State.Set(ctx, plan)...)
}

func (r *resourceSetting) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state Setting
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	res, err := r.values(state.Key.ValueString(), state.Component.ValueString())
	if err != nil {
		if isAPINotFound(err) {
			resp.State.RemoveResource(ctx)
			return
		}
		resp.Diagnostics.AddError(
			"Could not read the setting",
			fmt.Sprintf("The Values request returned an error: %+v", err),
		)
		return
	}

	found := false
	for _, s := range res.Settings {
		if s.Key != state.Key.ValueString() || s.Inherited {
			continue
		}
		found = true

		useValues := !state.Values.IsNull() || (state.Value.IsNull() && len(s.Values) > 0)
		if useValues {
			values := s.Values
			if values == nil {
				values = []string{}
			}
			list, diags := types.ListValueFrom(ctx, types.StringType, values)
			resp.Diagnostics.Append(diags...)
			state.Values = list
			state.Value = types.StringNull()
		} else {
			state.Value = types.StringValue(s.Value)
			state.Values = types.ListNull(types.StringType)
		}
		break
	}
	if !found {
		resp.State.RemoveResource(ctx)
		return
	}

	resp.Diagnostics.Append(resp.State.Set(ctx, state)...)
}

func (r *resourceSetting) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan, state Setting
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	if err := r.set(ctx, plan); err != nil {
		resp.Diagnostics.AddError(
			"Could not set the setting",
			fmt.Sprintf("The Set request returned an error: %+v", err),
		)
		return
	}

	plan.ID = state.ID
	resp.Diagnostics.Append(resp.State.Set(ctx, plan)...)
}

func (r *resourceSetting) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state Setting
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	request := settings.ResetRequest{
		Keys:      state.Key.ValueString(),
		Component: state.Component.ValueString(),
	}
	if state.Component.IsNull() {
		request.Organization = r.p.organization
	}
	if err := r.p.client.Settings.Reset(request); err != nil && !isAPINotFound(err) {
		resp.Diagnostics.AddError(
			"Could not reset the setting",
			fmt.Sprintf("The Reset request returned an error: %+v", err),
		)
		return
	}

	resp.State.RemoveResource(ctx)
}

func (r *resourceSetting) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	key := req.ID
	if strings.Contains(req.ID, ",") {
		parts, err := splitID(req.ID, 2, "component,key")
		if err != nil {
			resp.Diagnostics.AddError("Invalid import ID", err.Error())
			return
		}
		resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("component"), parts[0])...)
		key = parts[1]
	}
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), req.ID)...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("key"), key)...)
}
