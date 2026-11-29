package playbook

import (
	"context"
	"fmt"
	"strings"

	"terraform-provider-openstatus/internal/client"

	playbookv1 "buf.build/gen/go/openstatus/api/protocolbuffers/go/openstatus/playbook/v1"

	"connectrpc.com/connect"

	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

var (
	_ resource.Resource                   = (*playbookResource)(nil)
	_ resource.ResourceWithConfigure      = (*playbookResource)(nil)
	_ resource.ResourceWithImportState    = (*playbookResource)(nil)
	_ resource.ResourceWithValidateConfig = (*playbookResource)(nil)
)

func NewPlaybookResource() resource.Resource {
	return &playbookResource{}
}

type playbookResource struct {
	client *client.Client
}

type playbookModel struct {
	Slug        types.String `tfsdk:"slug"`
	Title       types.String `tfsdk:"title"`
	Description types.String `tfsdk:"description"`
	Content     types.String `tfsdk:"content"`
	Variables   types.Map    `tfsdk:"variables"`
	CreatedAt   types.String `tfsdk:"created_at"`
	UpdatedAt   types.String `tfsdk:"updated_at"`
}

func (r *playbookResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_playbook"
}

func (r *playbookResource) Configure(_ context.Context, req resource.ConfigureRequest, _ *resource.ConfigureResponse) {
	if req.ProviderData == nil {
		return
	}
	r.client = req.ProviderData.(providerConfig).Client
}

func suggestedList() string {
	quoted := make([]string, len(SuggestedSlugs))
	for i, s := range SuggestedSlugs {
		quoted[i] = "`" + s + "`"
	}
	return strings.Join(quoted[:len(quoted)-1], ", ") + " and " + quoted[len(quoted)-1]
}

func (r *playbookResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "Manages a playbook: markdown guidance the OpenStatus agent follows when it runs incidents, " +
			"writes status page updates, schedules maintenance or drafts postmortems.\n\n" +
			"The agent's drafts look for " + suggestedList() + " by slug, and the dashboard offers a starting template for each. " +
			"Those four don't count toward the limit of 20 other playbooks per workspace. " +
			"If the workspace already has a playbook under the slug, creating the resource fails; import it instead, so its content isn't overwritten.",
		Attributes: map[string]schema.Attribute{
			"slug": schema.StringAttribute{
				Required: true,
				MarkdownDescription: "Identifies the playbook within the workspace, and is what `terraform import` takes. " +
					"It uses lowercase letters, digits and single hyphens, max 64 characters. Changing it forces a new resource.",
				PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()},
				Validators: []validator.String{
					stringvalidator.LengthAtMost(maxSlugChars),
					stringvalidator.RegexMatches(slugPattern, "must use lowercase letters, digits and single hyphens"),
				},
			},
			"title": schema.StringAttribute{
				Required:            true,
				MarkdownDescription: "Name of the playbook (1 to 100 characters).",
			},
			"description": schema.StringAttribute{
				Required:            true,
				MarkdownDescription: "What the playbook covers (1 to 500 characters). The agent reads it to decide when to open the playbook.",
			},
			"content": schema.StringAttribute{
				Required: true,
				MarkdownDescription: "The playbook in markdown, at most 10000 characters with its variables filled in. " +
					"`{{name}}` marks a variable. Leading and trailing whitespace is ignored.",
			},
			"variables": schema.MapAttribute{
				Optional:    true,
				ElementType: types.StringType,
				MarkdownDescription: "Values for the `{{name}}` variables in `content`, by name. Names use lowercase letters, digits and underscores; " +
					"values are at most 500 characters. Every variable must be referenced in `content` and have a non-empty value. " +
					"A variable referenced in `content` without a value is left as written.",
			},
			"created_at": schema.StringAttribute{
				Computed:            true,
				MarkdownDescription: "When the playbook was created (RFC 3339).",
				PlanModifiers:       []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"updated_at": schema.StringAttribute{
				Computed:            true,
				MarkdownDescription: "When the playbook was last changed (RFC 3339).",
			},
		},
	}
}

func (r *playbookResource) ValidateConfig(ctx context.Context, req resource.ValidateConfigRequest, resp *resource.ValidateConfigResponse) {
	var data playbookModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &data)...)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(validateModel(ctx, data)...)
}

func validateModel(ctx context.Context, data playbookModel) diag.Diagnostics {
	var diags diag.Diagnostics

	if !data.Title.IsNull() && !data.Title.IsUnknown() {
		diags.Append(validateText(path.Root("title"), "Title", data.Title.ValueString(), maxTitleChars)...)
	}
	if !data.Description.IsNull() && !data.Description.IsUnknown() {
		diags.Append(validateText(path.Root("description"), "Description", data.Description.ValueString(), maxDescriptionChars)...)
	}

	if !data.Content.IsNull() && !data.Content.IsUnknown() {
		variables, known, d := variablesFromModel(ctx, data.Variables)
		diags.Append(d...)
		if !d.HasError() {
			diags.Append(validateContent(data.Content.ValueString(), variables, known)...)
		}
	}

	return diags
}

// variablesFromModel reads the variables map. known is false while any value
// is still unknown at plan time.
func variablesFromModel(ctx context.Context, m types.Map) (map[string]string, bool, diag.Diagnostics) {
	out := map[string]string{}
	if m.IsNull() {
		return out, true, nil
	}
	if m.IsUnknown() {
		return out, false, nil
	}
	// A null value is reported even when another value is still unknown, so
	// the error always shows at plan time regardless of map order.
	var diags diag.Diagnostics
	known := true
	for name, v := range m.Elements() {
		switch {
		case v.IsUnknown():
			known = false
		case v.IsNull():
			diags.AddAttributeError(path.Root("variables").AtMapKey(name), "Empty variable",
				fmt.Sprintf("Variable %q is null. Remove it instead; OpenStatus does not store empty values.", name))
		}
	}
	if !known || diags.HasError() {
		return out, known, diags
	}
	diags.Append(m.ElementsAs(ctx, &out, false)...)
	return out, true, diags
}

func (r *playbookResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var data playbookModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &data)...)
	if resp.Diagnostics.HasError() {
		return
	}

	variables, _, diags := variablesFromModel(ctx, data.Variables)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}

	slug := data.Slug.ValueString()
	apiReq := &playbookv1.CreatePlaybookRequest{}
	apiReq.SetSlug(slug)
	apiReq.SetTitle(data.Title.ValueString())
	apiReq.SetDescription(data.Description.ValueString())
	apiReq.SetContent(data.Content.ValueString())
	apiReq.SetVariables(variables)

	apiResp, err := r.client.Playbook.CreatePlaybook(ctx, connect.NewRequest(apiReq))
	if err != nil {
		// A taken slug is failed_precondition. Pointing at import keeps the
		// workspace's content from being overwritten (and later deleted).
		if code := connect.CodeOf(err); code == connect.CodeFailedPrecondition || code == connect.CodeAlreadyExists {
			resp.Diagnostics.AddError("Playbook already exists",
				fmt.Sprintf("The workspace already has a %q playbook. To manage it without losing its content, import it: terraform import <address> %s\n\n%s", slug, slug, err))
			return
		}
		resp.Diagnostics.AddError("Error creating playbook", err.Error())
		return
	}

	resp.Diagnostics.Append(playbookAPIToModel(ctx, apiResp.Msg.GetPlaybook(), &data)...)
	resp.Diagnostics.Append(resp.State.Set(ctx, &data)...)
}

func (r *playbookResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var data playbookModel
	resp.Diagnostics.Append(req.State.Get(ctx, &data)...)
	if resp.Diagnostics.HasError() {
		return
	}

	getReq := &playbookv1.GetPlaybookRequest{}
	getReq.SetSlug(data.Slug.ValueString())

	apiResp, err := r.client.Playbook.GetPlaybook(ctx, connect.NewRequest(getReq))
	if err != nil {
		if client.IsNotFound(err) {
			resp.State.RemoveResource(ctx)
			return
		}
		resp.Diagnostics.AddError("Error reading playbook", err.Error())
		return
	}

	resp.Diagnostics.Append(playbookAPIToModel(ctx, apiResp.Msg.GetPlaybook(), &data)...)
	resp.Diagnostics.Append(resp.State.Set(ctx, &data)...)
}

func (r *playbookResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var data playbookModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &data)...)
	if resp.Diagnostics.HasError() {
		return
	}

	variables, _, diags := variablesFromModel(ctx, data.Variables)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}

	apiResp, err := r.client.Playbook.UpdatePlaybook(ctx, connect.NewRequest(newUpdateRequest(data, variables)))
	if err != nil {
		resp.Diagnostics.AddError("Error updating playbook", err.Error())
		return
	}

	resp.Diagnostics.Append(playbookAPIToModel(ctx, apiResp.Msg.GetPlaybook(), &data)...)
	resp.Diagnostics.Append(resp.State.Set(ctx, &data)...)
}

func (r *playbookResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var data playbookModel
	resp.Diagnostics.Append(req.State.Get(ctx, &data)...)
	if resp.Diagnostics.HasError() {
		return
	}

	deleteReq := &playbookv1.DeletePlaybookRequest{}
	deleteReq.SetSlug(data.Slug.ValueString())

	_, err := r.client.Playbook.DeletePlaybook(ctx, connect.NewRequest(deleteReq))
	if err != nil && !client.IsNotFound(err) {
		resp.Diagnostics.AddError("Error deleting playbook", err.Error())
	}
}

// ImportState takes the slug, which identifies a playbook within the workspace.
func (r *playbookResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("slug"), types.StringValue(req.ID))...)
}

// newUpdateRequest always sends content and variables: UpdatePlaybook replaces
// both, so removing a variable from the configuration unsets it.
func newUpdateRequest(data playbookModel, variables map[string]string) *playbookv1.UpdatePlaybookRequest {
	req := &playbookv1.UpdatePlaybookRequest{}
	req.SetSlug(data.Slug.ValueString())
	req.SetTitle(data.Title.ValueString())
	req.SetDescription(data.Description.ValueString())
	req.SetContent(data.Content.ValueString())
	req.SetVariables(variables)
	return req
}

func playbookAPIToModel(ctx context.Context, api *playbookv1.Playbook, data *playbookModel) diag.Diagnostics {
	var diags diag.Diagnostics

	data.Slug = types.StringValue(api.GetSlug())
	data.Title = keepIfTrimEqual(data.Title, api.GetTitle())
	data.Description = keepIfTrimEqual(data.Description, api.GetDescription())
	data.Content = keepIfTrimEqual(data.Content, api.GetContent())
	data.CreatedAt = types.StringValue(api.GetCreatedAt())
	data.UpdatedAt = types.StringValue(api.GetUpdatedAt())

	if len(api.GetVariables()) > 0 {
		prior, _, d := variablesFromModel(ctx, data.Variables)
		diags.Append(d...)
		m, d := types.MapValueFrom(ctx, types.StringType, keepVariablesIfTrimEqual(prior, api.GetVariables()))
		diags.Append(d...)
		data.Variables = m
	} else {
		data.Variables = emptyOrNullMap(ctx, data.Variables, &diags)
	}

	return diags
}

// emptyOrNullMap maps "no variables" back to the shape Terraform planned:
// null when the attribute was omitted, an empty map for `variables = {}`.
// variables is Optional and not Computed, so writing null over a planned empty
// map fails the apply with "Provider produced inconsistent result after apply".
func emptyOrNullMap(ctx context.Context, planned types.Map, diags *diag.Diagnostics) types.Map {
	if planned.IsNull() || planned.IsUnknown() {
		return types.MapNull(types.StringType)
	}
	m, d := types.MapValueFrom(ctx, types.StringType, map[string]string{})
	diags.Append(d...)
	return m
}
