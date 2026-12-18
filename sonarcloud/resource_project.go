package sonarcloud

import (
	"context"
	"errors"
	"fmt"
	"path"
	"strings"

	"github.com/emisgroup/go-sonarcloud/sonarcloud/components"
	"github.com/emisgroup/go-sonarcloud/sonarcloud/projects"
	tfpath "github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

var (
	_ resource.Resource                = &resourceProject{}
	_ resource.ResourceWithConfigure   = &resourceProject{}
	_ resource.ResourceWithImportState = &resourceProject{}
)

type ProjectResourceModel struct {
	ID               types.String `tfsdk:"id"`
	Name             types.String `tfsdk:"name"`
	Key              types.String `tfsdk:"key"`
	Visibility       types.String `tfsdk:"visibility"`
	GithubRepository types.String `tfsdk:"github_repository"`
}

func NewProjectResource() resource.Resource {
	return &resourceProject{}
}

type resourceProject struct {
	p sonarcloudProvider
}

func (r *resourceProject) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_project"
}

func (r *resourceProject) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "This resource manages a project.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed: true,
			},
			"name": schema.StringAttribute{
				Required: true,
				Description: "The name of the project. **Warning:** forces project recreation when changed. " +
					"Must equal the repository name when `github_repository` is set.",
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.RequiresReplace(),
				},
				Validators: []validator.String{
					stringLengthBetween(1, 255),
				},
			},
			"key": schema.StringAttribute{
				Required:    true,
				Description: "The key of the project. **Warning**: must be globally unique.",
				Validators: []validator.String{
					stringLengthBetween(1, 400),
				},
			},
			"visibility": schema.StringAttribute{
				Optional: true,
				Computed: true,
				Description: "The visibility of the project. Use `private` to only share it with your organization." +
					" Use `public` if the project should be visible to everyone. Defaults to the organization's default visibility." +
					" **Note:** private projects are only available when you have a SonarCloud subscription.",
				Validators: []validator.String{
					allowedOptions("public", "private"),
				},
			},
			"github_repository": schema.StringAttribute{
				Optional: true,
				Computed: true,
				Description: "The GitHub repository, as `owner/name`, to import the project from. The project is then bound " +
					"to the repository, which features such as Automatic Analysis and pull request decoration require. The " +
					"repository must be visible to the organization's SonarCloud GitHub App installation. " +
					"**Warning:** setting or changing this on an existing project that is not bound to the repository forces " +
					"project recreation, which deletes its analysis history. Removing it from the configuration does not " +
					"unbind the project. Uses SonarCloud endpoints that are not part of the documented Web API.",
				PlanModifiers: []planmodifier.String{
					githubRepositoryPlanModifier{},
				},
				Validators: []validator.String{
					validGithubRepository(),
				},
			},
		},
	}
}

func (r *resourceProject) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	if p := providerFromData(req.ProviderData, &resp.Diagnostics); p != nil {
		r.p = *p
	}
}

func (r *resourceProject) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	if !checkConfigured(r.p, &resp.Diagnostics) {
		return
	}

	var plan ProjectResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}

	if !plan.GithubRepository.IsNull() && !plan.GithubRepository.IsUnknown() {
		r.importFromGithub(ctx, plan, resp)
		return
	}

	request := projects.CreateRequest{
		Name:         plan.Name.ValueString(),
		Organization: r.p.organization,
		Project:      plan.Key.ValueString(),
		Visibility:   plan.Visibility.ValueString(),
	}

	res, err := r.p.client.Projects.Create(request)
	if err != nil {
		resp.Diagnostics.AddError(
			"Could not create the project",
			fmt.Sprintf("The Create request returned an error: %+v", err),
		)
		return
	}

	result := ProjectResourceModel{
		ID:               types.StringValue(res.Project.Key),
		Name:             types.StringValue(res.Project.Name),
		Key:              types.StringValue(res.Project.Key),
		Visibility:       types.StringValue(plan.Visibility.ValueString()),
		GithubRepository: types.StringNull(),
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, result)...)
}

// importFromGithub creates the project the way the SonarCloud UI does, so that it is bound to its repository.
func (r *resourceProject) importFromGithub(ctx context.Context, plan ProjectResourceModel, resp *resource.CreateResponse) {
	key := plan.Key.ValueString()
	slug := plan.GithubRepository.ValueString()

	// Provisioning never reuses an existing project: it creates another one with a numeric suffix on the key.
	if _, err := r.p.client.Components.Show(components.ShowRequest{Component: key}); err == nil {
		resp.Diagnostics.AddError(
			"Project already exists",
			fmt.Sprintf("Project %q already exists, so it cannot be imported from GitHub. Import it into the Terraform state instead, or delete it first.", key),
		)
		return
	} else if !isAPINotFound(err) {
		resp.Diagnostics.AddError("Could not read the project", fmt.Sprintf("The Show request returned an error: %+v", err))
		return
	}

	repo, err := r.p.v1Internal.Repository(slug)
	if err != nil {
		resp.Diagnostics.AddError("Could not find the GitHub repository", err.Error())
		return
	}
	if len(repo.LinkedProjects) > 0 {
		resp.Diagnostics.AddError(
			"GitHub repository already bound",
			fmt.Sprintf("Repository %q is already bound to project %q.", slug, repo.LinkedProjects[0].Key),
		)
		return
	}
	if name := path.Base(repo.Slug); name != plan.Name.ValueString() {
		resp.Diagnostics.AddAttributeError(
			tfpath.Root("name"),
			"Name does not match the GitHub repository",
			fmt.Sprintf("Projects imported from GitHub are named after the repository, and SonarCloud has no API to rename them. Set name to %q.", name),
		)
		return
	}

	created, err := r.p.v1Internal.ProvisionProject(repo.InstallationKey)
	if err != nil {
		resp.Diagnostics.AddError("Could not import the project from GitHub", fmt.Sprintf("The provision request returned an error: %+v", err))
		return
	}

	if created != key {
		if err := r.p.client.Projects.UpdateKey(projects.UpdateKeyRequest{From: created, To: key}); err != nil {
			resp.Diagnostics.AddError(
				"Could not update the project key",
				fmt.Sprintf("SonarCloud created project %q, which must be renamed or deleted manually. The UpdateKey request returned an error: %+v", created, err),
			)
			return
		}
	}

	current, ok, err := r.findProject(key)
	if err != nil || !ok {
		resp.Diagnostics.AddError("Could not read the imported project", fmt.Sprintf("Project %q: %v", key, err))
		return
	}

	if v := plan.Visibility; !v.IsNull() && !v.IsUnknown() && v.ValueString() != current.Visibility.ValueString() {
		err := r.p.client.Projects.UpdateVisibility(projects.UpdateVisibilityRequest{Project: key, Visibility: v.ValueString()})
		if err != nil {
			resp.Diagnostics.AddError(
				"Could not update the project visibility",
				fmt.Sprintf("The UpdateVisibility request returned an error: %+v", err),
			)
			return
		}
		current.Visibility = v
	}

	current.GithubRepository = plan.GithubRepository
	resp.Diagnostics.Append(resp.State.Set(ctx, current)...)
}

func (r *resourceProject) findProject(key string) (ProjectResourceModel, bool, error) {
	response, err := r.p.client.Projects.SearchAll(projects.SearchRequest{Projects: key})
	if err != nil {
		return ProjectResourceModel{}, false, err
	}
	p, ok := findProject(response, key)
	return ProjectResourceModel{ID: p.ID, Name: p.Name, Key: p.Key, Visibility: p.Visibility}, ok, nil
}

// readGithubRepository returns the repository the project is bound to, keeping the configured spelling when it only differs in case.
func (r *resourceProject) readGithubRepository(key string, prior types.String) (types.String, bool, error) {
	nav, err := r.p.v1Internal.Navigation(key)
	if errors.Is(err, errV1NotFound) {
		return types.StringNull(), false, nil
	}
	if err != nil {
		return types.StringNull(), false, err
	}
	if nav.Alm == nil || nav.Alm.Key != "github" {
		return types.StringNull(), true, nil
	}
	repo := githubRepositoryFromURL(nav.Alm.URL)
	if strings.EqualFold(repo, prior.ValueString()) {
		return prior, true, nil
	}
	return types.StringValue(repo), true, nil
}

func (r *resourceProject) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state ProjectResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	result, ok, err := r.findProject(state.Key.ValueString())
	if err != nil {
		resp.Diagnostics.AddError(
			"Could not read the project",
			fmt.Sprintf("The SearchAll request returned an error: %+v", err),
		)
		return
	}
	if !ok {
		resp.State.RemoveResource(ctx)
		return
	}

	repo, ok, err := r.readGithubRepository(result.Key.ValueString(), state.GithubRepository)
	if err != nil {
		resp.Diagnostics.AddError("Could not read the project binding", err.Error())
		return
	}
	if !ok {
		resp.State.RemoveResource(ctx)
		return
	}
	result.GithubRepository = repo

	resp.Diagnostics.Append(resp.State.Set(ctx, result)...)
}

func (r *resourceProject) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var state ProjectResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	var plan ProjectResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}

	changed := changedAttrs(req, resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}

	if _, ok := changed["key"]; ok {
		request := projects.UpdateKeyRequest{
			From: state.Key.ValueString(),
			To:   plan.Key.ValueString(),
		}

		err := r.p.client.Projects.UpdateKey(request)
		if err != nil {
			resp.Diagnostics.AddError(
				"Could not update the project key",
				fmt.Sprintf("The UpdateKey request returned an error: %+v", err),
			)
			return
		}
	}

	if _, ok := changed["visibility"]; ok {
		request := projects.UpdateVisibilityRequest{
			Project:    plan.Key.ValueString(),
			Visibility: plan.Visibility.ValueString(),
		}

		err := r.p.client.Projects.UpdateVisibility(request)
		if err != nil {
			resp.Diagnostics.AddError(
				"Could not update the project visibility",
				fmt.Sprintf("The UpdateVisibility request returned an error: %+v", err),
			)
			return
		}
	}

	result, ok, err := r.findProject(plan.Key.ValueString())
	if err != nil {
		resp.Diagnostics.AddError(
			"Could not read the project",
			fmt.Sprintf("The SearchAll request returned an error: %+v", err),
		)
		return
	}
	if ok {
		result.GithubRepository = plan.GithubRepository
		resp.Diagnostics.Append(resp.State.Set(ctx, result)...)
	}
}

func (r *resourceProject) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state ProjectResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	request := projects.DeleteRequest{
		Project: state.Key.ValueString(),
	}

	err := r.p.client.Projects.Delete(request)
	if err != nil {
		resp.Diagnostics.AddError(
			"Could not delete the project",
			fmt.Sprintf("The Delete request returned an error: %+v", err),
		)
		return
	}

	resp.State.RemoveResource(ctx)
}

func (r *resourceProject) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	resource.ImportStatePassthroughID(ctx, tfpath.Root("key"), req, resp)
}

// githubRepositoryPlanModifier keeps the prior value when github_repository is not configured, so existing projects are
// left alone, and replaces the project when it is configured but the project is not bound to that repository.
type githubRepositoryPlanModifier struct{}

var _ planmodifier.String = githubRepositoryPlanModifier{}

func (m githubRepositoryPlanModifier) Description(_ context.Context) string {
	return "Keeps the prior value when unset and requires replacement when the configured repository differs from the binding."
}

func (m githubRepositoryPlanModifier) MarkdownDescription(ctx context.Context) string {
	return m.Description(ctx)
}

func (m githubRepositoryPlanModifier) PlanModifyString(_ context.Context, req planmodifier.StringRequest, resp *planmodifier.StringResponse) {
	if req.Plan.Raw.IsNull() || req.ConfigValue.IsUnknown() {
		return
	}

	if req.ConfigValue.IsNull() {
		if req.State.Raw.IsNull() {
			resp.PlanValue = types.StringNull()
		} else {
			resp.PlanValue = req.StateValue
		}
		return
	}

	if req.State.Raw.IsNull() {
		return
	}
	if strings.EqualFold(req.ConfigValue.ValueString(), req.StateValue.ValueString()) {
		resp.PlanValue = req.StateValue
		return
	}
	resp.RequiresReplace = true
}
