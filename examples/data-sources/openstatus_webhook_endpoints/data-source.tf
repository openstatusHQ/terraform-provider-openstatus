data "openstatus_webhook_endpoints" "all" {}

output "webhook_endpoint_urls" {
  value = [for ep in data.openstatus_webhook_endpoints.all.endpoints : ep.url]
}
