data "openstatus_environment_variable" "host" {
  key = "API_HOST"
}

output "api_host" {
  value     = data.openstatus_environment_variable.host.value
  sensitive = true
}
