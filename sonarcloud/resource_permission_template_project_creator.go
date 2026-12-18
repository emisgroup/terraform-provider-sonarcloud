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
	_ resource.Resource                = &resourcePermissionTemplateProjectCreator{}
	_ resource.ResourceWithConfigure   = &resourcePermissionTemplateProjectCreator{}
	_ resource.ResourceWithImportState = &resourcePermissionTemplateProjectCreator{}
)

type PermissionTemplateProjectCreator struct {
	ID         types.String `tfsdk:"id"`
	TemplateID types.String `tfsdk:"template_id"`
	Permission types.String `tfsdk:"permission"`
}

func NewPermissionTemplateProjectCreatorResource() resource.Resource {
	return &resourcePermissionTemplateProjectCreator{}
}

type resourcePermissionTemplateProjectCreator struct {
	p sonarcloudProvider
}

func (r *resourcePermissionTemplateProjectCreator) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_permission_template_project_creator"
}

func (r *resourcePermissionTemplateProjectCreator) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "This resource grants a permission to the project creator in a permission template. " +
			"The user who creates a project matching the template is granted the permission on that project.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Description: "The ID of the resource, in the format `template_id,permission`.",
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

func (r *resourcePermissionTemplateProjectCreator) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	if p := providerFromData(req.ProviderData, &resp.Diagnostics); p != nil {
		r.p = *p
	}
}

func (r *resourcePermissionTemplateProjectCreator) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	if !checkConfigured(r.p, &resp.Diagnostics) {
		return
	}

	var plan PermissionTemplateProjectCreator
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}

	err := r.p.client.Permissions.AddProjectCreatorToTemplate(permissions.AddProjectCreatorToTemplateRequest{
		Organization: r.p.organization,
		Permission:   plan.Permission.ValueString(),
		TemplateId:   plan.TemplateID.ValueString(),
	})
	if err != nil {
		resp.Diagnostics.AddError(
			"Could not add the project creator to the permission template",
			fmt.Sprintf("The AddProjectCreatorToTemplate request returned an error: %+v", err),
		)
		return
	}

	plan.ID = types.StringValue(joinID(plan.TemplateID.ValueString(), plan.Permission.ValueString()))
	resp.Diagnostics.Append(resp.State.Set(ctx, plan)...)
}

func (r *resourcePermissionTemplateProjectCreator) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state PermissionTemplateProjectCreator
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

	i := findPermissionTemplateIndex(res, state.TemplateID.ValueString())
	if i < 0 {
		resp.State.RemoveResource(ctx)
		return
	}

	granted := false
	for _, perm := range res.PermissionTemplates[i].Permissions {
		if perm.Key == state.Permission.ValueString() {
			granted = perm.WithProjectCreator
			break
		}
	}
	if !granted {
		resp.State.RemoveResource(ctx)
		return
	}

	resp.Diagnostics.Append(resp.State.Set(ctx, state)...)
}

// Update is never called because all attributes require replacement.
func (r *resourcePermissionTemplateProjectCreator) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan PermissionTemplateProjectCreator
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, plan)...)
}

func (r *resourcePermissionTemplateProjectCreator) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state PermissionTemplateProjectCreator
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	err := r.p.client.Permissions.RemoveProjectCreatorFromTemplate(permissions.RemoveProjectCreatorFromTemplateRequest{
		Organization: r.p.organization,
		Permission:   state.Permission.ValueString(),
		TemplateId:   state.TemplateID.ValueString(),
	})
	if err != nil && !isAPINotFound(err) {
		resp.Diagnostics.AddError(
			"Could not remove the project creator from the permission template",
			fmt.Sprintf("The RemoveProjectCreatorFromTemplate request returned an error: %+v", err),
		)
		return
	}

	resp.State.RemoveResource(ctx)
}

func (r *resourcePermissionTemplateProjectCreator) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	parts, err := splitID(req.ID, 2, "template_id,permission")
	if err != nil {
		resp.Diagnostics.AddError("Invalid import ID", err.Error())
		return
	}
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), req.ID)...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("template_id"), parts[0])...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("permission"), parts[1])...)
}
