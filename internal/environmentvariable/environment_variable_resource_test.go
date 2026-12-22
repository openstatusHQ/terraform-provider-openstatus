package environmentvariable

import (
	"context"
	"strings"
	"testing"

	environmentvariablev1 "buf.build/gen/go/openstatus/api/protocolbuffers/go/openstatus/environment_variable/v1"

	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

func resourceSchema(t *testing.T) schema.Schema {
	t.Helper()
	resp := &resource.SchemaResponse{}
	NewEnvironmentVariableResource().Schema(context.Background(), resource.SchemaRequest{}, resp)
	return resp.Schema
}

func validateString(t *testing.T, attribute, value string) bool {
	t.Helper()
	attr := resourceSchema(t).Attributes[attribute].(schema.StringAttribute)
	resp := &validator.StringResponse{}
	for _, v := range attr.Validators {
		v.ValidateString(context.Background(), validator.StringRequest{ConfigValue: types.StringValue(value)}, resp)
	}
	return !resp.Diagnostics.HasError()
}

func TestKeyValidation(t *testing.T) {
	tests := []struct {
		key   string
		valid bool
	}{
		{"API_TOKEN", true},
		{"api_token", true},
		{"_private", true},
		{"A", true},
		{"a1", true},
		{strings.Repeat("K", 64), true},
		{strings.Repeat("K", 65), false},
		{"", false},
		{"1ST", false},
		{"API-TOKEN", false},
		{"API TOKEN", false},
		{"{{API_TOKEN}}", false},
		{"API_TOKEN\n", false},
		{"TÖKEN", false},
	}
	for _, tt := range tests {
		if got := validateString(t, "key", tt.key); got != tt.valid {
			t.Errorf("key %q valid = %v, want %v", tt.key, got, tt.valid)
		}
	}
}

func TestValueValidation(t *testing.T) {
	tests := []struct {
		name  string
		value string
		valid bool
	}{
		{"empty", "", false},
		{"one character", "x", true},
		{"whitespace only", " ", true},
		{"at the limit", strings.Repeat("x", 8192), true},
		{"over the limit", strings.Repeat("x", 8193), false},
		// The limit counts characters, not bytes.
		{"multi-byte at the limit", strings.Repeat("é", 8192), true},
		{"multi-byte over the limit", strings.Repeat("é", 8193), false},
	}
	for _, tt := range tests {
		if got := validateString(t, "value", tt.value); got != tt.valid {
			t.Errorf("%s: valid = %v, want %v", tt.name, got, tt.valid)
		}
	}
}

func TestSchema_ValueIsSensitiveAndKeyReplaces(t *testing.T) {
	s := resourceSchema(t)
	if !s.Attributes["value"].(schema.StringAttribute).Sensitive {
		t.Error("value must be sensitive")
	}
	if len(s.Attributes["key"].(schema.StringAttribute).PlanModifiers) == 0 {
		t.Error("key must force replacement: the API cannot rename a variable")
	}
}

func TestEnvironmentVariableAPIToModel(t *testing.T) {
	api := &environmentvariablev1.EnvironmentVariable{}
	api.SetKey("API_TOKEN")
	api.SetValue("  Bearer token123\n")

	var data environmentVariableModel
	environmentVariableAPIToModel(api, &data)

	if data.ID.ValueString() != "API_TOKEN" || data.Key.ValueString() != "API_TOKEN" {
		t.Errorf("id = %q, key = %q, want both API_TOKEN", data.ID.ValueString(), data.Key.ValueString())
	}
	if data.Value.ValueString() != "  Bearer token123\n" {
		t.Errorf("value = %q, want it as stored, untrimmed", data.Value.ValueString())
	}
}
