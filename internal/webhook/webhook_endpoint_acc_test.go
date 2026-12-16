package webhook_test

import (
	"regexp"
	"testing"

	"terraform-provider-openstatus/internal/testutil"

	webhookv1 "buf.build/gen/go/openstatus/api/protocolbuffers/go/openstatus/webhook/v1"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
)

func TestAccWebhookEndpoint(t *testing.T) {
	server, fake := testutil.NewServer(t)
	cfg := testutil.ProviderConfig(server)
	var createdID string
	var createdSecret string

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testutil.ProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: cfg + `
resource "openstatus_webhook_endpoint" "alerts" {
  url         = "https://api.example.com/webhooks/openstatus"
  description = "Incident and monitor alerts"
  event_types = ["incident.created", "monitor.updated"]
}
`,
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttrSet("openstatus_webhook_endpoint.alerts", "id"),
					resource.TestCheckResourceAttr("openstatus_webhook_endpoint.alerts", "url", "https://api.example.com/webhooks/openstatus"),
					resource.TestCheckResourceAttr("openstatus_webhook_endpoint.alerts", "description", "Incident and monitor alerts"),
					resource.TestCheckResourceAttr("openstatus_webhook_endpoint.alerts", "status", "active"),
					resource.TestCheckResourceAttr("openstatus_webhook_endpoint.alerts", "event_types.#", "2"),
					resource.TestCheckTypeSetElemAttr("openstatus_webhook_endpoint.alerts", "event_types.*", "incident.created"),
					resource.TestCheckTypeSetElemAttr("openstatus_webhook_endpoint.alerts", "event_types.*", "monitor.updated"),
					resource.TestMatchResourceAttr("openstatus_webhook_endpoint.alerts", "secret", regexp.MustCompile(`^whsec_`)),
					func(s *terraform.State) error {
						rs := s.RootModule().Resources["openstatus_webhook_endpoint.alerts"]
						createdID = rs.Primary.ID
						createdSecret = rs.Primary.Attributes["secret"]
						return nil
					},
				),
			},
			{
				// Update URL, event_types, disable endpoint, and clear description.
				Config: cfg + `
resource "openstatus_webhook_endpoint" "alerts" {
  url         = "https://api.example.com/webhooks/v2"
  event_types = ["status_report.created"]
  status      = "disabled"
}
`,
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("openstatus_webhook_endpoint.alerts", "url", "https://api.example.com/webhooks/v2"),
					resource.TestCheckNoResourceAttr("openstatus_webhook_endpoint.alerts", "description"),
					resource.TestCheckResourceAttr("openstatus_webhook_endpoint.alerts", "status", "disabled"),
					resource.TestCheckResourceAttr("openstatus_webhook_endpoint.alerts", "event_types.#", "1"),
					resource.TestCheckTypeSetElemAttr("openstatus_webhook_endpoint.alerts", "event_types.*", "status_report.created"),
					func(s *terraform.State) error {
						rs := s.RootModule().Resources["openstatus_webhook_endpoint.alerts"]
						if rs.Primary.Attributes["secret"] != createdSecret {
							t.Errorf("secret changed across update: got %q, want %q", rs.Primary.Attributes["secret"], createdSecret)
						}
						ep := fake.WebhookEndpoint(createdID)
						if ep == nil {
							t.Fatalf("endpoint %q missing from fake", createdID)
						}
						if ep.HasDescription() {
							t.Errorf("expected description to be cleared on server, got %q", ep.GetDescription())
						}
						if ep.GetStatus() != webhookv1.WebhookEndpointStatus_WEBHOOK_ENDPOINT_STATUS_DISABLED {
							t.Errorf("server status = %v, want DISABLED", ep.GetStatus())
						}
						return nil
					},
				),
			},
			{
				// Re-enable the endpoint.
				Config: cfg + `
resource "openstatus_webhook_endpoint" "alerts" {
  url         = "https://api.example.com/webhooks/v2"
  event_types = ["status_report.created"]
  status      = "active"
}
`,
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("openstatus_webhook_endpoint.alerts", "status", "active"),
				),
			},
			{
				ResourceName:      "openstatus_webhook_endpoint.alerts",
				ImportState:       true,
				ImportStateVerify: true,
			},
		},
	})
}

func TestAccWebhookEndpoint_CreateDisabled(t *testing.T) {
	server, _ := testutil.NewServer(t)
	cfg := testutil.ProviderConfig(server)

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testutil.ProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: cfg + `
resource "openstatus_webhook_endpoint" "paused" {
  url         = "https://api.example.com/webhooks/paused"
  event_types = ["monitor.created"]
  status      = "disabled"
}
`,
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("openstatus_webhook_endpoint.paused", "status", "disabled"),
					resource.TestMatchResourceAttr("openstatus_webhook_endpoint.paused", "secret", regexp.MustCompile(`^whsec_`)),
				),
			},
		},
	})
}

func TestAccWebhookEndpoint_DataSourcesAndOutOfBandChanges(t *testing.T) {
	server, fake := testutil.NewServer(t)
	cfg := testutil.ProviderConfig(server)
	config := cfg + `
resource "openstatus_webhook_endpoint" "alerts" {
  url         = "https://api.example.com/webhooks/openstatus"
  description = "Primary hook"
  event_types = ["incident.created"]
  status      = "active"
}

data "openstatus_webhook_endpoint" "alerts" {
  id = openstatus_webhook_endpoint.alerts.id
}

data "openstatus_webhook_endpoints" "all" {
  depends_on = [openstatus_webhook_endpoint.alerts]
}
`

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testutil.ProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: config,
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttrPair("data.openstatus_webhook_endpoint.alerts", "id", "openstatus_webhook_endpoint.alerts", "id"),
					resource.TestCheckResourceAttrPair("data.openstatus_webhook_endpoint.alerts", "secret", "openstatus_webhook_endpoint.alerts", "secret"),
					resource.TestCheckResourceAttr("data.openstatus_webhook_endpoint.alerts", "status", "active"),
					resource.TestCheckNoResourceAttr("data.openstatus_webhook_endpoint.alerts", "disabled_reason"),
					resource.TestCheckNoResourceAttr("data.openstatus_webhook_endpoint.alerts", "previous_secret"),
					resource.TestCheckResourceAttr("data.openstatus_webhook_endpoints.all", "endpoints.#", "1"),
					resource.TestCheckResourceAttr("data.openstatus_webhook_endpoints.all", "endpoints.0.url", "https://api.example.com/webhooks/openstatus"),
					resource.TestCheckResourceAttr("data.openstatus_webhook_endpoints.all", "endpoints.0.description", "Primary hook"),
					resource.TestCheckResourceAttr("data.openstatus_webhook_endpoints.all", "endpoints.0.status", "active"),
				),
			},
			{
				// Simulate an out-of-band auto-disable due to 24h failures and a secret rotation.
				PreConfig: func() {
					fake.RotateWebhookEndpointSecret("wh_1", "whsec_rotated", "2026-01-03T00:00:00Z")
					fake.DisableWebhookEndpoint("wh_1", webhookv1.WebhookEndpointDisabledReason_WEBHOOK_ENDPOINT_DISABLED_REASON_FAILING, "2026-01-02T12:00:00Z")
				},
				Config: config,
				Check: resource.ComposeAggregateTestCheckFunc(
					// The resource brings status back to active on apply.
					resource.TestCheckResourceAttr("openstatus_webhook_endpoint.alerts", "status", "active"),
					resource.TestCheckResourceAttr("openstatus_webhook_endpoint.alerts", "secret", "whsec_rotated"),
					resource.TestCheckResourceAttr("data.openstatus_webhook_endpoint.alerts", "secret", "whsec_rotated"),
					resource.TestCheckResourceAttr("data.openstatus_webhook_endpoint.alerts", "previous_secret", "whsec_secret-wh_1"),
					resource.TestCheckResourceAttr("data.openstatus_webhook_endpoint.alerts", "previous_secret_expires_at", "2026-01-03T00:00:00Z"),
					resource.TestCheckNoResourceAttr("data.openstatus_webhook_endpoint.alerts", "disabled_reason"),
				),
			},
			{
				// Verify disabled_reason and disabled_at are surfaced when disabled.
				PreConfig: func() {
					fake.DisableWebhookEndpoint("wh_1", webhookv1.WebhookEndpointDisabledReason_WEBHOOK_ENDPOINT_DISABLED_REASON_FAILING, "2026-01-04T00:00:00Z")
				},
				Config: cfg + `
resource "openstatus_webhook_endpoint" "alerts" {
  url         = "https://api.example.com/webhooks/openstatus"
  description = "Primary hook"
  event_types = ["incident.created"]
  status      = "disabled"
}

data "openstatus_webhook_endpoint" "alerts" {
  id = openstatus_webhook_endpoint.alerts.id
}
`,
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("data.openstatus_webhook_endpoint.alerts", "status", "disabled"),
					resource.TestCheckResourceAttr("data.openstatus_webhook_endpoint.alerts", "disabled_reason", "failing"),
					resource.TestCheckResourceAttr("data.openstatus_webhook_endpoint.alerts", "disabled_at", "2026-01-04T00:00:00Z"),
				),
			},
			{
				// Editing description while still disabled must not overwrite disabled_reason/disabled_at.
				Config: cfg + `
resource "openstatus_webhook_endpoint" "alerts" {
  url         = "https://api.example.com/webhooks/openstatus"
  description = "Primary hook (acknowledged)"
  event_types = ["incident.created"]
  status      = "disabled"
}

data "openstatus_webhook_endpoint" "alerts" {
  id = openstatus_webhook_endpoint.alerts.id
}
`,
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("openstatus_webhook_endpoint.alerts", "description", "Primary hook (acknowledged)"),
					resource.TestCheckResourceAttr("data.openstatus_webhook_endpoint.alerts", "status", "disabled"),
					resource.TestCheckResourceAttr("data.openstatus_webhook_endpoint.alerts", "disabled_reason", "failing"),
					resource.TestCheckResourceAttr("data.openstatus_webhook_endpoint.alerts", "disabled_at", "2026-01-04T00:00:00Z"),
				),
			},
		},
	})
}

func TestAccWebhookEndpoint_OutOfBandDeleteRecreates(t *testing.T) {
	server, fake := testutil.NewServer(t)
	cfg := testutil.ProviderConfig(server)
	config := cfg + `
resource "openstatus_webhook_endpoint" "alerts" {
  url         = "https://api.example.com/webhooks/recreate"
  event_types = ["incident.created"]
}
`
	var firstID string

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testutil.ProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: config,
				Check: func(s *terraform.State) error {
					firstID = s.RootModule().Resources["openstatus_webhook_endpoint.alerts"].Primary.ID
					return nil
				},
			},
			{
				PreConfig: func() {
					fake.RemoveWebhookEndpoint(firstID)
				},
				Config: config,
				Check: resource.ComposeAggregateTestCheckFunc(
					func(s *terraform.State) error {
						newID := s.RootModule().Resources["openstatus_webhook_endpoint.alerts"].Primary.ID
						if newID == "" || newID == firstID {
							t.Errorf("expected recreated endpoint to get a new ID, got %q (previous %q)", newID, firstID)
						}
						return nil
					},
					resource.TestMatchResourceAttr("openstatus_webhook_endpoint.alerts", "secret", regexp.MustCompile(`^whsec_`)),
				),
			},
		},
	})
}

func TestAccWebhookEndpoint_MultipleAndEmptyDescription(t *testing.T) {
	server, fake := testutil.NewServer(t)
	cfg := testutil.ProviderConfig(server)

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testutil.ProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: cfg + `
resource "openstatus_webhook_endpoint" "first" {
  url         = "https://api.example.com/webhooks/first"
  description = ""
  event_types = ["incident.created"]
}

resource "openstatus_webhook_endpoint" "second" {
  depends_on  = [openstatus_webhook_endpoint.first]
  url         = "https://api.example.com/webhooks/second"
  description = "Second endpoint"
  event_types = ["monitor.updated"]
  status      = "disabled"
}

data "openstatus_webhook_endpoints" "all" {
  depends_on = [
    openstatus_webhook_endpoint.first,
    openstatus_webhook_endpoint.second,
  ]
}
`,
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("openstatus_webhook_endpoint.first", "description", ""),
					resource.TestCheckResourceAttr("data.openstatus_webhook_endpoints.all", "endpoints.#", "2"),
					resource.TestCheckResourceAttr("data.openstatus_webhook_endpoints.all", "endpoints.0.url", "https://api.example.com/webhooks/first"),
					resource.TestCheckResourceAttr("data.openstatus_webhook_endpoints.all", "endpoints.0.status", "active"),
					resource.TestCheckNoResourceAttr("data.openstatus_webhook_endpoints.all", "endpoints.0.disabled_reason"),
					resource.TestCheckResourceAttr("data.openstatus_webhook_endpoints.all", "endpoints.1.url", "https://api.example.com/webhooks/second"),
					resource.TestCheckResourceAttr("data.openstatus_webhook_endpoints.all", "endpoints.1.status", "disabled"),
					resource.TestCheckResourceAttr("data.openstatus_webhook_endpoints.all", "endpoints.1.disabled_reason", "manual"),
					resource.TestCheckResourceAttrSet("data.openstatus_webhook_endpoints.all", "endpoints.1.disabled_at"),
					func(_ *terraform.State) error {
						if ep := fake.WebhookEndpoint("wh_1"); ep == nil || ep.HasDescription() {
							t.Errorf("expected empty description not to be stored on server")
						}
						return nil
					},
				),
			},
			{
				// Updating another field while description = "" stays consistent.
				Config: cfg + `
resource "openstatus_webhook_endpoint" "first" {
  url         = "https://api.example.com/webhooks/first-v2"
  description = ""
  event_types = ["incident.created"]
}
`,
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("openstatus_webhook_endpoint.first", "url", "https://api.example.com/webhooks/first-v2"),
					resource.TestCheckResourceAttr("openstatus_webhook_endpoint.first", "description", ""),
				),
			},
		},
	})
}

func TestAccWebhookEndpoint_Validation(t *testing.T) {
	server, _ := testutil.NewServer(t)
	cfg := testutil.ProviderConfig(server)

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testutil.ProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: cfg + `
resource "openstatus_webhook_endpoint" "bad_url" {
  url         = "http://api.example.com/hook"
  event_types = ["incident.created"]
}
`,
				ExpectError: regexp.MustCompile(`Invalid HTTPS URL`),
			},
			{
				Config: cfg + `
resource "openstatus_webhook_endpoint" "bad_event" {
  url         = "https://api.example.com/hook"
  event_types = ["webhook.test"]
}
`,
				ExpectError: regexp.MustCompile(`webhook\.test`),
			},
			{
				Config: cfg + `
resource "openstatus_webhook_endpoint" "empty_events" {
  url         = "https://api.example.com/hook"
  event_types = []
}
`,
				ExpectError: regexp.MustCompile(`event_types`),
			},
		},
	})
}
