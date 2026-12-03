package provider

import (
	"strings"
	"testing"

	"github.com/apidly-ltd/terraform-provider-apidly/internal/client"
)

// A request closed because of what the template chose says what to change, in words, with the reason code.
func TestDeploymentFailureNamesWhatToChange(t *testing.T) {
	for reason, want := range map[string]string{
		"command_not_found":    "start command was not found",
		"wrong_cpu_type":       "linux/amd64",
		"image_tag_not_found":  "check the tag",
		"image_not_found":      "check the image name",
		"entry_not_executable": "not allowed to run",
		"disk_too_small":       "larger disk_gb",
	} {
		r := reason
		got := deploymentFailure(&client.Deployment{ID: "dep_1", Status: "failed", Reason: &r})
		if !strings.Contains(got, want) || !strings.Contains(got, "(reason "+reason+")") {
			t.Errorf("%s: %q lacks %q", reason, got, want)
		}
	}
}
