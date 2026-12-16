// Package webhook manages OpenStatus webhook endpoints: HTTPS URLs that
// receive Standard Webhooks signed workspace events.
package webhook

import (
	"context"
	"fmt"
	"net/url"
	"sort"
	"strings"

	"terraform-provider-openstatus/internal/client"

	webhookv1 "buf.build/gen/go/openstatus/api/protocolbuffers/go/openstatus/webhook/v1"

	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

type providerConfig = client.ProviderConfig

// Limits mirror openstatus/webhook/v1/service.proto so mistakes fail at plan
// time instead of halfway through an apply.
const (
	maxURLChars         = 2048
	maxDescriptionChars = 256
	minEventTypes       = 1
	maxEventTypes       = 50
	maxEventTypeChars   = 64
)

// httpsURLValidator requires an HTTPS URL with a non-empty host.
type httpsURLValidator struct{}

func (v httpsURLValidator) Description(_ context.Context) string {
	return "value must be an HTTPS URL"
}

func (v httpsURLValidator) MarkdownDescription(ctx context.Context) string {
	return v.Description(ctx)
}

func (v httpsURLValidator) ValidateString(_ context.Context, req validator.StringRequest, resp *validator.StringResponse) {
	if req.ConfigValue.IsNull() || req.ConfigValue.IsUnknown() {
		return
	}
	raw := req.ConfigValue.ValueString()
	u, err := url.Parse(raw)
	if !strings.HasPrefix(raw, "https://") || strings.ContainsAny(raw, " \t\r\n") || err != nil || u.Scheme != "https" || u.Hostname() == "" {
		resp.Diagnostics.AddAttributeError(
			req.Path,
			"Invalid HTTPS URL",
			fmt.Sprintf("Expected an HTTPS URL with a valid host, got %q.", raw),
		)
	}
}

func statusToProto(tf string) webhookv1.WebhookEndpointStatus {
	switch tf {
	case "active":
		return webhookv1.WebhookEndpointStatus_WEBHOOK_ENDPOINT_STATUS_ACTIVE
	case "disabled":
		return webhookv1.WebhookEndpointStatus_WEBHOOK_ENDPOINT_STATUS_DISABLED
	}
	return webhookv1.WebhookEndpointStatus_WEBHOOK_ENDPOINT_STATUS_UNSPECIFIED
}

func statusFromProto(proto webhookv1.WebhookEndpointStatus) (string, bool) {
	switch proto {
	case webhookv1.WebhookEndpointStatus_WEBHOOK_ENDPOINT_STATUS_ACTIVE:
		return "active", true
	case webhookv1.WebhookEndpointStatus_WEBHOOK_ENDPOINT_STATUS_DISABLED:
		return "disabled", true
	}
	return "", false
}

func disabledReasonFromProto(proto webhookv1.WebhookEndpointDisabledReason) (string, bool) {
	switch proto {
	case webhookv1.WebhookEndpointDisabledReason_WEBHOOK_ENDPOINT_DISABLED_REASON_MANUAL:
		return "manual", true
	case webhookv1.WebhookEndpointDisabledReason_WEBHOOK_ENDPOINT_DISABLED_REASON_FAILING:
		return "failing", true
	case webhookv1.WebhookEndpointDisabledReason_WEBHOOK_ENDPOINT_DISABLED_REASON_GONE:
		return "gone", true
	}
	return "", false
}

func optionalString(present bool, v string) types.String {
	if !present || v == "" {
		return types.StringNull()
	}
	return types.StringValue(v)
}

func sortedEventTypes(ctx context.Context, s types.Set) ([]string, diag.Diagnostics) {
	if s.IsNull() || s.IsUnknown() {
		return nil, nil
	}
	var out []string
	diags := s.ElementsAs(ctx, &out, false)
	if diags.HasError() {
		return nil, diags
	}
	sort.Strings(out)
	return out, diags
}
