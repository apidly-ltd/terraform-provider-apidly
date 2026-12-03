package provider

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/apidly-ltd/terraform-provider-apidly/internal/client"
)

// validRFC3339 checks that a known string is an RFC 3339 time with a zone.
func validRFC3339() validator.String { return rfc3339Validator{} }

type rfc3339Validator struct{}

func (rfc3339Validator) Description(context.Context) string {
	return "must be an RFC 3339 time with a zone, such as 2026-12-24T22:00:00Z"
}
func (v rfc3339Validator) MarkdownDescription(ctx context.Context) string { return v.Description(ctx) }
func (v rfc3339Validator) ValidateString(ctx context.Context, req validator.StringRequest, resp *validator.StringResponse) {
	if req.ConfigValue.IsNull() || req.ConfigValue.IsUnknown() {
		return
	}
	if _, err := time.Parse(time.RFC3339Nano, req.ConfigValue.ValueString()); err != nil {
		resp.Diagnostics.AddAttributeError(req.Path, "Invalid time", fmt.Sprintf("%q %s.", req.ConfigValue.ValueString(), v.Description(ctx)))
	}
}

// ---- whole-cent dollar amounts ----

// centsFromUSD converts a dollar string with at most two decimals to whole cents (the API takes cents here).
func centsFromUSD(s string) (int64, error) {
	micros, err := client.USDToMicros(s)
	if err != nil {
		return 0, err
	}
	if micros%10_000 != 0 {
		return 0, fmt.Errorf("%q has fractions of a cent; use at most 2 decimals", s)
	}
	return micros / 10_000, nil
}

// usdMatches reports whether a configured dollar string and an amount from the API ("12.500000") are the same amount.
func usdMatches(configured types.String, apiUSD string) bool {
	if configured.IsNull() || configured.IsUnknown() {
		return false
	}
	a, err := client.USDToMicros(configured.ValueString())
	if err != nil {
		return false
	}
	b, err := client.USDToMicros(strings.TrimSpace(apiUSD))
	return err == nil && a == b
}

// usdValue keeps the configured spelling of an amount while the API's amount is the same one, else the API's.
func usdValue(prior types.String, apiUSD *string) types.String {
	if apiUSD == nil {
		return types.StringNull()
	}
	if usdMatches(prior, *apiUSD) {
		return prior
	}
	return types.StringValue(*apiUSD)
}

// usdCents validates a dollar amount in whole cents between min and max cents.
func usdCents(min, max int64) validator.String { return usdCentsValidator{min, max} }

type usdCentsValidator struct{ min, max int64 }

func (v usdCentsValidator) Description(context.Context) string {
	return fmt.Sprintf("must be a dollar amount in whole cents from %d.%02d to %d.%02d", v.min/100, v.min%100, v.max/100, v.max%100)
}
func (v usdCentsValidator) MarkdownDescription(ctx context.Context) string { return v.Description(ctx) }
func (v usdCentsValidator) ValidateString(ctx context.Context, req validator.StringRequest, resp *validator.StringResponse) {
	if req.ConfigValue.IsNull() || req.ConfigValue.IsUnknown() {
		return
	}
	c, err := centsFromUSD(req.ConfigValue.ValueString())
	if err != nil {
		resp.Diagnostics.AddAttributeError(req.Path, "Invalid dollar amount", err.Error())
		return
	}
	if c < v.min || c > v.max {
		resp.Diagnostics.AddAttributeError(req.Path, "Amount out of range", fmt.Sprintf("%q %s.", req.ConfigValue.ValueString(), v.Description(ctx)))
	}
}
