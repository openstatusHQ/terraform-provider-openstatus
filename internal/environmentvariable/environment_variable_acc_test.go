package environmentvariable_test

import (
	"fmt"
	"regexp"
	"testing"

	"terraform-provider-openstatus/internal/testutil"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
)

func TestAccEnvironmentVariable(t *testing.T) {
	server, fake := testutil.NewServer(t)
	cfg := testutil.ProviderConfig(server)

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testutil.ProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: cfg + `
resource "openstatus_environment_variable" "token" {
  key   = "API_TOKEN"
  value = "token123"
}
`,
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("openstatus_environment_variable.token", "id", "API_TOKEN"),
					resource.TestCheckResourceAttr("openstatus_environment_variable.token", "key", "API_TOKEN"),
					resource.TestCheckResourceAttr("openstatus_environment_variable.token", "value", "token123"),
					func(*terraform.State) error {
						if got := fake.EnvironmentVariable("API_TOKEN").GetValue(); got != "token123" {
							return fmt.Errorf("stored value = %q, want token123", got)
						}
						return nil
					},
				),
			},
			{
				// A new value updates the variable in place.
				Config: cfg + `
resource "openstatus_environment_variable" "token" {
  key   = "API_TOKEN"
  value = "token456"
}
`,
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{
						plancheck.ExpectResourceAction("openstatus_environment_variable.token", plancheck.ResourceActionUpdate),
					},
				},
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("openstatus_environment_variable.token", "value", "token456"),
					func(*terraform.State) error {
						if got := fake.EnvironmentVariable("API_TOKEN").GetValue(); got != "token456" {
							return fmt.Errorf("stored value = %q, want token456", got)
						}
						return nil
					},
				),
			},
			{
				ResourceName:      "openstatus_environment_variable.token",
				ImportState:       true,
				ImportStateId:     "API_TOKEN",
				ImportStateVerify: true,
			},
			{
				// A new key is a new variable: the old one is deleted.
				Config: cfg + `
resource "openstatus_environment_variable" "token" {
  key   = "api_token"
  value = "token456"
}
`,
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{
						plancheck.ExpectResourceAction("openstatus_environment_variable.token", plancheck.ResourceActionReplace),
					},
				},
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("openstatus_environment_variable.token", "id", "api_token"),
					func(*terraform.State) error {
						if fake.EnvironmentVariable("API_TOKEN") != nil {
							return fmt.Errorf("replacing the resource did not delete the old variable")
						}
						if fake.EnvironmentVariable("api_token") == nil {
							return fmt.Errorf("the variable under the new key was not stored")
						}
						return nil
					},
				),
			},
		},
	})

	if fake.EnvironmentVariable("api_token") != nil {
		t.Error("destroy did not delete the variable")
	}
}

// The API stores a value as written. Surrounding whitespace and a heredoc's
// trailing newline must survive the apply, the next plan and an import.
func TestAccEnvironmentVariableValueIsNotTrimmed(t *testing.T) {
	server, fake := testutil.NewServer(t)
	cfg := testutil.ProviderConfig(server)

	config := cfg + `
resource "openstatus_environment_variable" "padded" {
  key   = "PADDED"
  value = "  spaced out\t"
}

resource "openstatus_environment_variable" "body" {
  key   = "REQUEST_BODY"
  value = <<-EOT
    {"ping": true}
  EOT
}
`

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testutil.ProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: config,
				Check: func(*terraform.State) error {
					if got := fake.EnvironmentVariable("PADDED").GetValue(); got != "  spaced out\t" {
						return fmt.Errorf("stored value = %q, want it untrimmed", got)
					}
					if got := fake.EnvironmentVariable("REQUEST_BODY").GetValue(); got != "{\"ping\": true}\n" {
						return fmt.Errorf("stored value = %q, want the heredoc's trailing newline kept", got)
					}
					return nil
				},
			},
			{
				Config: config,
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()},
				},
			},
			{
				ResourceName:      "openstatus_environment_variable.body",
				ImportState:       true,
				ImportStateId:     "REQUEST_BODY",
				ImportStateVerify: true,
			},
		},
	})
}

// The documented way to reference a variable: through the resource, so the
// monitor depends on it. HCL must leave the surrounding braces alone.
func TestAccEnvironmentVariableReferencedByMonitor(t *testing.T) {
	server, fake := testutil.NewServer(t)
	cfg := testutil.ProviderConfig(server)
	var monitorID string

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testutil.ProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: cfg + `
resource "openstatus_environment_variable" "host" {
  key   = "API_HOST"
  value = "api.example.com"
}

resource "openstatus_environment_variable" "token" {
  key   = "API_TOKEN"
  value = "token123"
}

resource "openstatus_http_monitor" "api" {
  name        = "API Health Check"
  url         = "https://{{${openstatus_environment_variable.host.key}}}/health"
  periodicity = "5m"
  active      = true
  regions     = ["fly-iad"]
  body        = "{\"token\": \"{{API_TOKEN}}\"}"

  headers {
    key   = "Authorization"
    value = "Bearer {{${openstatus_environment_variable.token.key}}}"
  }
}
`,
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("openstatus_http_monitor.api", "url", "https://{{API_HOST}}/health"),
					func(s *terraform.State) error {
						monitorID = s.RootModule().Resources["openstatus_http_monitor.api"].Primary.ID
						m := fake.HTTPMonitor(monitorID)
						if m == nil {
							return fmt.Errorf("monitor %q missing from fake", monitorID)
						}
						if got := m.GetUrl(); got != "https://{{API_HOST}}/health" {
							return fmt.Errorf("stored url = %q", got)
						}
						if got := m.GetBody(); got != `{"token": "{{API_TOKEN}}"}` {
							return fmt.Errorf("stored body = %q", got)
						}
						if len(m.GetHeaders()) != 1 || m.GetHeaders()[0].GetValue() != "Bearer {{API_TOKEN}}" {
							return fmt.Errorf("stored headers = %v, want Authorization: Bearer {{API_TOKEN}}", m.GetHeaders())
						}
						return nil
					},
				),
			},
			{
				// Rotating the value changes the variable only.
				Config: cfg + `
resource "openstatus_environment_variable" "host" {
  key   = "API_HOST"
  value = "api.example.com"
}

resource "openstatus_environment_variable" "token" {
  key   = "API_TOKEN"
  value = "token456"
}

resource "openstatus_http_monitor" "api" {
  name        = "API Health Check"
  url         = "https://{{${openstatus_environment_variable.host.key}}}/health"
  periodicity = "5m"
  active      = true
  regions     = ["fly-iad"]
  body        = "{\"token\": \"{{API_TOKEN}}\"}"

  headers {
    key   = "Authorization"
    value = "Bearer {{${openstatus_environment_variable.token.key}}}"
  }
}
`,
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{
						plancheck.ExpectResourceAction("openstatus_environment_variable.token", plancheck.ResourceActionUpdate),
						plancheck.ExpectResourceAction("openstatus_environment_variable.host", plancheck.ResourceActionNoop),
						plancheck.ExpectResourceAction("openstatus_http_monitor.api", plancheck.ResourceActionNoop),
					},
				},
			},
		},
	})
}

// A variable the workspace already has must be imported, not overwritten:
// create would replace its value and a later destroy would delete it.
func TestAccEnvironmentVariableAlreadyExists(t *testing.T) {
	server, fake := testutil.NewServer(t)
	cfg := testutil.ProviderConfig(server)
	fake.SeedEnvironmentVariable("API_TOKEN", "written-in-the-dashboard")

	config := cfg + `
resource "openstatus_environment_variable" "token" {
  key   = "API_TOKEN"
  value = "written-in-the-dashboard"
}
`

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testutil.ProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config:      config,
				ExpectError: regexp.MustCompile(`Environment variable already exists`),
			},
			{
				Config:             config,
				ResourceName:       "openstatus_environment_variable.token",
				ImportState:        true,
				ImportStateId:      "API_TOKEN",
				ImportStatePersist: true,
			},
			{
				Config: config,
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()},
				},
			},
		},
	})

	if fake.EnvironmentVariable("API_TOKEN") != nil {
		t.Error("destroy did not delete the imported variable")
	}
}

func TestAccEnvironmentVariableOutOfBandChanges(t *testing.T) {
	server, fake := testutil.NewServer(t)
	cfg := testutil.ProviderConfig(server)

	config := cfg + `
resource "openstatus_environment_variable" "token" {
  key   = "API_TOKEN"
  value = "token123"
}
`

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testutil.ProviderFactories(),
		Steps: []resource.TestStep{
			{Config: config},
			{
				// A value edited in the dashboard is drift, and the apply puts it back.
				PreConfig: func() { fake.SeedEnvironmentVariable("API_TOKEN", "edited-in-the-dashboard") },
				Config:    config,
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{
						plancheck.ExpectResourceAction("openstatus_environment_variable.token", plancheck.ResourceActionUpdate),
					},
				},
				Check: func(*terraform.State) error {
					if got := fake.EnvironmentVariable("API_TOKEN").GetValue(); got != "token123" {
						return fmt.Errorf("stored value = %q, want the configured value restored", got)
					}
					return nil
				},
			},
			{
				// A variable deleted in the dashboard is created again.
				PreConfig: func() { fake.RemoveEnvironmentVariable("API_TOKEN") },
				Config:    config,
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{
						plancheck.ExpectResourceAction("openstatus_environment_variable.token", plancheck.ResourceActionCreate),
					},
				},
				Check: func(*terraform.State) error {
					if fake.EnvironmentVariable("API_TOKEN") == nil {
						return fmt.Errorf("the variable was not created again")
					}
					return nil
				},
			},
		},
	})
}

func TestAccEnvironmentVariableInvalidConfig(t *testing.T) {
	server, _ := testutil.NewServer(t)
	cfg := testutil.ProviderConfig(server)

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testutil.ProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: cfg + `
resource "openstatus_environment_variable" "bad" {
  key   = "API-TOKEN"
  value = "token123"
}
`,
				PlanOnly:    true,
				ExpectError: regexp.MustCompile(`must start with a letter or an underscore`),
			},
			{
				Config: cfg + `
resource "openstatus_environment_variable" "bad" {
  key   = "API_TOKEN"
  value = ""
}
`,
				PlanOnly:    true,
				ExpectError: regexp.MustCompile(`character count must be between 1 and 8192`),
			},
		},
	})
}

func TestAccEnvironmentVariableImportMissing(t *testing.T) {
	server, _ := testutil.NewServer(t)
	cfg := testutil.ProviderConfig(server)

	config := cfg + `
resource "openstatus_environment_variable" "token" {
  key   = "API_TOKEN"
  value = "token123"
}
`

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testutil.ProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config:        config,
				ResourceName:  "openstatus_environment_variable.token",
				ImportState:   true,
				ImportStateId: "NOT_THERE",
				ExpectError:   regexp.MustCompile(`Cannot import non-existent remote object`),
			},
			{
				Config:        config,
				ResourceName:  "openstatus_environment_variable.token",
				ImportState:   true,
				ImportStateId: "not a key",
				ExpectError:   regexp.MustCompile(`Invalid environment variable key`),
			},
		},
	})
}

func TestAccEnvironmentVariableDataSources(t *testing.T) {
	server, fake := testutil.NewServer(t)
	cfg := testutil.ProviderConfig(server)
	fake.SeedEnvironmentVariable("ZONE", "eu")

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testutil.ProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: cfg + `
resource "openstatus_environment_variable" "host" {
  key   = "API_HOST"
  value = "api.example.com"
}

data "openstatus_environment_variable" "host" {
  key = openstatus_environment_variable.host.key
}

data "openstatus_environment_variable" "zone" {
  key = "ZONE"
}

data "openstatus_environment_variables" "all" {
  depends_on = [openstatus_environment_variable.host]
}
`,
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("data.openstatus_environment_variable.host", "id", "API_HOST"),
					resource.TestCheckResourceAttr("data.openstatus_environment_variable.host", "value", "api.example.com"),
					resource.TestCheckResourceAttrSet("data.openstatus_environment_variable.host", "created_at"),
					resource.TestCheckResourceAttrSet("data.openstatus_environment_variable.host", "updated_at"),
					resource.TestCheckResourceAttr("data.openstatus_environment_variable.zone", "value", "eu"),
					// Listed by key, without values.
					resource.TestCheckResourceAttr("data.openstatus_environment_variables.all", "environment_variables.#", "2"),
					resource.TestCheckResourceAttr("data.openstatus_environment_variables.all", "environment_variables.0.key", "API_HOST"),
					resource.TestCheckResourceAttr("data.openstatus_environment_variables.all", "environment_variables.1.key", "ZONE"),
					resource.TestCheckNoResourceAttr("data.openstatus_environment_variables.all", "environment_variables.0.value"),
				),
			},
			{
				Config: cfg + `
data "openstatus_environment_variable" "missing" {
  key = "NOT_THERE"
}
`,
				ExpectError: regexp.MustCompile(`Error reading environment variable`),
			},
		},
	})
}
