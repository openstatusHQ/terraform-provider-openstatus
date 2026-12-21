package environmentvariable

import (
	"context"

	"terraform-provider-openstatus/internal/client"

	environmentvariablev1 "buf.build/gen/go/openstatus/api/protocolbuffers/go/openstatus/environment_variable/v1"

	"connectrpc.com/connect"

	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

var (
	_ datasource.DataSource              = (*environmentVariableDataSource)(nil)
	_ datasource.DataSourceWithConfigure = (*environmentVariableDataSource)(nil)
)

func NewEnvironmentVariableDataSource() datasource.DataSource {
	return &environmentVariableDataSource{}
}

type environmentVariableDataSource struct {
	client *client.Client
}

type environmentVariableDataSourceModel struct {
	ID        types.String `tfsdk:"id"`
	Key       types.String `tfsdk:"key"`
	Value     types.String `tfsdk:"value"`
	CreatedAt types.String `tfsdk:"created_at"`
	UpdatedAt types.String `tfsdk:"updated_at"`
}

func (d *environmentVariableDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_environment_variable"
}

func (d *environmentVariableDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, _ *datasource.ConfigureResponse) {
	if req.ProviderData == nil {
		return
	}
	d.client = req.ProviderData.(providerConfig).Client
}

func (d *environmentVariableDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "Fetches a workspace environment variable by key, including its value. Requires the `monitors:read` permission on your API token.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:            true,
				MarkdownDescription: "The same as `key`.",
			},
			"key": schema.StringAttribute{
				Required:            true,
				MarkdownDescription: "Key of the variable. Case-sensitive.",
				Validators:          []validator.String{stringvalidator.RegexMatches(keyPattern, keyPatternMessage)},
			},
			"value": schema.StringAttribute{
				Computed:            true,
				Sensitive:           true,
				MarkdownDescription: "Value filled in for `{{KEY}}` when a check runs.",
			},
			"created_at": schema.StringAttribute{
				Computed:            true,
				MarkdownDescription: "Timestamp when the variable was created (RFC 3339).",
			},
			"updated_at": schema.StringAttribute{
				Computed:            true,
				MarkdownDescription: "Timestamp when the value was last changed (RFC 3339).",
			},
		},
	}
}

func (d *environmentVariableDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var data environmentVariableDataSourceModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &data)...)
	if resp.Diagnostics.HasError() {
		return
	}

	getReq := &environmentvariablev1.GetEnvironmentVariableRequest{}
	getReq.SetKey(data.Key.ValueString())

	apiResp, err := d.client.EnvironmentVariable.GetEnvironmentVariable(ctx, connect.NewRequest(getReq))
	if err != nil {
		resp.Diagnostics.AddError("Error reading environment variable", err.Error())
		return
	}

	api := apiResp.Msg.GetEnvironmentVariable()
	if api == nil {
		resp.Diagnostics.AddError("Environment variable not found", "No environment variable returned for key: "+data.Key.ValueString())
		return
	}

	data.ID = types.StringValue(api.GetKey())
	data.Key = types.StringValue(api.GetKey())
	data.Value = types.StringValue(api.GetValue())
	data.CreatedAt = types.StringValue(api.GetCreatedAt())
	data.UpdatedAt = types.StringValue(api.GetUpdatedAt())

	resp.Diagnostics.Append(resp.State.Set(ctx, &data)...)
}
