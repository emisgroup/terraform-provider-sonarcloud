package sonarcloud

import (
	"context"
	"fmt"

	"github.com/emisgroup/go-sonarcloud/sonarcloud"
	"github.com/emisgroup/go-sonarcloud/sonarcloud/permissions"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

var (
	_ resource.Resource                = &resourcePermissionTemplate{}
	_ resource.ResourceWithConfigure   = &resourcePermissionTemplate{}
	_ resource.ResourceWithImportState = &resourcePermissionTemplate{}
)

// templatePermissionValues are the project permissions that can be granted through a permission template.
var templatePermissionValues = []string{
	"admin", "codeviewer", "issueadmin", "securityhotspotadmin", "architectureadmin", "scan", "user",
}

type PermissionTemplate struct {
	ID                types.String `tfsdk:"id"`
	Name              types.String `tfsdk:"name"`
	Description       types.String `tfsdk:"description"`
	ProjectKeyPattern types.String `tfsdk:"project_key_pattern"`
}

// updateTemplateForm is used instead of permissions.UpdateTemplateRequest so empty values are sent, allowing them to be cleared.
type updateTemplateForm struct {
	Id                string `form:"id"`
	Name              string `form:"name"`
	Description       string `form:"description"`
	ProjectKeyPattern string `form:"projectKeyPattern"`
}

func NewPermissionTemplateResource() resource.Resource {
	return &resourcePermissionTemplate{}
}

type resourcePermissionTemplate struct {
	p sonarcloudProvider
}

func (r *resourcePermissionTemplate) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_permission_template"
}

func (r *resourcePermissionTemplate) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "This resource manages a permission template in the organization. " +
			"Permission templates define the permissions granted to new projects whose key matches the template's project key pattern.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Description: "The ID of the permission template.",
				Computed:    true,
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.UseStateForUnknown(),
				},
			},
			"name": schema.StringAttribute{
				Description: "The name of the permission template.",
				Required:    true,
			},
			"description": schema.StringAttribute{
				Description: "The description of the permission template.",
				Optional:    true,
			},
			"project_key_pattern": schema.StringAttribute{
				Description: "A Java regular expression. New projects whose key matches the pattern get the permissions of this template applied.",
				Optional:    true,
			},
		},
	}
}

func (r *resourcePermissionTemplate) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	if p := providerFromData(req.ProviderData, &resp.Diagnostics); p != nil {
		r.p = *p
	}
}

func (r *resourcePermissionTemplate) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	if !checkConfigured(r.p, &resp.Diagnostics) {
		return
	}

	var plan PermissionTemplate
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}

	res, err := r.p.client.Permissions.CreateTemplate(permissions.CreateTemplateRequest{
		Name:              plan.Name.ValueString(),
		Description:       plan.Description.ValueString(),
		ProjectKeyPattern: plan.ProjectKeyPattern.ValueString(),
		Organization:      r.p.organization,
	})
	if err != nil {
		resp.Diagnostics.AddError(
			"Could not create the permission template",
			fmt.Sprintf("The CreateTemplate request returned an error: %+v", err),
		)
		return
	}

	plan.ID = types.StringValue(res.PermissionTemplate.Id)
	resp.Diagnostics.Append(resp.State.Set(ctx, plan)...)
}

func (r *resourcePermissionTemplate) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state PermissionTemplate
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

	i := findPermissionTemplateIndex(res, state.ID.ValueString())
	if i < 0 {
		resp.State.RemoveResource(ctx)
		return
	}
	t := res.PermissionTemplates[i]

	state.Name = types.StringValue(t.Name)
	state.Description = stringOrNull(t.Description)
	state.ProjectKeyPattern = stringOrNull(t.ProjectKeyPattern)
	resp.Diagnostics.Append(resp.State.Set(ctx, state)...)
}

func (r *resourcePermissionTemplate) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan, state PermissionTemplate
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	err := sonarcloud.Post(r.p.client, "/permissions/update_template", updateTemplateForm{
		Id:                state.ID.ValueString(),
		Name:              plan.Name.ValueString(),
		Description:       plan.Description.ValueString(),
		ProjectKeyPattern: plan.ProjectKeyPattern.ValueString(),
	})
	if err != nil {
		resp.Diagnostics.AddError(
			"Could not update the permission template",
			fmt.Sprintf("The UpdateTemplate request returned an error: %+v", err),
		)
		return
	}

	plan.ID = state.ID
	resp.Diagnostics.Append(resp.State.Set(ctx, plan)...)
}

func (r *resourcePermissionTemplate) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state PermissionTemplate
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	err := r.p.client.Permissions.DeleteTemplate(permissions.DeleteTemplateRequest{
		TemplateId:   state.ID.ValueString(),
		Organization: r.p.organization,
	})
	if err != nil && !isAPINotFound(err) {
		resp.Diagnostics.AddError(
			"Could not delete the permission template",
			fmt.Sprintf("The DeleteTemplate request returned an error: %+v", err),
		)
		return
	}

	resp.State.RemoveResource(ctx)
}

func (r *resourcePermissionTemplate) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	resource.ImportStatePassthroughID(ctx, path.Root("id"), req, resp)
}

// searchPermissionTemplates lists all permission templates of the organization. The client adds the organization to GET requests.
func searchPermissionTemplates(p sonarcloudProvider) (*permissions.SearchTemplatesResponse, error) {
	return p.client.Permissions.SearchTemplates(permissions.SearchTemplatesRequest{})
}

// findPermissionTemplateIndex returns the index of the template with the given ID, or -1 when it does not exist.
func findPermissionTemplateIndex(res *permissions.SearchTemplatesResponse, id string) int {
	for i, t := range res.PermissionTemplates {
		if t.Id == id {
			return i
		}
	}
	return -1
}

func stringOrNull(s string) types.String {
	if s == "" {
		return types.StringNull()
	}
	return types.StringValue(s)
}

func templatePermissionValidators() []validator.String {
	return []validator.String{allowedOptions(templatePermissionValues...)}
}
