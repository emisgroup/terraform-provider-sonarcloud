package sonarcloud

import (
	"context"
	"errors"
	"fmt"
	"net/http"

	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

// addV2Error reports a failed v2 API request.
func addV2Error(diags *diag.Diagnostics, summary string, err error) {
	diags.AddError(summary, fmt.Sprintf("The request returned an error: %+v", err))
}

// v2Delete sends a DELETE request, tolerating 404, and removes the resource from state on success.
func v2Delete(ctx context.Context, c *v2Client, apiPath string, resp *resource.DeleteResponse, what string) {
	if err := c.do(http.MethodDelete, apiPath, nil, nil, nil); err != nil && !errors.Is(err, errV2NotFound) {
		addV2Error(&resp.Diagnostics, "Could not delete the "+what, err)
		return
	}
	resp.State.RemoveResource(ctx)
}

// notUpdatable is used by resources whose attributes all require replacement.
func notUpdatable(resp *resource.UpdateResponse, typeName string) {
	resp.Diagnostics.AddError("Update not supported", "All attributes of "+typeName+" require replacement.")
}

// importParts splits a composite import ID and sets each part on the matching attribute.
func importParts(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse, format string, attrs ...string) {
	parts, err := splitID(req.ID, len(attrs), format)
	if err != nil {
		resp.Diagnostics.AddError("Invalid import ID", err.Error())
		return
	}
	for i, a := range attrs {
		resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root(a), parts[i])...)
	}
}

// keepNullString keeps an attribute null when the API returns an empty value and the attribute was not set.
func keepNullString(v string, prev types.String) types.String {
	if v == "" && (prev.IsNull() || prev.IsUnknown()) {
		return types.StringNull()
	}
	return types.StringValue(v)
}

// keepNullSet keeps a set attribute null when the API returns no items and the attribute was not set.
func keepNullSet(items []string, prev types.Set) types.Set {
	if len(items) == 0 && (prev.IsNull() || prev.IsUnknown()) {
		return types.SetNull(types.StringType)
	}
	return stringSet(items)
}

// stringSet converts a slice to a set of strings.
func stringSet(items []string) types.Set {
	values := make([]types.String, 0, len(items))
	for _, i := range items {
		values = append(values, types.StringValue(i))
	}
	s, _ := types.SetValueFrom(context.Background(), types.StringType, values)
	return s
}

// setStrings converts a set of strings to a slice, which is empty (not nil) for null or unknown sets.
func setStrings(ctx context.Context, s types.Set, diags *diag.Diagnostics) []string {
	out := []string{}
	if s.IsNull() || s.IsUnknown() {
		return out
	}
	diags.Append(s.ElementsAs(ctx, &out, false)...)
	return out
}

// strPtr returns nil for null or unknown values.
func strPtr(v types.String) *string {
	if v.IsNull() || v.IsUnknown() {
		return nil
	}
	s := v.ValueString()
	return &s
}

// boolPtr returns nil for null or unknown values.
func boolPtr(v types.Bool) *bool {
	if v.IsNull() || v.IsUnknown() {
		return nil
	}
	b := v.ValueBool()
	return &b
}

// computedIDAttribute is the schema of a computed ID that never changes once created.
func computedIDAttribute(description string) schema.StringAttribute {
	return schema.StringAttribute{
		Description:   description,
		Computed:      true,
		PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
	}
}

// immutableStringAttribute is the schema of a required attribute that forces replacement when changed.
func immutableStringAttribute(description string) schema.StringAttribute {
	return schema.StringAttribute{
		Description:   description,
		Required:      true,
		PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()},
	}
}

// enterpriseIDAttribute is the schema of the enterprise_id attribute, which defaults to the enterprise of the provider's organization.
func enterpriseIDAttribute() schema.StringAttribute {
	return schema.StringAttribute{
		Description: "The UUID of the enterprise. Defaults to the enterprise the provider's organization belongs to.",
		Optional:    true,
		Computed:    true,
		PlanModifiers: []planmodifier.String{
			stringplanmodifier.UseStateForUnknown(),
			stringplanmodifier.RequiresReplace(),
		},
	}
}

// resolveEnterpriseID returns the configured enterprise ID or looks up the enterprise of the provider's organization.
func resolveEnterpriseID(c *v2Client, v types.String, diags *diag.Diagnostics) (string, bool) {
	if s := v.ValueString(); !v.IsNull() && !v.IsUnknown() && s != "" {
		return s, true
	}
	id, err := c.EnterpriseID()
	if err != nil {
		diags.AddError("Could not resolve enterprise", err.Error())
		return "", false
	}
	return id, true
}

// resolveOrganizationUUID returns the UUID of the provider's organization.
func resolveOrganizationUUID(c *v2Client, diags *diag.Diagnostics) (string, bool) {
	id, err := c.OrganizationUUID()
	if err != nil {
		diags.AddError("Could not resolve organization", err.Error())
		return "", false
	}
	return id, true
}

// v2Base implements Configure for resources backed by the v2 API.
type v2Base struct {
	p sonarcloudProvider
}

func (b *v2Base) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	if p := providerFromData(req.ProviderData, &resp.Diagnostics); p != nil {
		b.p = *p
	}
}
