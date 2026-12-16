package webhook

import (
	"context"
	"fmt"

	"terraform-provider-openstatus/internal/client"

	webhookv1 "buf.build/gen/go/openstatus/api/protocolbuffers/go/openstatus/webhook/v1"

	"connectrpc.com/connect"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

var (
	_ datasource.DataSource              = (*webhookEndpointsDataSource)(nil)
	_ datasource.DataSourceWithConfigure = (*webhookEndpointsDataSource)(nil)
)

func NewWebhookEndpointsDataSource() datasource.DataSource {
	return &webhookEndpointsDataSource{}
}

type webhookEndpointsDataSource struct {
	client *client.Client
}

type webhookEndpointsDataSourceModel struct {
	Endpoints types.List `tfsdk:"endpoints"`
}

var webhookEndpointSummaryObjTypes = map[string]attr.Type{
	"id":              types.StringType,
	"url":             types.StringType,
	"description":     types.StringType,
	"event_types":     types.SetType{ElemType: types.StringType},
	"status":          types.StringType,
	"disabled_reason": types.StringType,
	"disabled_at":     types.StringType,
	"created_at":      types.StringType,
	"updated_at":      types.StringType,
}

func (d *webhookEndpointsDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_webhook_endpoints"
}

func (d *webhookEndpointsDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, _ *datasource.ConfigureResponse) {
	if req.ProviderData == nil {
		return
	}
	d.client = req.ProviderData.(providerConfig).Client
}

func (d *webhookEndpointsDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "Lists webhook endpoints registered in the workspace, oldest first.\n\n" +
			"Signing secrets are not included; use the `openstatus_webhook_endpoint` data source to fetch one by ID.",
		Attributes: map[string]schema.Attribute{
			"endpoints": schema.ListNestedAttribute{
				Computed: true,
				NestedObject: schema.NestedAttributeObject{
					Attributes: map[string]schema.Attribute{
						"id":          schema.StringAttribute{Computed: true},
						"url":         schema.StringAttribute{Computed: true},
						"description": schema.StringAttribute{Computed: true},
						"event_types": schema.SetAttribute{
							Computed:    true,
							ElementType: types.StringType,
						},
						"status":          schema.StringAttribute{Computed: true},
						"disabled_reason": schema.StringAttribute{Computed: true},
						"disabled_at":     schema.StringAttribute{Computed: true},
						"created_at":      schema.StringAttribute{Computed: true},
						"updated_at":      schema.StringAttribute{Computed: true},
					},
				},
			},
		},
	}
}

func (d *webhookEndpointsDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var data webhookEndpointsDataSourceModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &data)...)
	if resp.Diagnostics.HasError() {
		return
	}

	apiResp, err := d.client.Webhook.ListWebhookEndpoints(ctx, connect.NewRequest(&webhookv1.ListWebhookEndpointsRequest{}))
	if err != nil {
		resp.Diagnostics.AddError("Error listing webhook endpoints", err.Error())
		return
	}

	items := make([]attr.Value, 0, len(apiResp.Msg.GetEndpoints()))
	for _, ep := range apiResp.Msg.GetEndpoints() {
		eventTypesSet, diags := types.SetValueFrom(ctx, types.StringType, ep.GetEventTypes())
		resp.Diagnostics.Append(diags...)

		statusVal := types.StringNull()
		if v, ok := statusFromProto(ep.GetStatus()); ok {
			statusVal = types.StringValue(v)
		} else if ep.GetStatus() != webhookv1.WebhookEndpointStatus_WEBHOOK_ENDPOINT_STATUS_UNSPECIFIED {
			resp.Diagnostics.AddWarning(
				"Unknown webhook endpoint status",
				fmt.Sprintf("OpenStatus returned status %q which this provider version does not recognize.", ep.GetStatus()),
			)
		}

		disabledReasonVal := types.StringNull()
		if ep.HasDisabledReason() && ep.GetDisabledReason() != webhookv1.WebhookEndpointDisabledReason_WEBHOOK_ENDPOINT_DISABLED_REASON_UNSPECIFIED {
			if reason, ok := disabledReasonFromProto(ep.GetDisabledReason()); ok {
				disabledReasonVal = types.StringValue(reason)
			} else {
				resp.Diagnostics.AddWarning(
					"Unknown webhook endpoint disabled reason",
					fmt.Sprintf("OpenStatus returned disabled_reason %q which this provider version does not recognize.", ep.GetDisabledReason()),
				)
			}
		}

		obj, diags := types.ObjectValue(webhookEndpointSummaryObjTypes, map[string]attr.Value{
			"id":              types.StringValue(ep.GetId()),
			"url":             types.StringValue(ep.GetUrl()),
			"description":     optionalString(ep.HasDescription(), ep.GetDescription()),
			"event_types":     eventTypesSet,
			"status":          statusVal,
			"disabled_reason": disabledReasonVal,
			"disabled_at":     optionalString(ep.HasDisabledAt(), ep.GetDisabledAt()),
			"created_at":      types.StringValue(ep.GetCreatedAt()),
			"updated_at":      types.StringValue(ep.GetUpdatedAt()),
		})
		resp.Diagnostics.Append(diags...)
		items = append(items, obj)
	}

	list, diags := types.ListValue(types.ObjectType{AttrTypes: webhookEndpointSummaryObjTypes}, items)
	resp.Diagnostics.Append(diags...)
	data.Endpoints = list

	resp.Diagnostics.Append(resp.State.Set(ctx, &data)...)
}
