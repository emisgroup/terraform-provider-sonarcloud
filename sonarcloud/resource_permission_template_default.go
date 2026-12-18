package sonarcloud

import (
	"context"
	"fmt"

	"github.com/emisgroup/go-sonarcloud/sonarcloud/permissions"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

var (
	_ resource.Resource                = &resourcePermissionTemplateDefault{}
	_ resource.ResourceWithConfigure   = &resourcePermissionTemplateDefault{}
	_ resource.ResourceWithImportState = &resourcePermissionTemplateDefault{}
)

const defaultTemplateQualifier = "TRK"

type PermissionTemplateDefault struct {
	ID         types.String `tfsdk:"id"`
	TemplateID types.String `tfsdk:"template_id"`
}

func NewPermissionTemplateDefaultResource() resource.Resource {
	return &resourcePermissionTemplateDefault{}
}

type resourcePermissionTemplateDefault struct {
	p sonarcloudProvider
}

func (r *resourcePermissionTemplateDefault) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_permission_template_default"
}

func (r *resourcePermissionTemplateDefault) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "This resource sets the default permission template for projects in the organization. " +
			"Only one instance of this resource should exist per organization. " +
			"SonarCloud has no API to unset the default template, so destroying the resource only removes it from the Terraform state " +
			"and leaves the current default template in place.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Description: "The key of the organization.",
				Computed:    true,
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.UseStateForUnknown(),
				},
			},
			"template_id": schema.StringAttribute{
				Description: "The ID of the permission template to use as the default for projects.",
				Required:    true,
			},
		},
	}
}

func (r *resourcePermissionTemplateDefault) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	if p := providerFromData(req.ProviderData, &resp.Diagnostics); p != nil {
		r.p = *p
	}
}

func (r *resourcePermissionTemplateDefault) setDefault(templateID string) error {
	return r.p.client.Permissions.SetDefaultTemplate(permissions.SetDefaultTemplateRequest{
		TemplateId:   templateID,
		Organization: r.p.organization,
		Qualifier:    defaultTemplateQualifier,
	})
}

func (r *resourcePermissionTemplateDefault) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	if !checkConfigured(r.p, &resp.Diagnostics) {
		return
	}

	var plan PermissionTemplateDefault
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}

	if err := r.setDefault(plan.TemplateID.ValueString()); err != nil {
		resp.Diagnostics.AddError(
			"Could not set the default permission template",
			fmt.Sprintf("The SetDefaultTemplate request returned an error: %+v", err),
		)
		return
	}

	plan.ID = types.StringValue(r.p.organization)
	resp.Diagnostics.Append(resp.State.Set(ctx, plan)...)
}

func (r *resourcePermissionTemplateDefault) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state PermissionTemplateDefault
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	res, err := searchPermissionTemplates(r.p)
	if err != nil {
		resp.Diagnostics.AddError(
			"Could not read the permission templates",
			fmt.Sprintf("The SearchTemplates request returned an error: %+v", err),
		)
		return
	}

	found := false
	for _, d := range res.DefaultTemplates {
		if d.Qualifier == defaultTemplateQualifier {
			state.TemplateID = types.StringValue(d.TemplateId)
			found = true
			break
		}
	}
	if !found {
		resp.State.RemoveResource(ctx)
		return
	}

	resp.Diagnostics.Append(resp.State.Set(ctx, state)...)
}

func (r *resourcePermissionTemplateDefault) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan, state PermissionTemplateDefault
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	if err := r.setDefault(plan.TemplateID.ValueString()); err != nil {
		resp.Diagnostics.AddError(
			"Could not set the default permission template",
			fmt.Sprintf("The SetDefaultTemplate request returned an error: %+v", err),
		)
		return
	}

	plan.ID = state.ID
	resp.Diagnostics.Append(resp.State.Set(ctx, plan)...)
}

// Delete only removes the resource from state because SonarCloud has no API to unset the default template.
func (r *resourcePermissionTemplateDefault) Delete(ctx context.Context, _ resource.DeleteRequest, resp *resource.DeleteResponse) {
	resp.State.RemoveResource(ctx)
}

func (r *resourcePermissionTemplateDefault) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	resource.ImportStatePassthroughID(ctx, path.Root("id"), req, resp)
}
