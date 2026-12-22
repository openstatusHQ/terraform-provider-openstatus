package environmentvariable

import (
	"context"

	"terraform-provider-openstatus/internal/client"

	environmentvariablev1 "buf.build/gen/go/openstatus/api/protocolbuffers/go/openstatus/environment_variable/v1"

	"connectrpc.com/connect"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

var (
	_ datasource.DataSource              = (*environmentVariablesDataSource)(nil)
	_ datasource.DataSourceWithConfigure = (*environmentVariablesDataSource)(nil)
)

func NewEnvironmentVariablesDataSource() datasource.DataSource {
	return &environmentVariablesDataSource{}
}

type environmentVariablesDataSource struct {
	client *client.Client
}

type environmentVariablesDataSourceModel struct {
	EnvironmentVariables types.List `tfsdk:"environment_variables"`
}

var environmentVariableSummaryObjTypes = map[string]attr.Type{
	"key":        types.StringType,
	"created_at": types.StringType,
	"updated_at": types.StringType,
}

func (d *environmentVariablesDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_environment_variables"
}

func (d *environmentVariablesDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, _ *datasource.ConfigureResponse) {
	if req.ProviderData == nil {
		return
	}
	d.client = req.ProviderData.(providerConfig).Client
}

func (d *environmentVariablesDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "Lists the workspace's environment variables, by key.\n\n" +
			"Values are not included, so they stay out of this data source's state; use the `openstatus_environment_variable` data source to fetch one by key.",
		Attributes: map[string]schema.Attribute{
			"environment_variables": schema.ListNestedAttribute{
				Computed: true,
				NestedObject: schema.NestedAttributeObject{
					Attributes: map[string]schema.Attribute{
						"key":        schema.StringAttribute{Computed: true},
						"created_at": schema.StringAttribute{Computed: true},
						"updated_at": schema.StringAttribute{Computed: true},
					},
				},
			},
		},
	}
}

func (d *environmentVariablesDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var data environmentVariablesDataSourceModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &data)...)
	if resp.Diagnostics.HasError() {
		return
	}

	apiResp, err := d.client.EnvironmentVariable.ListEnvironmentVariables(ctx, connect.NewRequest(&environmentvariablev1.ListEnvironmentVariablesRequest{}))
	if err != nil {
		resp.Diagnostics.AddError("Error listing environment variables", err.Error())
		return
	}

	items := make([]attr.Value, 0, len(apiResp.Msg.GetEnvironmentVariables()))
	for _, v := range apiResp.Msg.GetEnvironmentVariables() {
		obj, diags := types.ObjectValue(environmentVariableSummaryObjTypes, map[string]attr.Value{
			"key":        types.StringValue(v.GetKey()),
			"created_at": types.StringValue(v.GetCreatedAt()),
			"updated_at": types.StringValue(v.GetUpdatedAt()),
		})
		resp.Diagnostics.Append(diags...)
		items = append(items, obj)
	}

	list, diags := types.ListValue(types.ObjectType{AttrTypes: environmentVariableSummaryObjTypes}, items)
	resp.Diagnostics.Append(diags...)
	data.EnvironmentVariables = list

	resp.Diagnostics.Append(resp.State.Set(ctx, &data)...)
}
