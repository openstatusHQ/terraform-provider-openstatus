data "openstatus_webhook_endpoint" "alerts" {
  id = "wh_123"
}

output "webhook_status" {
  value = data.openstatus_webhook_endpoint.alerts.status
}
