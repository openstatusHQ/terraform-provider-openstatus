# The agent looks for incident-response, status-page, maintenance-windows and
# postmortem by slug. If the workspace already has a playbook under the slug,
# import it first (see below) so its content isn't overwritten.
resource "openstatus_playbook" "incident_response" {
  slug        = "incident-response"
  title       = "Incident response"
  description = "How we run an incident: severities, roles, update cadence."
  content     = <<-EOT
    # Incident response

    - SEV1: customer-facing outage. Page {{oncall}} immediately.
    - SEV2: degraded service. Post in {{incident_channel}} within 15 minutes.
    - Update the status page every 30 minutes until resolved.
  EOT

  variables = {
    oncall           = "@sre-oncall"
    incident_channel = "#incidents"
  }
}

# Any other slug works the same way. The agent reads the description to decide
# when to open the playbook.
resource "openstatus_playbook" "vendor_outages" {
  slug        = "vendor-outages"
  title       = "Vendor outages"
  description = "What to do when a third-party provider (payments, email, CDN) is down."
  content     = file("${path.module}/playbooks/vendor-outages.md")
}

# Keep the markdown in its own file and load it with file(). Terraform compares
# the file's contents with the state, so the playbook is only updated when the
# file (or a variable) changes. templatefile() isn't needed: OpenStatus fills
# in {{name}} placeholders from `variables`, and templatefile() would treat any
# ${...} or %{...} in the markdown as Terraform template syntax.
resource "openstatus_playbook" "postmortem" {
  slug        = "postmortem"
  title       = "Postmortem"
  description = "The sections of our postmortems and what goes in each."
  content     = file("${path.module}/playbooks/postmortem.md")

  variables = {
    review_channel = "#postmortems"
  }
}
