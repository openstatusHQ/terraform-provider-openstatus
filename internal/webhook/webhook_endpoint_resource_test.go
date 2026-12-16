package webhook

import (
	"context"
	"slices"
	"testing"

	webhookv1 "buf.build/gen/go/openstatus/api/protocolbuffers/go/openstatus/webhook/v1"

	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

func TestNewUpdateRequest_DescriptionPresence(t *testing.T) {
	t.Run("sets description without clear_description and omits unchanged status", func(t *testing.T) {
		state := webhookEndpointModel{
			Status: types.StringValue("active"),
		}
		req := newUpdateRequest("wh_1", webhookEndpointModel{
			URL:         types.StringValue("https://example.com/hook"),
			Description: types.StringValue("Alerts"),
			Status:      types.StringValue("active"),
		}, state, []string{"incident.created", "monitor.updated"})

		if !req.Has_Description() || req.Get_Description() != "Alerts" {
			t.Errorf("description = %q (has=%v), want %q", req.Get_Description(), req.Has_Description(), "Alerts")
		}
		if req.HasClearDescription() {
			t.Errorf("clear_description must not be set when description is provided")
		}
		if req.HasStatus() {
			t.Errorf("status must not be sent when unchanged, got %v", req.GetStatus())
		}
		if !slices.Equal(req.GetEventTypes(), []string{"incident.created", "monitor.updated"}) {
			t.Errorf("event_types = %v", req.GetEventTypes())
		}
	})

	t.Run("sets clear_description when description is null and sends changed status", func(t *testing.T) {
		state := webhookEndpointModel{
			Status: types.StringValue("active"),
		}
		req := newUpdateRequest("wh_1", webhookEndpointModel{
			URL:         types.StringValue("https://example.com/hook"),
			Description: types.StringNull(),
			Status:      types.StringValue("disabled"),
		}, state, []string{"monitor.updated"})

		if req.Has_Description() {
			t.Errorf("description must not be set when clearing")
		}
		if !req.HasClearDescription() || !req.GetClearDescription() {
			t.Errorf("clear_description = %v (has=%v), want true", req.GetClearDescription(), req.HasClearDescription())
		}
		if !req.HasStatus() || req.GetStatus() != webhookv1.WebhookEndpointStatus_WEBHOOK_ENDPOINT_STATUS_DISABLED {
			t.Errorf("status = %v (has=%v), want DISABLED", req.GetStatus(), req.HasStatus())
		}
	})

	t.Run("sets clear_description when description is empty and preserves disabled status", func(t *testing.T) {
		state := webhookEndpointModel{
			Status: types.StringValue("disabled"),
		}
		req := newUpdateRequest("wh_1", webhookEndpointModel{
			URL:         types.StringValue("https://example.com/hook"),
			Description: types.StringValue(""),
			Status:      types.StringValue("disabled"),
		}, state, []string{"monitor.updated"})

		if req.Has_Description() {
			t.Errorf("description must not be set when empty")
		}
		if !req.HasClearDescription() || !req.GetClearDescription() {
			t.Errorf("clear_description = %v (has=%v), want true", req.GetClearDescription(), req.HasClearDescription())
		}
		if req.HasStatus() {
			t.Errorf("status must not be sent when still disabled, got %v", req.GetStatus())
		}
	})
}

func TestSortedEventTypes(t *testing.T) {
	ctx := context.Background()
	set, diags := types.SetValueFrom(ctx, types.StringType, []string{"status_report.created", "incident.created", "monitor.updated"})
	if diags.HasError() {
		t.Fatalf("unexpected diags: %v", diags)
	}

	got, diags := sortedEventTypes(ctx, set)
	if diags.HasError() {
		t.Fatalf("unexpected diags: %v", diags)
	}
	want := []string{"incident.created", "monitor.updated", "status_report.created"}
	if !slices.Equal(got, want) {
		t.Errorf("sortedEventTypes = %v, want %v", got, want)
	}
}

func TestWebhookEndpointAPIToModel(t *testing.T) {
	ctx := context.Background()

	t.Run("preserves secret when API omits it", func(t *testing.T) {
		ep := &webhookv1.WebhookEndpoint{}
		ep.SetId("wh_1")
		ep.SetUrl("https://example.com/hook")
		ep.SetEventTypes([]string{"incident.created"})
		ep.SetStatus(webhookv1.WebhookEndpointStatus_WEBHOOK_ENDPOINT_STATUS_ACTIVE)
		ep.SetCreatedAt("2026-01-01T00:00:00Z")
		ep.SetUpdatedAt("2026-01-02T00:00:00Z")

		data := webhookEndpointModel{
			Secret:      types.StringValue("whsec_keepme"),
			Description: types.StringNull(),
		}
		diags := webhookEndpointAPIToModel(ctx, ep, &data)
		if diags.HasError() {
			t.Fatalf("unexpected diags: %v", diags)
		}
		if data.Secret.ValueString() != "whsec_keepme" {
			t.Errorf("Secret = %q, want whsec_keepme", data.Secret.ValueString())
		}
		if !data.Description.IsNull() {
			t.Errorf("Description = %v, want null", data.Description)
		}
	})

	t.Run("preserves empty description when configured as empty string", func(t *testing.T) {
		ep := &webhookv1.WebhookEndpoint{}
		ep.SetId("wh_1")
		ep.SetUrl("https://example.com/hook")
		ep.SetEventTypes([]string{"incident.created"})
		ep.SetStatus(webhookv1.WebhookEndpointStatus_WEBHOOK_ENDPOINT_STATUS_ACTIVE)
		ep.SetCreatedAt("2026-01-01T00:00:00Z")
		ep.SetUpdatedAt("2026-01-02T00:00:00Z")

		data := webhookEndpointModel{
			Description: types.StringValue(""),
		}
		diags := webhookEndpointAPIToModel(ctx, ep, &data)
		if diags.HasError() {
			t.Fatalf("unexpected diags: %v", diags)
		}
		if data.Description.IsNull() || data.Description.ValueString() != "" {
			t.Errorf("Description = %v, want empty string", data.Description)
		}
	})

	t.Run("warns on unknown status enum", func(t *testing.T) {
		ep := &webhookv1.WebhookEndpoint{}
		ep.SetId("wh_1")
		ep.SetUrl("https://example.com/hook")
		ep.SetEventTypes([]string{"incident.created"})
		ep.SetStatus(webhookv1.WebhookEndpointStatus(99))
		ep.SetCreatedAt("2026-01-01T00:00:00Z")
		ep.SetUpdatedAt("2026-01-02T00:00:00Z")

		var data webhookEndpointModel
		diags := webhookEndpointAPIToModel(ctx, ep, &data)
		if diags.HasError() {
			t.Fatalf("unexpected error diags: %v", diags)
		}
		if diags.WarningsCount() != 1 {
			t.Errorf("WarningsCount = %d, want 1", diags.WarningsCount())
		}
	})
}

func TestHTTPSURLValidator(t *testing.T) {
	ctx := context.Background()
	v := httpsURLValidator{}

	for _, raw := range []string{
		"https://example.com/hook",
		"https://api.example.com:8443/webhooks/openstatus?v=1",
	} {
		var resp validator.StringResponse
		v.ValidateString(ctx, validator.StringRequest{
			Path:        path.Root("url"),
			ConfigValue: types.StringValue(raw),
		}, &resp)
		if resp.Diagnostics.HasError() {
			t.Errorf("expected %q to be valid, got: %v", raw, resp.Diagnostics)
		}
	}

	for _, raw := range []string{
		"http://example.com/hook",
		"HTTPS://example.com/hook",
		"not-a-url",
		"https://",
		"https://:443/hook",
		"https://example.com/with space",
	} {
		var resp validator.StringResponse
		v.ValidateString(ctx, validator.StringRequest{
			Path:        path.Root("url"),
			ConfigValue: types.StringValue(raw),
		}, &resp)
		if !resp.Diagnostics.HasError() {
			t.Errorf("expected %q to fail validation", raw)
		}
	}
}

func TestEnumMapsCoverEveryGeneratedValue(t *testing.T) {
	for raw := range webhookv1.WebhookEndpointStatus_name {
		if raw == 0 {
			continue
		}
		v := webhookv1.WebhookEndpointStatus(raw)
		tf, ok := statusFromProto(v)
		if !ok {
			t.Errorf("statusFromProto missing generated enum %v", v)
			continue
		}
		if back := statusToProto(tf); back != v {
			t.Errorf("status round-trip %v -> %q -> %v", v, tf, back)
		}
	}

	for raw := range webhookv1.WebhookEndpointDisabledReason_name {
		if raw == 0 {
			continue
		}
		v := webhookv1.WebhookEndpointDisabledReason(raw)
		if _, ok := disabledReasonFromProto(v); !ok {
			t.Errorf("disabledReasonFromProto missing generated enum %v", v)
		}
	}
}
