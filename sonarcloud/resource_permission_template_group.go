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
	_ resource.Resource                = &resourcePermissionTemplateGroup{}
	_ resource.ResourceWithConfigure   = &resourcePermissionTemplateGroup{}
	_ resource.ResourceWithImportState = &resourcePermissionTemplateGroup{}
)

type PermissionTemplateGroup struct {
	ID         types.String `tfsdk:"id"`
	TemplateID types.String `tfsdk:"template_id"`
	GroupName  types.String `tfsdk:"group_name"`
	Permission types.String `tfsdk:"permission"`
}

func NewPermissionTemplateGroupResource() resource.Resource {
	return &resourcePermissionTemplateGroup{}
}

type resourcePermissionTemplateGroup struct {
	p sonarcloudProvider
}

func (r *resourcePermissionTemplateGroup) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_permission_template_group"
}

func (r *resourcePermissionTemplateGroup) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "This resource grants a permission to a group in a permission template. " +
			"SonarCloud has no API to list the groups of a permission template, so only the existence of the template is checked " +
			"on refresh; a group permission removed outside Terraform is not detected.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Description: "The ID of the resource, in the format `template_id,group_name,permission`.",
				Computed:    true,
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.UseStateForUnknown(),
				},
			},
			"template_id": schema.StringAttribute{
				Description: "The ID of the permission template.",
				Required:    true,
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.RequiresReplace(),
				},
			},
			"group_name": schema.StringAttribute{
				Description: "The name of the group, or `anyone` (case insensitive).",
				Required:    true,
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.RequiresReplace(),
				},
			},
			"permission": schema.StringAttribute{
				Description: "The permission to grant. One of `admin`, `codeviewer`, `issueadmin`, `securityhotspotadmin`, `architectureadmin`, `scan`, `user`.",
				Required:    true,
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.RequiresReplace(),
				},
				Validators: templatePermissionValidators(),
			},
		},
	}
}

func (r *resourcePermissionTemplateGroup) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	if p := providerFromData(req.ProviderData, &resp.Diagnostics); p != nil {
		r.p = *p
	}
}

func (r *resourcePermissionTemplateGroup) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	if !checkConfigured(r.p, &resp.Diagnostics) {
		return
	}

	var plan PermissionTemplateGroup
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}

	err := r.p.client.Permissions.AddGroupToTemplate(permissions.AddGroupToTemplateRequest{
		GroupName:    plan.GroupName.ValueString(),
		Organization: r.p.organization,
		Permission:   plan.Permission.ValueString(),
		TemplateId:   plan.TemplateID.ValueString(),
	})
	if err != nil {
		resp.Diagnostics.AddError(
			"Could not add the group to the permission template",
			fmt.Sprintf("The AddGroupToTemplate request returned an error: %+v", err),
		)
		return
	}

	plan.ID = types.StringValue(joinID(plan.TemplateID.ValueString(), plan.GroupName.ValueString(), plan.Permission.ValueString()))
	resp.Diagnostics.Append(resp.State.Set(ctx, plan)...)
}

// Read only checks that the template still exists because SonarCloud has no API to list the groups of a template.
func (r *resourcePermissionTemplateGroup) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state PermissionTemplateGroup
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

	if findPermissionTemplateIndex(res, state.TemplateID.ValueString()) < 0 {
		resp.State.RemoveResource(ctx)
		return
	}

	resp.Diagnostics.Append(resp.State.Set(ctx, state)...)
}

// Update is never called because all attributes require replacement.
func (r *resourcePermissionTemplateGroup) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan PermissionTemplateGroup
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, plan)...)
}

func (r *resourcePermissionTemplateGroup) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state PermissionTemplateGroup
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	err := r.p.client.Permissions.RemoveGroupFromTemplate(permissions.RemoveGroupFromTemplateRequest{
		GroupName:    state.GroupName.ValueString(),
		Organization: r.p.organization,
		Permission:   state.Permission.ValueString(),
		TemplateId:   state.TemplateID.ValueString(),
	})
	if err != nil && !isAPINotFound(err) {
		resp.Diagnostics.AddError(
			"Could not remove the group from the permission template",
			fmt.Sprintf("The RemoveGroupFromTemplate request returned an error: %+v", err),
		)
		return
	}

	resp.State.RemoveResource(ctx)
}

func (r *resourcePermissionTemplateGroup) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	parts, err := splitID(req.ID, 3, "template_id,group_name,permission")
	if err != nil {
		resp.Diagnostics.AddError("Invalid import ID", err.Error())
		return
	}
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), req.ID)...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("template_id"), parts[0])...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("group_name"), parts[1])...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("permission"), parts[2])...)
}
