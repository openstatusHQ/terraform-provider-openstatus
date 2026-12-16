package webhook

import (
	"context"
	"fmt"

	"terraform-provider-openstatus/internal/client"

	webhookv1 "buf.build/gen/go/openstatus/api/protocolbuffers/go/openstatus/webhook/v1"

	"connectrpc.com/connect"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

var (
	_ datasource.DataSource              = (*webhookEndpointDataSource)(nil)
	_ datasource.DataSourceWithConfigure = (*webhookEndpointDataSource)(nil)
)

func NewWebhookEndpointDataSource() datasource.DataSource {
	return &webhookEndpointDataSource{}
}

type webhookEndpointDataSource struct {
	client *client.Client
}

type webhookEndpointDataSourceModel struct {
	ID                      types.String `tfsdk:"id"`
	URL                     types.String `tfsdk:"url"`
	Description             types.String `tfsdk:"description"`
	EventTypes              types.Set    `tfsdk:"event_types"`
	Status                  types.String `tfsdk:"status"`
	DisabledReason          types.String `tfsdk:"disabled_reason"`
	DisabledAt              types.String `tfsdk:"disabled_at"`
	Secret                  types.String `tfsdk:"secret"`
	PreviousSecret          types.String `tfsdk:"previous_secret"`
	PreviousSecretExpiresAt types.String `tfsdk:"previous_secret_expires_at"`
	CreatedAt               types.String `tfsdk:"created_at"`
	UpdatedAt               types.String `tfsdk:"updated_at"`
}

func (d *webhookEndpointDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_webhook_endpoint"
}

func (d *webhookEndpointDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, _ *datasource.ConfigureResponse) {
	if req.ProviderData == nil {
		return
	}
	d.client = req.ProviderData.(providerConfig).Client
}

func (d *webhookEndpointDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "Fetches a single webhook endpoint by ID, including its signing secret. Requires the `notifications:write` permission on your API token.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Required:            true,
				MarkdownDescription: "ID of the webhook endpoint.",
			},
			"url":         schema.StringAttribute{Computed: true},
			"description": schema.StringAttribute{Computed: true},
			"event_types": schema.SetAttribute{
				Computed:    true,
				ElementType: types.StringType,
			},
			"status": schema.StringAttribute{
				Computed:            true,
				MarkdownDescription: "Whether the endpoint receives deliveries: `active` or `disabled`.",
			},
			"disabled_reason": schema.StringAttribute{
				Computed:            true,
				MarkdownDescription: "Why the endpoint is disabled (`manual`, `failing`, or `gone`). Null while active.",
			},
			"disabled_at": schema.StringAttribute{
				Computed:            true,
				MarkdownDescription: "Timestamp when the endpoint was disabled (RFC 3339). Null while active.",
			},
			"secret": schema.StringAttribute{
				Computed:            true,
				Sensitive:           true,
				MarkdownDescription: "Signing secret (`whsec_` prefix). Treat it as a secret.",
			},
			"previous_secret": schema.StringAttribute{
				Computed:            true,
				Sensitive:           true,
				MarkdownDescription: "Signing secret before the last rotation, set once the endpoint has been rotated.",
			},
			"previous_secret_expires_at": schema.StringAttribute{
				Computed:            true,
				MarkdownDescription: "Timestamp when `previous_secret` stops signing (RFC 3339). Null if never rotated.",
			},
			"created_at": schema.StringAttribute{Computed: true},
			"updated_at": schema.StringAttribute{Computed: true},
		},
	}
}

func (d *webhookEndpointDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var data webhookEndpointDataSourceModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &data)...)
	if resp.Diagnostics.HasError() {
		return
	}

	getReq := &webhookv1.GetWebhookEndpointRequest{}
	getReq.SetId(data.ID.ValueString())

	apiResp, err := d.client.Webhook.GetWebhookEndpoint(ctx, connect.NewRequest(getReq))
	if err != nil {
		resp.Diagnostics.AddError("Error reading webhook endpoint", err.Error())
		return
	}

	api := apiResp.Msg.GetEndpoint()
	if api == nil {
		resp.Diagnostics.AddError("Webhook endpoint not found", "No webhook endpoint returned for ID: "+data.ID.ValueString())
		return
	}
	data.ID = types.StringValue(api.GetId())
	data.URL = types.StringValue(api.GetUrl())
	data.Description = optionalString(api.HasDescription(), api.GetDescription())

	if v, ok := statusFromProto(api.GetStatus()); ok {
		data.Status = types.StringValue(v)
	} else if api.GetStatus() != webhookv1.WebhookEndpointStatus_WEBHOOK_ENDPOINT_STATUS_UNSPECIFIED {
		resp.Diagnostics.AddWarning(
			"Unknown webhook endpoint status",
			fmt.Sprintf("OpenStatus returned status %q which this provider version does not recognize.", api.GetStatus()),
		)
		data.Status = types.StringNull()
	} else {
		data.Status = types.StringNull()
	}

	if api.HasDisabledReason() && api.GetDisabledReason() != webhookv1.WebhookEndpointDisabledReason_WEBHOOK_ENDPOINT_DISABLED_REASON_UNSPECIFIED {
		if reason, ok := disabledReasonFromProto(api.GetDisabledReason()); ok {
			data.DisabledReason = types.StringValue(reason)
		} else {
			resp.Diagnostics.AddWarning(
				"Unknown webhook endpoint disabled reason",
				fmt.Sprintf("OpenStatus returned disabled_reason %q which this provider version does not recognize.", api.GetDisabledReason()),
			)
			data.DisabledReason = types.StringNull()
		}
	} else {
		data.DisabledReason = types.StringNull()
	}

	data.DisabledAt = optionalString(api.HasDisabledAt(), api.GetDisabledAt())
	data.Secret = optionalString(api.HasSecret(), api.GetSecret())
	data.PreviousSecret = optionalString(api.HasPreviousSecret(), api.GetPreviousSecret())
	data.PreviousSecretExpiresAt = optionalString(api.HasPreviousSecretExpiresAt(), api.GetPreviousSecretExpiresAt())
	data.CreatedAt = types.StringValue(api.GetCreatedAt())
	data.UpdatedAt = types.StringValue(api.GetUpdatedAt())

	eventTypesSet, diags := types.SetValueFrom(ctx, types.StringType, api.GetEventTypes())
	resp.Diagnostics.Append(diags...)
	data.EventTypes = eventTypesSet

	resp.Diagnostics.Append(resp.State.Set(ctx, &data)...)
}
