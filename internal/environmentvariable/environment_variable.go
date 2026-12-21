// Package environmentvariable manages OpenStatus workspace environment
// variables: values stored once and referenced as {{KEY}} in a monitor's URL,
// header values and body.
package environmentvariable

import (
	"regexp"

	"terraform-provider-openstatus/internal/client"
)

type providerConfig = client.ProviderConfig

// Limits mirror openstatus/environment_variable/v1/service.proto so mistakes
// fail at plan time instead of halfway through an apply.
const (
	minValueChars = 1
	maxValueChars = 8192
)

var keyPattern = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]{0,63}$`)

const keyPatternMessage = "must start with a letter or an underscore, use only letters, digits and underscores, and be at most 64 characters"
