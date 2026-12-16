package provider

import (
	"context"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/apidly-ltd/terraform-provider-apidly/internal/client"
)

func validateHosting(v hostingValidator, s string) string {
	resp := &validator.StringResponse{}
	v.ValidateString(context.Background(), validator.StringRequest{Path: path.Root("hosting"), ConfigValue: types.StringValue(s)}, resp)
	if !resp.Diagnostics.HasError() {
		return ""
	}
	return resp.Diagnostics.Errors()[0].Detail()
}

func TestHostingTiersAndDeprecatedAliases(t *testing.T) {
	for _, s := range []string{"enhanced", "standard", "datacenter", "independent"} {
		if msg := validateHosting(hostingValidator{}, s); msg != "" {
			t.Errorf("%q refused: %s", s, msg)
		}
	}
	msg := validateHosting(hostingValidator{}, "any")
	if msg == "" || strings.Contains(msg, "datacenter") || strings.Contains(msg, "independent") {
		t.Errorf("any without allowAny: %q", msg)
	}
	if msg := validateHosting(hostingValidator{allowAny: true}, "any"); msg != "" {
		t.Errorf("any refused: %s", msg)
	}
	if hostingTier("datacenter") != "enhanced" || hostingTier("independent") != "standard" || hostingTier("standard") != "standard" {
		t.Error("hostingTier maps the old names to their tier")
	}
}

func TestHostingAliasShowsNoChange(t *testing.T) {
	attrs := constraintsToObject(&client.Constraints{}).Attributes()
	attrs["hosting"] = types.StringValue("datacenter")
	prior := types.ObjectValueMust(constraintsAttrTypes, attrs)

	api := "enhanced"
	c := &client.Constraints{Hosting: &api}
	keepHostingAlias(prior, c)
	if *c.Hosting != "datacenter" {
		t.Errorf("same tier: got %q, want the configured alias", *c.Hosting)
	}
	other := "standard"
	c = &client.Constraints{Hosting: &other}
	keepHostingAlias(prior, c)
	if *c.Hosting != "standard" {
		t.Errorf("other tier: got %q, want the API value", *c.Hosting)
	}
	if !sameConstraints(types.StringValue(`{"hosting":"datacenter"}`), types.StringValue(`{"hosting":"enhanced"}`)) {
		t.Error("template constraints_json: an old name equals its tier")
	}
	if sameConstraints(types.StringValue(`{"hosting":"independent"}`), types.StringValue(`{"hosting":"enhanced"}`)) {
		t.Error("template constraints_json: different tiers differ")
	}
}
