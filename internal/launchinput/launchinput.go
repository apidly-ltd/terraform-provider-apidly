// Package launchinput checks a launch's inputs before anything is sent, with the API's own rules and the API's own
// sentences (the API server, reference.ts and lib/deployments/validate.ts), so `terraform plan`
// refuses a wrong image, tag, variable, port, arguments, label or disk size in the words a console or API user would
// read. testdata/launch-input-cases.json is the catalogue every client is tested with.
package launchinput

import (
	"context"
	"fmt"
	"regexp"
	"sort"
	"strings"
	"unicode"
	"unicode/utf16"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types/basetypes"
)

const (
	maxImage      = 255
	maxTag        = 128
	maxEnvVars    = 50
	maxEnvValue   = 4096
	maxArgs       = 2000
	maxLabel      = 60
	maxDiskGB     = 2000
	imageExample  = "for example nvcr.io/nvidia/pytorch or ubuntu"
	envNameAdvice = "Use letters, digits and underscores only, starting with a letter or an underscore, at most 64 characters"
)

const (
	component = `[a-z0-9]+(?:(?:[._]|__|-+)[a-z0-9]+)*`
	domain    = `(?:[a-zA-Z0-9](?:[a-zA-Z0-9-]*[a-zA-Z0-9])?(?:\.[a-zA-Z0-9](?:[a-zA-Z0-9-]*[a-zA-Z0-9])?)+(?::\d{1,5})?|[a-zA-Z0-9][a-zA-Z0-9.-]*:\d{1,5}|localhost)`
)

var (
	imageRE      = regexp.MustCompile(`^(?:` + domain + `/)?` + component + `(?:/` + component + `)*$`)
	tagRE        = regexp.MustCompile(`^(?:[A-Za-z0-9_][A-Za-z0-9_.-]{0,127}|sha256:[a-f0-9]{64})$`)
	envNameRE    = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]{0,63}$`)
	registryPort = regexp.MustCompile(`^[^/]*:\d{1,5}/`)
	registryHost = regexp.MustCompile(`^[^/]*\.[^/]*/`)
	tagInName    = regexp.MustCompile(`:[^/]*$`)
	upper        = regexp.MustCompile(`[A-Z]`)
	reserved     = map[string]bool{"PATH": true, "LD_PRELOAD": true, "LD_LIBRARY_PATH": true}
)

// length counts UTF-16 code units, as the API does.
func length(s string) int { return len(utf16.Encode([]rune(s))) }

func controlChar(r rune) bool { return r <= 0x1f || r == 0x7f }

// invisible reports the control, bidirectional-override and zero-width characters a single-line name refuses.
func invisible(r rune) bool {
	switch {
	case r <= 0x1f, r >= 0x7f && r <= 0x9f:
		return true
	case r == 0xad, r == 0x61c, r == 0x180e, r == 0x200b, r == 0x200e, r == 0x200f, r == 0xfeff:
		return true
	case r >= 0x2028 && r <= 0x202e, r >= 0x2060 && r <= 0x2064, r >= 0x2066 && r <= 0x206f, r >= 0xfff9 && r <= 0xfffb:
		return true
	}
	return false
}

// ImageProblem says why an image name is refused ("" when it is fine).
func ImageProblem(image string) string {
	switch {
	case image != "" && length(image) <= maxImage && imageRE.MatchString(image):
		return ""
	case image == "":
		return "Enter an image name, " + imageExample
	case length(image) > maxImage:
		return fmt.Sprintf("Use at most %d characters", maxImage)
	case strings.ContainsFunc(image, unicode.IsSpace):
		return "Spaces are not allowed"
	case strings.Contains(image, "@") || tagInName.MatchString(registryPort.ReplaceAllString(image, "")):
		return "Leave the tag out of the name and put it in the Image tag field"
	case strings.HasPrefix(image, "-"):
		return "A name cannot start with a dash"
	case upper.MatchString(registryHost.ReplaceAllString(image, "")):
		return "Use lowercase letters only"
	case !imageRE.MatchString(image):
		return "Use a registry path made of lowercase letters, digits and . _ - / only, " + imageExample
	}
	return ""
}

// TagProblem says why an image tag is refused ("" when it is fine).
func TagProblem(tag string) string {
	switch {
	case tag == "":
		return "Enter a tag such as latest, or a sha256: digest"
	case length(tag) > maxTag && !strings.HasPrefix(tag, "sha256:"):
		return fmt.Sprintf("Use at most %d characters", maxTag)
	case strings.ContainsFunc(tag, unicode.IsSpace):
		return "Spaces are not allowed"
	case strings.Contains(tag, ":") && !strings.HasPrefix(tag, "sha256:"):
		return "Do not include a colon: enter only the tag, for example 24.01-py3"
	case !tagRE.MatchString(tag):
		return "Use letters, digits and . _ - only (at most 128 characters), or a sha256: digest with 64 hex digits"
	}
	return ""
}

// ImageSentence is the sentence for a wrong image name ("" when it is fine).
func ImageSentence(image string) string {
	if p := ImageProblem(strings.TrimSpace(image)); p != "" {
		return "Image name: " + p + "."
	}
	return ""
}

// TagSentence is the sentence for a wrong image tag ("" when it is fine).
func TagSentence(tag string) string {
	if p := TagProblem(strings.TrimSpace(tag)); p != "" {
		return "Image tag: " + p + "."
	}
	return ""
}

// EnvSentence is the sentence for one wrong variable ("" when it is fine).
func EnvSentence(name, value string) string {
	what := "Environment variable " + name
	switch {
	case !envNameRE.MatchString(name):
		return what + ": " + envNameAdvice + "."
	case reserved[strings.ToUpper(name)]:
		return what + ": This name is reserved by the platform. Choose another name."
	case length(value) > maxEnvValue:
		return fmt.Sprintf("%s must be at most %d characters.", what, maxEnvValue)
	case strings.ContainsRune(value, 0):
		return what + ": The value cannot contain a NUL character."
	}
	return ""
}

// EnvSentences is every sentence for a set of variables, in name order, then the count rule.
func EnvSentences(env map[string]string) []string {
	var out []string
	names := make([]string, 0, len(env))
	for k := range env {
		names = append(names, k)
	}
	sort.Strings(names)
	for _, k := range names {
		if s := EnvSentence(k, env[k]); s != "" {
			out = append(out, s)
		}
	}
	if len(env) > maxEnvVars {
		out = append(out, fmt.Sprintf("Environment variables: At most %d variables (plain and secret together).", maxEnvVars))
	}
	return out
}

// Port is one row of a list of ports.
type Port struct {
	Number   int64
	Protocol string
}

// PortSentences is every sentence for a list of ports (row numbers start at 1).
func PortSentences(ports []Port) []string {
	var out []string
	seen := map[string]bool{}
	repeated := false
	for i, p := range ports {
		what := fmt.Sprintf("Port number in row %d", i+1)
		switch {
		case p.Number < 1:
			out = append(out, what+" must be at least 1.")
		case p.Number > 65535:
			out = append(out, what+" must be at most 65535.")
		default:
			proto := p.Protocol
			if proto == "" {
				proto = "tcp"
			}
			key := fmt.Sprintf("%d/%s", p.Number, proto)
			repeated = repeated || seen[key]
			seen[key] = true
		}
	}
	if repeated {
		out = append(out, "Ports: A port is listed twice with the same protocol. Remove the repeat.")
	}
	return out
}

// ArgsSentences is every sentence for the launch arguments.
func ArgsSentences(args string) []string {
	var out []string
	args = strings.TrimSpace(args)
	if length(args) > maxArgs {
		out = append(out, fmt.Sprintf("Launch arguments must be at most %d characters.", maxArgs))
	}
	if strings.ContainsFunc(args, controlChar) {
		out = append(out, "Launch arguments: Use one line: line breaks, tabs and NUL or other control characters are not allowed.")
	}
	return out
}

// LabelSentences is every sentence for a server label.
func LabelSentences(label string) []string {
	var out []string
	label = strings.TrimSpace(label)
	switch {
	case label == "":
		out = append(out, "Label must not be empty.")
	case length(label) > maxLabel:
		out = append(out, fmt.Sprintf("Label must be at most %d characters.", maxLabel))
	}
	if strings.ContainsFunc(label, invisible) {
		out = append(out, "Label: No control or invisible characters.")
	}
	return out
}

// DiskSentence is the sentence for a wrong disk size ("" when it is fine).
func DiskSentence(gb int64) string {
	switch {
	case gb < 1:
		return "Disk size must be at least 1."
	case gb > maxDiskGB:
		return fmt.Sprintf("Disk size must be at most %d.", maxDiskGB)
	}
	return ""
}

// --- Terraform validators: the same sentences, at plan time -------------------------------------------------------

type stringValidator struct {
	describe string
	check    func(string) []string
}

func (v stringValidator) Description(context.Context) string         { return v.describe }
func (v stringValidator) MarkdownDescription(context.Context) string { return v.describe }
func (v stringValidator) ValidateString(_ context.Context, req validator.StringRequest, resp *validator.StringResponse) {
	if req.ConfigValue.IsNull() || req.ConfigValue.IsUnknown() {
		return
	}
	for _, s := range v.check(req.ConfigValue.ValueString()) {
		resp.Diagnostics.AddAttributeError(req.Path, "Invalid value", s)
	}
}

func one(s string) []string {
	if s == "" {
		return nil
	}
	return []string{s}
}

// Image validates a container image name (without the tag).
func Image() validator.String {
	return stringValidator{"a valid image name without a tag", func(s string) []string { return one(ImageSentence(s)) }}
}

// Tag validates an image tag.
func Tag() validator.String {
	return stringValidator{"a valid image tag", func(s string) []string { return one(TagSentence(s)) }}
}

// Args validates the launch arguments of an app template.
func Args() validator.String {
	return stringValidator{"one line of launch arguments", ArgsSentences}
}

// Label validates a server label.
func Label() validator.String {
	return stringValidator{"a label of 1 to 60 characters", LabelSentences}
}

type mapValidator struct{}

func (mapValidator) Description(context.Context) string {
	return "valid environment variable names and values"
}
func (m mapValidator) MarkdownDescription(ctx context.Context) string { return m.Description(ctx) }
func (mapValidator) ValidateMap(_ context.Context, req validator.MapRequest, resp *validator.MapResponse) {
	if req.ConfigValue.IsNull() || req.ConfigValue.IsUnknown() {
		return
	}
	env := map[string]string{}
	for k, v := range req.ConfigValue.Elements() {
		s, ok := v.(basetypes.StringValue)
		if !ok || s.IsUnknown() {
			// A value known only after apply is checked by the API; its name is checked now.
			env[k] = ""
			continue
		}
		env[k] = s.ValueString()
	}
	for _, s := range EnvSentences(env) {
		resp.Diagnostics.AddAttributeError(req.Path, "Invalid value", s)
	}
}

// Env validates a map of environment variables.
func Env() validator.Map { return mapValidator{} }

type listValidator struct {
	number   func(attr.Value) (int64, bool)
	protocol func(attr.Value) string
}

func (listValidator) Description(context.Context) string {
	return "ports from 1 to 65535, each listed once"
}
func (l listValidator) MarkdownDescription(ctx context.Context) string { return l.Description(ctx) }
func (l listValidator) ValidateList(_ context.Context, req validator.ListRequest, resp *validator.ListResponse) {
	if req.ConfigValue.IsNull() || req.ConfigValue.IsUnknown() {
		return
	}
	var ports []Port
	for _, e := range req.ConfigValue.Elements() {
		n, ok := l.number(e)
		if !ok {
			return
		}
		ports = append(ports, Port{Number: n, Protocol: l.protocol(e)})
	}
	for _, s := range PortSentences(ports) {
		resp.Diagnostics.AddAttributeError(req.Path, "Invalid value", s)
	}
}

// Ports validates a list of port objects with a `port` number and an optional `protocol`.
func Ports() validator.List {
	return listValidator{
		number: func(v attr.Value) (int64, bool) {
			o, ok := v.(basetypes.ObjectValue)
			if !ok || o.IsUnknown() || o.IsNull() {
				return 0, false
			}
			n, ok := o.Attributes()["port"].(basetypes.Int64Value)
			if !ok || n.IsUnknown() || n.IsNull() {
				return 0, false
			}
			return n.ValueInt64(), true
		},
		protocol: func(v attr.Value) string {
			o, ok := v.(basetypes.ObjectValue)
			if !ok {
				return ""
			}
			p, ok := o.Attributes()["protocol"].(basetypes.StringValue)
			if !ok || p.IsUnknown() || p.IsNull() {
				return ""
			}
			return p.ValueString()
		},
	}
}

type diskValidator struct{}

func (diskValidator) Description(context.Context) string               { return "a disk size from 1 to 2000 GB" }
func (d diskValidator) MarkdownDescription(ctx context.Context) string { return d.Description(ctx) }
func (diskValidator) ValidateInt64(_ context.Context, req validator.Int64Request, resp *validator.Int64Response) {
	if req.ConfigValue.IsNull() || req.ConfigValue.IsUnknown() {
		return
	}
	if s := DiskSentence(req.ConfigValue.ValueInt64()); s != "" {
		resp.Diagnostics.AddAttributeError(req.Path, "Invalid value", s)
	}
}

// Disk validates a server's disk size in GB.
func Disk() validator.Int64 { return diskValidator{} }
