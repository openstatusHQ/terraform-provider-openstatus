variable "api_token" {
  type      = string
  sensitive = true
}

resource "openstatus_environment_variable" "token" {
  key   = "API_TOKEN"
  value = var.api_token
}

# Reference the variable through the resource: this renders to
# "Bearer {{API_TOKEN}}" and makes Terraform create the variable before the
# monitor. OpenStatus fills in the value each time the check runs, so rotating
# var.api_token changes the variable only and the monitor shows no diff.
resource "openstatus_http_monitor" "api" {
  name        = "API Health Check"
  url         = "https://api.example.com/health"
  periodicity = "5m"
  active      = true
  regions     = ["fly-iad", "fly-ams"]

  headers {
    key   = "Authorization"
    value = "Bearer {{${openstatus_environment_variable.token.key}}}"
  }
}
