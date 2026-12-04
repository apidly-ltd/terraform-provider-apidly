package provider

import (
	"context"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/resource"
)

// Best-practice audit over every resource: it can be imported, it has a computed id and every credential-like
// attribute is Sensitive.
func TestResourceSchemaAudit(t *testing.T) {
	ctx := context.Background()
	for _, mk := range (&apidlyProvider{}).Resources(ctx) {
		r := mk()
		var md resource.MetadataResponse
		r.Metadata(ctx, resource.MetadataRequest{ProviderTypeName: "apidly"}, &md)
		name := md.TypeName
		if _, ok := r.(resource.ResourceWithImportState); !ok {
			t.Errorf("%s does not support terraform import", name)
		}
		var sr resource.SchemaResponse
		r.Schema(ctx, resource.SchemaRequest{}, &sr)
		id, ok := sr.Schema.Attributes["id"]
		if !ok || !id.IsComputed() {
			t.Errorf("%s needs a computed id", name)
		}
		for attr, a := range sr.Schema.Attributes {
			if isCredentialName(attr) && !a.IsSensitive() {
				t.Errorf("%s.%s looks like a credential but is not Sensitive", name, attr)
			}
		}
	}
}

// Credential-like names that must be Sensitive; names ending in _last4, _hint, _keys, _secret (a reference to a
// stored secret by name) or _version are metadata and exempt.
func isCredentialName(n string) bool {
	for _, ok := range []string{"_last4", "_hint", "_keys", "_secret", "_version"} {
		if strings.HasSuffix(n, ok) {
			return false
		}
	}
	for _, bad := range []string{"token", "password", "secret", "private_key", "api_key", "connection_info"} {
		if strings.Contains(n, bad) {
			return true
		}
	}
	return false
}
