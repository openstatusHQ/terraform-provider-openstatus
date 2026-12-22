package environmentvariable

import (
	"context"
	"fmt"

	"terraform-provider-openstatus/internal/client"

	environmentvariablev1 "buf.build/gen/go/openstatus/api/protocolbuffers/go/openstatus/environment_variable/v1"

	"connectrpc.com/connect"

	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

var (
	_ resource.Resource                = (*environmentVariableResource)(nil)
	_ resource.ResourceWithConfigure   = (*environmentVariableResource)(nil)
	_ resource.ResourceWithImportState = (*environmentVariableResource)(nil)
)

func NewEnvironmentVariableResource() resource.Resource {
	return &environmentVariableResource{}
}

type environmentVariableResource struct {
	client *client.Client
}

type environmentVariableModel struct {
	ID    types.String `tfsdk:"id"`
	Key   types.String `tfsdk:"key"`
	Value types.String `tfsdk:"value"`
}

func (r *environmentVariableResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_environment_variable"
}

func (r *environmentVariableResource) Configure(_ context.Context, req resource.ConfigureRequest, _ *resource.ConfigureResponse) {
	if req.ProviderData == nil {
		return
	}
	r.client = req.ProviderData.(providerConfig).Client
}

func (r *environmentVariableResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "Manages a workspace environment variable: a value that monitors reference as `{{KEY}}` in their URL or target, header values and body, and that OpenStatus fills in when a check runs.\n\n" +
			"HCL passes `{{KEY}}` through untouched. Write the reference through the resource, as in `\"Bearer {{${openstatus_environment_variable.token.key}}}\"`, so Terraform creates the variable before the monitor that uses it.\n\n" +
			"`value` is sensitive in Terraform only: OpenStatus stores it in plaintext, and every workspace member and every API token with the `monitors:read` permission can read it. Managing variables requires `monitors:write`. " +
			"A workspace can have at most 100 environment variables. If the workspace already has a variable under the key, creating the resource fails; import it instead, so its value isn't overwritten.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:            true,
				MarkdownDescription: "The same as `key`.",
				PlanModifiers:       []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"key": schema.StringAttribute{
				Required: true,
				MarkdownDescription: "Name of the variable, referenced as `{{KEY}}`, and what `terraform import` takes. " +
					"Starts with a letter or an underscore, followed by letters, digits and underscores, up to 64 characters. Case-sensitive. Changing it replaces the variable.",
				PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()},
				Validators:    []validator.String{stringvalidator.RegexMatches(keyPattern, keyPatternMessage)},
			},
			"value": schema.StringAttribute{
				Required:            true,
				Sensitive:           true,
				MarkdownDescription: "Value filled in for `{{KEY}}` when a check runs (1 to 8192 characters). Stored as written, without trimming.",
				Validators:          []validator.String{stringvalidator.UTF8LengthBetween(minValueChars, maxValueChars)},
			},
		},
	}
}

func (r *environmentVariableResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var data environmentVariableModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &data)...)
	if resp.Diagnostics.HasError() {
		return
	}

	key := data.Key.ValueString()
	apiReq := &environmentvariablev1.CreateEnvironmentVariableRequest{}
	apiReq.SetKey(key)
	apiReq.SetValue(data.Value.ValueString())

	apiResp, err := r.client.EnvironmentVariable.CreateEnvironmentVariable(ctx, connect.NewRequest(apiReq))
	if err != nil {
		// A taken key is failed_precondition. Pointing at import keeps the
		// workspace's value from being overwritten (and later deleted).
		if code := connect.CodeOf(err); code == connect.CodeFailedPrecondition || code == connect.CodeAlreadyExists {
			resp.Diagnostics.AddError("Environment variable already exists",
				fmt.Sprintf("The workspace already has an environment variable %s. To manage it without losing its value, import it: terraform import <address> %s\n\n%s", key, key, err))
			return
		}
		resp.Diagnostics.AddError("Error creating environment variable", err.Error())
		return
	}

	variable := apiResp.Msg.GetEnvironmentVariable()
	if variable == nil {
		resp.Diagnostics.AddError("Error creating environment variable", "The API returned an empty response.")
		return
	}

	environmentVariableAPIToModel(variable, &data)
	resp.Diagnostics.Append(resp.State.Set(ctx, &data)...)
}

func (r *environmentVariableResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var data environmentVariableModel
	resp.Diagnostics.Append(req.State.Get(ctx, &data)...)
	if resp.Diagnostics.HasError() {
		return
	}

	getReq := &environmentvariablev1.GetEnvironmentVariableRequest{}
	getReq.SetKey(data.Key.ValueString())

	apiResp, err := r.client.EnvironmentVariable.GetEnvironmentVariable(ctx, connect.NewRequest(getReq))
	if err != nil {
		if client.IsNotFound(err) {
			resp.State.RemoveResource(ctx)
			return
		}
		resp.Diagnostics.AddError("Error reading environment variable", err.Error())
		return
	}

	variable := apiResp.Msg.GetEnvironmentVariable()
	if variable == nil {
		resp.State.RemoveResource(ctx)
		return
	}

	environmentVariableAPIToModel(variable, &data)
	resp.Diagnostics.Append(resp.State.Set(ctx, &data)...)
}

func (r *environmentVariableResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var data environmentVariableModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &data)...)
	if resp.Diagnostics.HasError() {
		return
	}

	// The key never changes in place: a new key replaces the resource.
	updateReq := &environmentvariablev1.UpdateEnvironmentVariableRequest{}
	updateReq.SetKey(data.Key.ValueString())
	updateReq.SetValue(data.Value.ValueString())

	apiResp, err := r.client.EnvironmentVariable.UpdateEnvironmentVariable(ctx, connect.NewRequest(updateReq))
	if err != nil {
		resp.Diagnostics.AddError("Error updating environment variable", err.Error())
		return
	}

	variable := apiResp.Msg.GetEnvironmentVariable()
	if variable == nil {
		resp.Diagnostics.AddError("Error updating environment variable", "The API returned an empty response.")
		return
	}

	environmentVariableAPIToModel(variable, &data)
	resp.Diagnostics.Append(resp.State.Set(ctx, &data)...)
}

func (r *environmentVariableResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var data environmentVariableModel
	resp.Diagnostics.Append(req.State.Get(ctx, &data)...)
	if resp.Diagnostics.HasError() {
		return
	}

	deleteReq := &environmentvariablev1.DeleteEnvironmentVariableRequest{}
	deleteReq.SetKey(data.Key.ValueString())

	_, err := r.client.EnvironmentVariable.DeleteEnvironmentVariable(ctx, connect.NewRequest(deleteReq))
	if err != nil && !client.IsNotFound(err) {
		resp.Diagnostics.AddError("Error deleting environment variable", err.Error())
	}
}

// ImportState takes the key: every RPC addresses a variable by it.
func (r *environmentVariableResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	if !keyPattern.MatchString(req.ID) {
		resp.Diagnostics.AddError("Invalid environment variable key",
			fmt.Sprintf("Import takes the variable's key, which %s. Got %q.", keyPatternMessage, req.ID))
		return
	}
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), types.StringValue(req.ID))...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("key"), types.StringValue(req.ID))...)
}

func environmentVariableAPIToModel(api *environmentvariablev1.EnvironmentVariable, data *environmentVariableModel) {
	data.ID = types.StringValue(api.GetKey())
	data.Key = types.StringValue(api.GetKey())
	data.Value = types.StringValue(api.GetValue())
}
