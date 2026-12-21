# Terraform Provider OpenStatus

Terraform provider for managing [OpenStatus](https://openstatus.dev) resources: monitors, notifications, status pages, private locations, playbooks, webhook endpoints, and environment variables.

## Usage

```hcl
terraform {
  required_providers {
    openstatus = {
      source = "openstatusHQ/openstatus"
    }
  }
}

provider "openstatus" {
  # Set via OPENSTATUS_API_TOKEN environment variable or:
  # api_token = "your-token"
}

resource "openstatus_http_monitor" "api" {
  name        = "API Health"
  url         = "https://api.example.com/health"
  periodicity = "5m"
  active      = true

  status_code_assertions {
    target     = 200
    comparator = "eq"
  }
}
```

## Documentation

Full documentation is available on the [Terraform Registry](https://registry.terraform.io/providers/openstatusHQ/openstatus/latest/docs).

## Resources

- `openstatus_http_monitor` — HTTP monitors with assertions
- `openstatus_tcp_monitor` — TCP connection monitors
- `openstatus_dns_monitor` — DNS record monitors
- `openstatus_icmp_monitor` — ICMP ping monitors
- `openstatus_grpc_monitor` — gRPC health check monitors
- `openstatus_heartbeat_monitor` — Heartbeat monitors for cron jobs and other scheduled work
- `openstatus_notification` — Notification channels (Slack, Discord, PagerDuty, email, webhook, etc.)
- `openstatus_status_page` — Status pages (title, slug, description, homepage_url, contact_url, icon, custom_domain, access_type, password, auth_email_domains)
- `openstatus_status_page_component` — Status page components (monitor or static, with order and group_order)
- `openstatus_status_page_component_group` — Component groups
- `openstatus_private_location` — Private locations (self-hosted checker agents) and the monitors they run
- `openstatus_playbook` — Playbooks the OpenStatus agent follows for incidents, status page updates, maintenance and postmortems (with `{{variables}}`)
- `openstatus_webhook_endpoint` — Webhook endpoints that receive Standard Webhooks signed workspace events
- `openstatus_environment_variable` — Workspace environment variables that monitors reference as `{{KEY}}` in their URL, headers and body

## Data Sources

- `openstatus_monitor` — Look up a monitor by ID
- `openstatus_monitors` — List all monitors
- `openstatus_status_page` — Look up a status page by ID (all fields including homepage_url, contact_url, icon, custom_domain, access_type, theme)
- `openstatus_notification` — Look up a notification by ID
- `openstatus_private_location` — Look up a private location by ID, including its agent token and status
- `openstatus_private_locations` — List private locations
- `openstatus_playbook` — Look up a playbook by slug, including its content
- `openstatus_playbooks` — List the workspace's playbooks
- `openstatus_webhook_endpoint` — Look up a webhook endpoint by ID, including its signing secret and disable/rotation metadata
- `openstatus_webhook_endpoints` — List the workspace's webhook endpoints
- `openstatus_environment_variable` — Look up an environment variable by key, including its value
- `openstatus_environment_variables` — List the workspace's environment variable keys

## Development

```sh
just build      # build the provider
just test       # run unit tests
just testacc    # run acceptance tests against an in-memory fake API (needs the Terraform CLI)
just install    # install to local plugin directory
just lint       # run golangci-lint
```
