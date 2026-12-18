package sonarcloud

import (
	"context"
	"fmt"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"

	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/emisgroup/go-sonarcloud/sonarcloud/user_groups"
)

var (
	_ resource.Resource                = &resourceUserGroupMember{}
	_ resource.ResourceWithConfigure   = &resourceUserGroupMember{}
	_ resource.ResourceWithImportState = &resourceUserGroupMember{}
)

func NewUserGroupMemberResource() resource.Resource {
	return &resourceUserGroupMember{}
}

type resourceUserGroupMember struct {
	p sonarcloudProvider
}

func (r *resourceUserGroupMember) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_user_group_member"
}

func (r *resourceUserGroupMember) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "This resource manages a single member of a user group.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed: true,
			},
			"group": schema.StringAttribute{
				Optional:    true,
				Description: "The name of the group to which the user should be added.",
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.RequiresReplace(),
				},
			},
			"login": schema.StringAttribute{
				Required:    true,
				Description: "The login of the user that should be added to the group.",
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.RequiresReplace(),
				},
			},
		},
	}
}

func (r *resourceUserGroupMember) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	if p := providerFromData(req.ProviderData, &resp.Diagnostics); p != nil {
		r.p = *p
	}
}

func (r *resourceUserGroupMember) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	if !r.p.configured {
		resp.Diagnostics.AddError(
			"Provider not configured",
			"The provider hasn't been configured before apply, likely because it depends on an unknown value from another resource. "+
				"This leads to weird stuff happening, so we'd prefer if you didn't do that. Thanks!",
		)
		return
	}

	// Retrieve values from plan
	var plan GroupMember
	diags := req.Plan.Get(ctx, &plan)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}

	// Fill in api action struct
	request := user_groups.AddUserRequest{
		Login:        plan.Login.ValueString(),
		Name:         plan.Group.ValueString(),
		Organization: r.p.organization,
	}

	err := r.p.client.UserGroups.AddUser(request)
	if err != nil {
		resp.Diagnostics.AddError(
			"Could not create the user_group_member.",
			fmt.Sprintf("The AddUser request returned an error: %+v", err),
		)
		return
	}

	// We have no response, assume the values were set when no error has been returned and just set ID
	state := plan
	state.ID = types.StringValue(fmt.Sprintf("%s%s", plan.Group.ValueString(), plan.Login.ValueString()))
	diags = resp.State.Set(ctx, state)

	resp.Diagnostics.Append(diags...)
}

func (r *resourceUserGroupMember) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	// Retrieve values from state
	var state GroupMember
	diags := req.State.Get(ctx, &state)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}

	// Fill in api action struct
	request := user_groups.UsersRequest{
		Q:    state.Login.ValueString(),
		Name: state.Group.ValueString(),
	}

	response, err := r.p.client.UserGroups.UsersAll(request)
	if err != nil {
		resp.Diagnostics.AddError(
			"Could not read the user_group_member.",
			fmt.Sprintf("The UsersAll request returned an error: %+v", err),
		)
		return
	}

	// Check if the resource exists the list of retrieved resources
	if result, ok := findGroupMember(response, state.Group.ValueString(), state.Login.ValueString()); ok {
		diags = resp.State.Set(ctx, result)
		resp.Diagnostics.Append(diags...)
	} else {
		resp.State.RemoveResource(ctx)
	}
}

func (r *resourceUserGroupMember) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	// NOOP, we always need to recreate
}

func (r *resourceUserGroupMember) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	// Retrieve values from state
	var state GroupMember
	diags := req.State.Get(ctx, &state)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}

	// Fill in api action struct
	request := user_groups.RemoveUserRequest{
		Login:        state.Login.ValueString(),
		Name:         state.Group.ValueString(),
		Organization: r.p.organization,
	}

	err := r.p.client.UserGroups.RemoveUser(request)
	if err != nil {
		resp.Diagnostics.AddError(
			"Could not delete the user_group_member.",
			fmt.Sprintf("The RemoveUser request returned an error: %+v", err),
		)
		return
	}

	resp.State.RemoveResource(ctx)
}

func (r *resourceUserGroupMember) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	idParts := strings.Split(req.ID, ",")
	if len(idParts) != 2 || idParts[0] == "" || idParts[1] == "" {
		resp.Diagnostics.AddError(
			"Unexpected Import Identifier",
			fmt.Sprintf("Expected import identifier with format: login,group. Got: %q", req.ID),
		)
		return
	}

	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("login"), idParts[0])...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("group"), idParts[1])...)
}
