# terraform-provider-apidly

[![License: Apache-2.0](https://img.shields.io/badge/license-Apache--2.0-blue.svg)](./LICENSE)
[![CI](https://github.com/apidly-ltd/terraform-provider-apidly/actions/workflows/ci.yml/badge.svg)](https://github.com/apidly-ltd/terraform-provider-apidly/actions/workflows/ci.yml)
[![CodeQL](https://github.com/apidly-ltd/terraform-provider-apidly/actions/workflows/codeql.yml/badge.svg)](https://github.com/apidly-ltd/terraform-provider-apidly/actions/workflows/codeql.yml)
[![OpenSSF Scorecard](https://api.securityscorecards.dev/projects/github.com/apidly-ltd/terraform-provider-apidly/badge)](https://securityscorecards.dev/viewer/?uri=github.com/apidly-ltd/terraform-provider-apidly)
![Go](https://img.shields.io/badge/Go-1.26-00ADD8?logo=go&logoColor=white)
[![Docs](https://img.shields.io/badge/docs-apidly.com-informational)](https://apidly.com/docs)

> **Status:** pre-1.0. Install from the [GitHub releases](https://github.com/apidly-ltd/terraform-provider-apidly/releases); the API may still change between minor versions, and every change is listed in the [changelog](./CHANGELOG.md).

Part of [Apidly](https://apidly.com), the AI developer platform from APIDLY LTD: GPU servers and serverless inference, billed per second with no subscription.

![Apidly: build, deploy and serve AI. CLI, SDKs, MCP server and Terraform provider](./docs/apidly-banner.png)

Terraform (and OpenTofu) provider for Apidly: servers, SSH keys, volumes, serverless endpoints, your own
templates, webhooks, secrets, variable sets, scheduled actions, alerts and the budget, plus plan and template data sources, and a dry-run price quote for a server request (`apidly_server_quote`). Documentation: https://apidly.com/docs.

## Install

```hcl
terraform {
  required_providers {
    apidly = {
      source = "apidly-ltd/apidly"
    }
  }
}

provider "apidly" {
  # api_key from the APIDLY_API_KEY environment variable
}
```

The provider is not in the Terraform Registry yet. Download the zip for your platform from the [GitHub releases](https://github.com/apidly-ltd/terraform-provider-apidly/releases) (check it against the signed `SHA256SUMS` file), or build it as described below, and point Terraform at the binary with a dev override (see "Use a local build").

## Build

Needs Go 1.26 or newer (see `go.mod`).

```sh
go build -o bin/terraform-provider-apidly .
```

## Test

Every test runs against `internal/fakeapi`, an in-process stub of the public API on `127.0.0.1`. Nothing reaches a
real API (`TestMain` refuses a non-loopback `APIDLY_API_URL`) and nothing costs money.

```sh
go vet ./...
go test ./...                                                     # offline, about 2 s: client, stub and resource tests
TF_ACC=1 go test ./...                                            # plus acceptance tests through terraform on PATH (about 25 s)
TF_ACC=1 TF_ACC_TERRAFORM_PATH=$(command -v tofu) go test ./...   # the same under OpenTofu
```

- **Acceptance tests** (`internal/provider/terraform_test.go`, `acceptance_test.go`, `binary_test.go`) run only with the
  standard `TF_ACC=1` switch and never download a binary: they use `TF_ACC_TERRAFORM_PATH`, else `terraform` or `tofu`
  from `PATH`, and are skipped when neither is installed. They cover create, read, update, replace, import and delete of
  every resource and data source, an empty plan after every apply, drift made in the stub, the staff-approval wait and
  its timeout, 402 / 409 / 429 answers, `timeouts`, a server with a volume destroyed together, `deletion_protection`, and
  sensitive values.
- **`binary_test.go`** builds the provider and drives the real CLI as separate processes with a `dev_overrides` file, as
  a user would: Ctrl-C (SIGINT) in the middle of an apply, and a check that the CLI output and a `TF_LOG=TRACE` log never
  contain the API key, an `env` value or the app password inside `connection_info`.
- **Contract check.** Every answer the stub sends is checked against the OpenAPI snapshot
  (`testdata/openapi.snapshot.json`): the operation exists, the status code is documented for it, and the
  JSON body matches the response schema. `TestReplaceRulesMatchTheAPI` checks that every attribute that changes in place
  is a field of the API's PATCH body and that every replacing attribute is not.

## Use a local build (dev override)

Point Terraform at the folder holding the binary with a CLI config file, kept outside the repository:

```hcl
# dev.tfrc
provider_installation {
  dev_overrides {
    "registry.terraform.io/apidly-ltd/apidly" = "/absolute/path/to/terraform-provider-apidly/bin"
  }
  direct {}
}
```

```sh
export TF_CLI_CONFIG_FILE=/absolute/path/to/dev.tfrc
terraform validate        # no terraform init needed with an override; makes no API call
```

In the configuration, use `source = "apidly-ltd/apidly"` (the address in `main.go`) and put that address in
`dev_overrides`. Terraform prints a "development overrides are in effect" warning; that is expected.

`terraform validate` only checks the configuration against the provider's schema. `plan` and `apply` call the API set by
`APIDLY_API_URL` (default `https://apidly.com`) with `APIDLY_API_KEY`, and `apply` creates real, billed resources.

To check the HCL examples of the docs page, copy each `hcl` block into its own `.tf` file in one scratch folder (replace
nothing) and run `terraform validate` there with the override above.

## Examples

The [`examples/`](./examples) folder has per-resource and data-source examples, plus a complete setup in `examples/complete`. Full documentation: https://apidly.com/docs.

## Changelog

See [CHANGELOG.md](./CHANGELOG.md) and https://apidly.com/changelog.

## Community

Questions, ideas and things you built belong in [Discussions](https://github.com/apidly-ltd/terraform-provider-apidly/discussions). Reproducible bugs go in [Issues](https://github.com/apidly-ltd/terraform-provider-apidly/issues), and [good first issues](https://github.com/apidly-ltd/terraform-provider-apidly/labels/good%20first%20issue) are a place to start contributing. Vulnerabilities: see [SECURITY.md](./SECURITY.md), not a public thread.

## Links

- Website: https://apidly.com
- Documentation: https://apidly.com/docs
- Source: https://github.com/apidly-ltd/terraform-provider-apidly
- Issues: https://github.com/apidly-ltd/terraform-provider-apidly/issues

## Contributing and license

See [CONTRIBUTING.md](./CONTRIBUTING.md), [SECURITY.md](./SECURITY.md) and [CODE_OF_CONDUCT.md](./CODE_OF_CONDUCT.md).
Licensed under the [Apache License 2.0](./LICENSE). Copyright 2026 APIDLY LTD.

<!-- apidly-family -->
---

Part of [Apidly](https://apidly.com) by APIDLY LTD. Docs: [apidly.com/docs](https://apidly.com/docs). More open source: [CLI](https://github.com/apidly-ltd/apidly-cli) · [examples](https://github.com/apidly-ltd/apidly-examples) · [GPU benchmarks](https://github.com/apidly-ltd/apidly-gpu-benchmarks) · [LangChain, LlamaIndex, Vercel AI SDK](https://github.com/apidly-ltd/apidly-integrations) · [JavaScript SDK](https://github.com/apidly-ltd/apidly-js) · [MCP server](https://github.com/apidly-ltd/apidly-mcp) · [Python SDK](https://github.com/apidly-ltd/apidly-python) · [voice agent](https://github.com/apidly-ltd/apidly-voice-agent) · [GPU budget desk](https://github.com/apidly-ltd/gpu-budget-desk) · [n8n node](https://github.com/apidly-ltd/n8n-nodes-apidly) · [GitHub Action](https://github.com/apidly-ltd/setup-apidly).
