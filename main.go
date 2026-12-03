// Command terraform-provider-apidly is the Terraform provider for Apidly Cloud.
package main

import (
	"context"
	"flag"
	"log"

	"github.com/hashicorp/terraform-plugin-framework/providerserver"

	"github.com/apidly-ltd/terraform-provider-apidly/internal/provider"
)

// registryAddress is the provider's source address on the public Terraform Registry (and OpenTofu Registry).
const registryAddress = "registry.terraform.io/apidly-ltd/apidly"

// version is provider.Version; a development build may override it with -ldflags "-X main.version=...".
var version = provider.Version

func main() {
	var debug bool
	flag.BoolVar(&debug, "debug", false, "run the provider with support for debuggers")
	flag.Parse()

	err := providerserver.Serve(context.Background(), provider.New(version), providerserver.ServeOpts{
		Address: registryAddress,
		Debug:   debug,
	})
	if err != nil {
		log.Fatal(err.Error())
	}
}
