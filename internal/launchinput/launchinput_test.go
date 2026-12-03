package launchinput

import (
	"context"
	"encoding/json"
	"os"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

// The catalogue of wrong launch inputs (testdata/launch-input-cases.json) is read by the API, the CLI, the MCP server
// and this provider: each is refused at plan time with the API's sentence.

type catalogueCase struct {
	Name     string         `json:"name"`
	Input    map[string]any `json:"input"`
	Expected any            `json:"expected"`
	Skip     []string       `json:"skip"`
}

func expand(v any) any {
	switch t := v.(type) {
	case []any:
		out := make([]any, len(t))
		for i, x := range t {
			out[i] = expand(x)
		}
		return out
	case map[string]any:
		if r, ok := t["$repeat"].([]any); ok {
			return strings.Repeat(r[0].(string), int(r[1].(float64)))
		}
		if c, ok := t["$concat"].([]any); ok {
			var b strings.Builder
			for _, p := range c {
				b.WriteString(expand(p).(string))
			}
			return b.String()
		}
		if n, ok := t["$numbered"].([]any); ok {
			out := map[string]any{}
			for i := 0; i < int(n[1].(float64)); i++ {
				out[n[0].(string)+itoa(i)] = "x"
			}
			return out
		}
		out := map[string]any{}
		for k, x := range t {
			if strings.HasPrefix(k, "$repeat:") {
				parts := strings.SplitN(k, ":", 3)
				n := 0
				for _, d := range parts[2] {
					n = n*10 + int(d-'0')
				}
				k = strings.Repeat(parts[1], n)
			}
			out[k] = expand(x)
		}
		return out
	}
	return v
}

func itoa(i int) string {
	if i == 0 {
		return "0"
	}
	s := ""
	for ; i > 0; i /= 10 {
		s = string(rune('0'+i%10)) + s
	}
	return s
}

func loadCases(t *testing.T) []catalogueCase {
	t.Helper()
	raw, err := os.ReadFile("../../testdata/launch-input-cases.json")
	if err != nil {
		t.Fatal(err)
	}
	var file struct {
		Cases []catalogueCase `json:"cases"`
	}
	if err := json.Unmarshal(raw, &file); err != nil {
		t.Fatal(err)
	}
	var out []catalogueCase
	for _, c := range file.Cases {
		skipped := false
		for _, s := range c.Skip {
			skipped = skipped || s == "go"
		}
		if !skipped {
			c.Input = expand(c.Input).(map[string]any)
			c.Expected = expand(c.Expected)
			out = append(out, c)
		}
	}
	return out
}

func strMap(v any) map[string]string {
	out := map[string]string{}
	for k, x := range v.(map[string]any) {
		out[k] = x.(string)
	}
	return out
}

// first runs every validator the input has a field for, as plan would, and returns the first sentence.
func first(t *testing.T, in map[string]any) string {
	t.Helper()
	ctx := context.Background()
	var diags diag.Diagnostics
	if v, ok := in["image"].(string); ok {
		resp := &validator.StringResponse{}
		Image().ValidateString(ctx, validator.StringRequest{ConfigValue: types.StringValue(v)}, resp)
		diags.Append(resp.Diagnostics...)
	}
	if v, ok := in["tag"].(string); ok {
		resp := &validator.StringResponse{}
		Tag().ValidateString(ctx, validator.StringRequest{ConfigValue: types.StringValue(v)}, resp)
		diags.Append(resp.Diagnostics...)
	}
	if v, ok := in["args"].(string); ok {
		resp := &validator.StringResponse{}
		Args().ValidateString(ctx, validator.StringRequest{ConfigValue: types.StringValue(v)}, resp)
		diags.Append(resp.Diagnostics...)
	}
	if v, ok := in["label"].(string); ok {
		resp := &validator.StringResponse{}
		Label().ValidateString(ctx, validator.StringRequest{ConfigValue: types.StringValue(v)}, resp)
		diags.Append(resp.Diagnostics...)
	}
	if v, ok := in["diskGb"].(float64); ok {
		resp := &validator.Int64Response{}
		Disk().ValidateInt64(ctx, validator.Int64Request{ConfigValue: types.Int64Value(int64(v))}, resp)
		diags.Append(resp.Diagnostics...)
	}
	if v, ok := in["env"]; ok {
		elems := map[string]attr.Value{}
		for k, x := range strMap(v) {
			elems[k] = types.StringValue(x)
		}
		resp := &validator.MapResponse{}
		Env().ValidateMap(ctx, validator.MapRequest{ConfigValue: types.MapValueMust(types.StringType, elems)}, resp)
		diags.Append(resp.Diagnostics...)
	}
	if v, ok := in["ports"].([]any); ok {
		objType := types.ObjectType{AttrTypes: map[string]attr.Type{"port": types.Int64Type, "protocol": types.StringType}}
		var rows []attr.Value
		for _, r := range v {
			row := r.(map[string]any)
			proto := types.StringNull()
			if p, ok := row["protocol"].(string); ok {
				proto = types.StringValue(p)
			}
			rows = append(rows, types.ObjectValueMust(objType.AttrTypes, map[string]attr.Value{
				"port": types.Int64Value(int64(row["port"].(float64))), "protocol": proto,
			}))
		}
		resp := &validator.ListResponse{}
		Ports().ValidateList(ctx, validator.ListRequest{ConfigValue: types.ListValueMust(objType, rows)}, resp)
		diags.Append(resp.Diagnostics...)
	}
	if len(diags) == 0 {
		return ""
	}
	return diags[0].Detail()
}

func TestCatalogue(t *testing.T) {
	cases := loadCases(t)
	if len(cases) < 35 {
		t.Fatalf("catalogue has %d cases", len(cases))
	}
	for _, c := range cases {
		t.Run(c.Name, func(t *testing.T) {
			got := first(t, c.Input)
			if got != c.Expected.(string) {
				t.Fatalf("got %q, want %q", got, c.Expected)
			}
		})
	}
}

func TestCatalogueAcceptedImages(t *testing.T) {
	raw, err := os.ReadFile("../../testdata/launch-input-cases.json")
	if err != nil {
		t.Fatal(err)
	}
	var file struct {
		AcceptedImages []string `json:"acceptedImages"`
	}
	if err := json.Unmarshal(raw, &file); err != nil || len(file.AcceptedImages) < 3 {
		t.Fatalf("accepted images: %v %v", file.AcceptedImages, err)
	}
	for _, image := range file.AcceptedImages {
		if p := ImageProblem(image); p != "" {
			t.Fatalf("%q refused: %s", image, p)
		}
	}
}

func TestRightInputsPass(t *testing.T) {
	for _, s := range []string{
		ImageSentence("nvcr.io/nvidia/pytorch"), ImageSentence("localhost:5000/team/app"), ImageSentence("ubuntu"),
		TagSentence("24.01-py3"), TagSentence("latest"), TagSentence("sha256:" + strings.Repeat("a", 64)),
		EnvSentence("http_proxy", "a"), EnvSentence("HTTP_PROXY", "a"),
	} {
		if s != "" {
			t.Fatalf("a right input was refused: %q", s)
		}
	}
	if got := ArgsSentences("--x 'a;b' $(id)"); len(got) != 0 {
		t.Fatalf("arguments refused: %v", got)
	}
	if got := PortSentences([]Port{{80, "tcp"}, {80, "udp"}}); len(got) != 0 {
		t.Fatalf("ports refused: %v", got)
	}
}
