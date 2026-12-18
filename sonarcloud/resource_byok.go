package sonarcloud

import (
	"context"
	"errors"
	"net/http"
	"net/url"

	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/boolplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

var (
	_ resource.Resource                = &resourceByokPolicyConfiguration{}
	_ resource.ResourceWithConfigure   = &resourceByokPolicyConfiguration{}
	_ resource.ResourceWithImportState = &resourceByokPolicyConfiguration{}
)

type v2ByokPolicyConfiguration struct {
	ID                  string `json:"id,omitempty"`
	EnterpriseID        string `json:"enterpriseId,omitempty"`
	OrganizationID      string `json:"organizationId,omitempty"`
	MasterKeyReference  string `json:"masterKeyReference"`
	AllowOrgKeyOverride *bool  `json:"allowOrgKeyOverride,omitempty"`
	Status              string `json:"status,omitempty"`
}

// byokScope describes the differences between the enterprise and the organization policy configuration endpoints.
type byokScope struct {
	typeSuffix string
	apiPath    string
	ownerAttr  string
	ownerParam string
	enterprise bool
}

var (
	byokEnterpriseScope = byokScope{
		typeSuffix: "_byok_policy_configuration",
		apiPath:    "/byok/policy-configurations",
		ownerAttr:  "enterprise_id",
		ownerParam: "enterpriseId",
		enterprise: true,
	}
	byokOrganizationScope = byokScope{
		typeSuffix: "_byok_organization_policy_configuration",
		apiPath:    "/byok/organization-policy-configurations",
		ownerAttr:  "organization_id",
		ownerParam: "organizationId",
	}
)

func NewByokPolicyConfigurationResource() resource.Resource {
	return &resourceByokPolicyConfiguration{scope: byokEnterpriseScope}
}

func NewByokOrganizationPolicyConfigurationResource() resource.Resource {
	return &resourceByokPolicyConfiguration{scope: byokOrganizationScope}
}

type resourceByokPolicyConfiguration struct {
	v2Base
	scope byokScope
}

func (r *resourceByokPolicyConfiguration) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + r.scope.typeSuffix
}

func (r *resourceByokPolicyConfiguration) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	attrs := map[string]schema.Attribute{
		"id": computedIDAttribute("The UUID of the policy configuration."),
		"master_key_reference": schema.StringAttribute{
			Description: "The reference to the customer-managed master encryption key, for example an AWS KMS key ARN. " +
				"Changing it rotates the master key.",
			Required: true,
		},
		"status": schema.StringAttribute{
			Description: "The status of the policy configuration, for example `READY` or `ROTATION_IN_PROGRESS`.",
			Computed:    true,
		},
	}
	note := " The API cannot delete a policy configuration, so destroying the resource only removes it from the Terraform state. " +
		"Key rotation, project encryption and enabling organization key overrides are actions rather than state and are not managed."
	var description string
	if r.scope.enterprise {
		attrs["enterprise_id"] = enterpriseIDAttribute()
		attrs["allow_org_key_override"] = schema.BoolAttribute{
			Description: "Whether organization admins may configure their own key instead of inheriting the enterprise key. " +
				"Irreversible once set to `true`. Can only be set when the configuration is created.",
			Optional:      true,
			Computed:      true,
			PlanModifiers: []planmodifier.Bool{boolplanmodifier.UseStateForUnknown(), boolplanmodifier.RequiresReplace()},
		}
		description = "This resource manages the bring-your-own-key (BYOK) encryption policy configuration of an enterprise " +
			"using the SonarCloud Web API v2 (`/byok/policy-configurations`)." + note
	} else {
		attrs["organization_id"] = computedIDAttribute("The UUID of the organization.")
		description = "This resource manages the bring-your-own-key (BYOK) encryption policy configuration of the provider's organization, " +
			"when the enterprise allows organization key overrides, using the SonarCloud Web API v2 (`/byok/organization-policy-configurations`)." + note
	}
	resp.Schema = schema.Schema{Description: description, Attributes: attrs}
}

// owner returns the enterprise or organization UUID the configuration belongs to.
func (r *resourceByokPolicyConfiguration) owner(ctx context.Context, plan tfsdk.Plan, diags *diag.Diagnostics) (string, bool) {
	if !r.scope.enterprise {
		return resolveOrganizationUUID(r.p.v2, diags)
	}
	var v types.String
	diags.Append(plan.GetAttribute(ctx, path.Root("enterprise_id"), &v)...)
	if diags.HasError() {
		return "", false
	}
	return resolveEnterpriseID(r.p.v2, v, diags)
}

func (r *resourceByokPolicyConfiguration) setState(ctx context.Context, state *tfsdk.State, ownerID string, v v2ByokPolicyConfiguration, diags *diag.Diagnostics) {
	diags.Append(state.SetAttribute(ctx, path.Root("id"), v.ID)...)
	diags.Append(state.SetAttribute(ctx, path.Root(r.scope.ownerAttr), ownerID)...)
	diags.Append(state.SetAttribute(ctx, path.Root("master_key_reference"), v.MasterKeyReference)...)
	diags.Append(state.SetAttribute(ctx, path.Root("status"), v.Status)...)
	if r.scope.enterprise {
		diags.Append(state.SetAttribute(ctx, path.Root("allow_org_key_override"), v.AllowOrgKeyOverride != nil && *v.AllowOrgKeyOverride)...)
	}
}

func (r *resourceByokPolicyConfiguration) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	if !checkConfigured(r.p, &resp.Diagnostics) {
		return
	}
	ownerID, ok := r.owner(ctx, req.Plan, &resp.Diagnostics)
	if !ok {
		return
	}
	var key types.String
	resp.Diagnostics.Append(req.Plan.GetAttribute(ctx, path.Root("master_key_reference"), &key)...)
	body := v2ByokPolicyConfiguration{MasterKeyReference: key.ValueString()}
	if r.scope.enterprise {
		var override types.Bool
		resp.Diagnostics.Append(req.Plan.GetAttribute(ctx, path.Root("allow_org_key_override"), &override)...)
		body.EnterpriseID = ownerID
		body.AllowOrgKeyOverride = boolPtr(override)
	} else {
		body.OrganizationID = ownerID
	}
	if resp.Diagnostics.HasError() {
		return
	}

	var out v2ByokPolicyConfiguration
	if err := r.p.v2.do(http.MethodPost, r.scope.apiPath, nil, body, &out); err != nil {
		addV2Error(&resp.Diagnostics, "Could not create the BYOK policy configuration", err)
		return
	}
	r.setState(ctx, &resp.State, ownerID, out, &resp.Diagnostics)
}

func (r *resourceByokPolicyConfiguration) find(ownerID, id string) (*v2ByokPolicyConfiguration, error) {
	items, err := v2ListAll[v2ByokPolicyConfiguration](r.p.v2, r.scope.apiPath, url.Values{r.scope.ownerParam: {ownerID}}, "policyConfigurations")
	if err != nil {
		return nil, err
	}
	for i := range items {
		if id == "" || items[i].ID == id {
			return &items[i], nil
		}
	}
	return nil, errV2NotFound
}

func (r *resourceByokPolicyConfiguration) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var id, ownerID types.String
	resp.Diagnostics.Append(req.State.GetAttribute(ctx, path.Root("id"), &id)...)
	resp.Diagnostics.Append(req.State.GetAttribute(ctx, path.Root(r.scope.ownerAttr), &ownerID)...)
	if resp.Diagnostics.HasError() {
		return
	}
	owner := ownerID.ValueString()
	if owner == "" {
		if r.scope.enterprise {
			resp.Diagnostics.AddError("Missing enterprise_id", "The enterprise_id of the BYOK policy configuration is not known.")
			return
		}
		var ok bool
		if owner, ok = resolveOrganizationUUID(r.p.v2, &resp.Diagnostics); !ok {
			return
		}
	}
	out, err := r.find(owner, id.ValueString())
	if errors.Is(err, errV2NotFound) {
		resp.State.RemoveResource(ctx)
		return
	}
	if err != nil {
		addV2Error(&resp.Diagnostics, "Could not read the BYOK policy configuration", err)
		return
	}
	r.setState(ctx, &resp.State, owner, *out, &resp.Diagnostics)
}

func (r *resourceByokPolicyConfiguration) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var id, ownerID, key types.String
	resp.Diagnostics.Append(req.State.GetAttribute(ctx, path.Root("id"), &id)...)
	resp.Diagnostics.Append(req.State.GetAttribute(ctx, path.Root(r.scope.ownerAttr), &ownerID)...)
	resp.Diagnostics.Append(req.Plan.GetAttribute(ctx, path.Root("master_key_reference"), &key)...)
	if resp.Diagnostics.HasError() {
		return
	}
	body := v2ByokPolicyConfiguration{MasterKeyReference: key.ValueString()}
	var out v2ByokPolicyConfiguration
	if err := r.p.v2.do(http.MethodPatch, r.scope.apiPath+"/"+url.PathEscape(id.ValueString()), nil, body, &out); err != nil {
		addV2Error(&resp.Diagnostics, "Could not update the BYOK policy configuration", err)
		return
	}
	r.setState(ctx, &resp.State, ownerID.ValueString(), out, &resp.Diagnostics)
}

func (r *resourceByokPolicyConfiguration) Delete(ctx context.Context, _ resource.DeleteRequest, resp *resource.DeleteResponse) {
	resp.Diagnostics.AddWarning("BYOK policy configuration not deleted",
		"The SonarCloud API cannot delete a BYOK policy configuration. It was only removed from the Terraform state.")
	resp.State.RemoveResource(ctx)
}

func (r *resourceByokPolicyConfiguration) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	if r.scope.enterprise {
		importParts(ctx, req, resp, "<id>,<enterprise_id>", "id", "enterprise_id")
		return
	}
	resource.ImportStatePassthroughID(ctx, path.Root("id"), req, resp)
}
