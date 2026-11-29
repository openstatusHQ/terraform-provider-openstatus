package playbook_test

import (
	"fmt"
	"regexp"
	"testing"

	"terraform-provider-openstatus/internal/testutil"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
)

func TestAccCustomPlaybook(t *testing.T) {
	server, fake := testutil.NewServer(t)
	cfg := testutil.ProviderConfig(server)

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testutil.ProviderFactories(),
		Steps: []resource.TestStep{
			{
				// The heredoc's trailing newline is trimmed by the API; the
				// apply must still be consistent and the next plan empty.
				Config: cfg + `
resource "openstatus_playbook" "vendor" {
  slug        = "vendor-outages"
  title       = "Vendor outages"
  description = "What to do when a third-party provider is down."
  content     = <<-EOT
    # Vendor outages

    Check {{vendor_status_url}} and tell {{oncall}}.
  EOT

  variables = {
    vendor_status_url = "https://status.example.com"
    oncall            = "@sre"
  }
}
`,
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("openstatus_playbook.vendor", "slug", "vendor-outages"),
					resource.TestCheckResourceAttr("openstatus_playbook.vendor", "title", "Vendor outages"),
					resource.TestCheckResourceAttr("openstatus_playbook.vendor", "variables.oncall", "@sre"),
					resource.TestCheckResourceAttrSet("openstatus_playbook.vendor", "created_at"),
					func(*terraform.State) error {
						p := fake.Playbook("vendor-outages")
						if p == nil {
							return fmt.Errorf("playbook was not stored")
						}
						if want := "# Vendor outages\n\nCheck {{vendor_status_url}} and tell {{oncall}}."; p.GetContent() != want {
							return fmt.Errorf("stored content = %q, want %q", p.GetContent(), want)
						}
						return nil
					},
				),
			},
			{
				// Removing a variable unsets it on the server.
				Config: cfg + `
resource "openstatus_playbook" "vendor" {
  slug        = "vendor-outages"
  title       = "Vendor outages (renamed)"
  description = "What to do when a third-party provider is down."
  content     = "Tell {{oncall}}."

  variables = {
    oncall = "@platform"
  }
}
`,
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("openstatus_playbook.vendor", "title", "Vendor outages (renamed)"),
					resource.TestCheckResourceAttr("openstatus_playbook.vendor", "variables.%", "1"),
					resource.TestCheckResourceAttr("openstatus_playbook.vendor", "variables.oncall", "@platform"),
					func(*terraform.State) error {
						if vars := fake.Playbook("vendor-outages").GetVariables(); len(vars) != 1 || vars["oncall"] != "@platform" {
							return fmt.Errorf("stored variables = %v, want only oncall=@platform", vars)
						}
						return nil
					},
				),
			},
			{
				ResourceName:      "openstatus_playbook.vendor",
				ImportState:       true,
				ImportStateId:     "vendor-outages",
				ImportStateVerify: true,
				// The resource has no id; the slug identifies it.
				ImportStateVerifyIdentifierAttribute: "slug",
			},
		},
	})

	if fake.Playbook("vendor-outages") != nil {
		t.Error("destroy did not delete the playbook")
	}
}

// A file saved with a byte-order mark reaches the provider with it; the API
// trims it off. The apply must be consistent and the next plan empty.
func TestAccPlaybookByteOrderMark(t *testing.T) {
	server, fake := testutil.NewServer(t)
	cfg := testutil.ProviderConfig(server)

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testutil.ProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: cfg + `
resource "openstatus_playbook" "pm" {
  slug        = "postmortem"
  title       = "Postmortem"
  description = "The sections of our postmortems."
  content     = "\uFEFF# Postmortem\n\nTimeline, impact, follow-ups.\n"
}
`,
				Check: func(*terraform.State) error {
					if got := fake.Playbook("postmortem").GetContent(); got != "# Postmortem\n\nTimeline, impact, follow-ups." {
						return fmt.Errorf("stored content = %q, want it trimmed", got)
					}
					return nil
				},
			},
		},
	})
}

// A slug the agent looks up (incident-response) is created like any other,
// with a title and description, on a workspace that hasn't written it yet.
func TestAccSuggestedSlugPlaybook(t *testing.T) {
	server, fake := testutil.NewServer(t)
	cfg := testutil.ProviderConfig(server)

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testutil.ProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: cfg + `
resource "openstatus_playbook" "ir" {
  slug        = "incident-response"
  title       = "How we run incidents"
  description = "Severities, roles and update cadence."
  content     = "SEV1: page {{oncall}} within 5 minutes."

  variables = {
    oncall = "@sre"
  }
}
`,
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("openstatus_playbook.ir", "title", "How we run incidents"),
					func(*terraform.State) error {
						if fake.Playbook("incident-response") == nil {
							return fmt.Errorf("playbook was not stored")
						}
						return nil
					},
				),
			},
			{
				// A new slug is a new playbook: the old one is deleted.
				Config: cfg + `
resource "openstatus_playbook" "ir" {
  slug        = "postmortem"
  title       = "Postmortem"
  description = "The sections of our postmortems."
  content     = "Timeline, impact, root cause, follow-ups."
}
`,
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("openstatus_playbook.ir", "slug", "postmortem"),
					resource.TestCheckNoResourceAttr("openstatus_playbook.ir", "variables"),
					func(*terraform.State) error {
						if fake.Playbook("incident-response") != nil {
							return fmt.Errorf("replacing the resource did not delete the old playbook")
						}
						return nil
					},
				),
			},
		},
	})
}

// A playbook the workspace already wrote must be imported, not overwritten:
// create would replace its content and a later destroy would delete it.
func TestAccPlaybookAlreadyExists(t *testing.T) {
	server, fake := testutil.NewServer(t)
	cfg := testutil.ProviderConfig(server)
	fake.SeedPlaybook("postmortem", "Our postmortems", "Written in the dashboard.", "Hand-written template.")

	config := cfg + `
resource "openstatus_playbook" "pm" {
  slug        = "postmortem"
  title       = "Our postmortems"
  description = "Written in the dashboard."
  content     = "Hand-written template."
}
`
	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testutil.ProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config:      config,
				ExpectError: regexp.MustCompile(`Playbook already exists`),
			},
			{
				Config:             config,
				ResourceName:       "openstatus_playbook.pm",
				ImportState:        true,
				ImportStateId:      "postmortem",
				ImportStatePersist: true,
			},
			{
				// The imported state matches the configuration.
				Config:   config,
				PlanOnly: true,
			},
			{
				Config: cfg + `
resource "openstatus_playbook" "pm" {
  slug        = "postmortem"
  title       = "Our postmortems"
  description = "Written in the dashboard."
  content     = "Updated template."
}
`,
				Check: func(*terraform.State) error {
					if p := fake.Playbook("postmortem"); p.GetContent() != "Updated template." {
						return fmt.Errorf("stored content = %q, want the updated template", p.GetContent())
					}
					return nil
				},
			},
		},
	})
}

// Content that is only known at apply skips the variable checks at plan
// time. Terraform validates the config again at apply, once upstream values
// are known, so ValidateConfig still turns the API's silent drop of an unused
// variable into a clear error before anything is written.
func TestAccPlaybookValidatesAtApplyWhenContentUnknown(t *testing.T) {
	server, fake := testutil.NewServer(t)
	cfg := testutil.ProviderConfig(server)

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testutil.ProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: cfg + `
resource "terraform_data" "content" {
  input = "No references here."
}

resource "openstatus_playbook" "sp" {
  slug        = "status-page"
  title       = "Status page"
  description = "How we write updates."
  content     = terraform_data.content.output
  variables   = { tone = "calm" }
}
`,
				ExpectError: regexp.MustCompile(`Unused variable`),
			},
		},
		CheckDestroy: func(*terraform.State) error {
			if fake.Playbook("status-page") != nil {
				return fmt.Errorf("the playbook was written despite the validation error")
			}
			return nil
		},
	})
}

func TestAccPlaybookValidation(t *testing.T) {
	server, _ := testutil.NewServer(t)
	cfg := testutil.ProviderConfig(server)

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testutil.ProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: cfg + `
resource "openstatus_playbook" "x" {
  slug        = "custom"
  description = "Says hello."
  content     = "Hello."
}
`,
				ExpectError: regexp.MustCompile(`"title" is required`),
			},
			{
				Config: cfg + `
resource "openstatus_playbook" "x" {
  slug        = "status-page"
  title       = "Status page"
  description = "How we write updates."
  content     = "No variables here."
  variables   = { tone = "calm" }
}
`,
				ExpectError: regexp.MustCompile(`not referenced in content`),
			},
			{
				Config: cfg + `
resource "openstatus_playbook" "x" {
  slug        = "Not_A_Slug"
  title       = "Hello"
  description = "Says hello."
  content     = "Hello."
}
`,
				ExpectError: regexp.MustCompile(`lowercase letters, digits and single hyphens`),
			},
		},
	})
}

func TestAccPlaybookDataSources(t *testing.T) {
	server, _ := testutil.NewServer(t)
	cfg := testutil.ProviderConfig(server)

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testutil.ProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: cfg + `
resource "openstatus_playbook" "sp" {
  slug        = "status-page"
  title       = "Status page"
  description = "How we write updates."
  content     = "Sign off as {{team}}."

  # Created after the custom playbook, so the list must reorder them.
  depends_on = [openstatus_playbook.custom]

  variables = {
    team = "The Acme team"
  }
}

resource "openstatus_playbook" "custom" {
  slug        = "vendor-outages"
  title       = "Vendor outages"
  description = "Third-party outages."
  content     = "Check the vendor."
}

data "openstatus_playbook" "sp" {
  slug = openstatus_playbook.sp.slug
}

data "openstatus_playbooks" "all" {
  depends_on = [openstatus_playbook.sp, openstatus_playbook.custom]
}
`,
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("data.openstatus_playbook.sp", "title", "Status page"),
					resource.TestCheckResourceAttr("data.openstatus_playbook.sp", "content", "Sign off as {{team}}."),
					resource.TestCheckResourceAttr("data.openstatus_playbook.sp", "variables.team", "The Acme team"),
					resource.TestCheckResourceAttr("data.openstatus_playbooks.all", "playbooks.#", "2"),
					// The suggested slugs are listed ahead of the others.
					resource.TestCheckResourceAttr("data.openstatus_playbooks.all", "playbooks.0.slug", "status-page"),
					resource.TestCheckResourceAttr("data.openstatus_playbooks.all", "playbooks.1.slug", "vendor-outages"),
				),
			},
		},
	})
}
