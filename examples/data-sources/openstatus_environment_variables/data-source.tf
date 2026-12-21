data "openstatus_environment_variables" "all" {}

output "environment_variable_keys" {
  value = [for v in data.openstatus_environment_variables.all.environment_variables : v.key]
}
