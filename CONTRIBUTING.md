# Contributing to terraform-provider-apidly

Thanks for helping. Bug reports, fixes, tests and documentation improvements are welcome.

## Report a bug

Open an issue at https://github.com/apidly-ltd/terraform-provider-apidly/issues using the bug report form. Include the version, what you ran,
what you expected and what happened, with a minimal reproduction. Do not include API keys, tokens or personal data.
Security problems go to hello@apidly.com instead; see [SECURITY.md](./SECURITY.md).

## Propose a change

Open an issue (feature request form) first for anything bigger than a small fix, so we can agree on the approach. Small fixes
can go straight to a pull request.

## Build and set up

Needs Go 1.26 or newer (see `go.mod`). `go build -o bin/terraform-provider-apidly .`

1. Fork the repository and create a branch.
2. Set up: `go version` (Go 1.26 or newer, see `go.mod`)
3. Make the change, with tests.
4. Run the checks: `go vet ./...` and `go test ./...` (offline, against an in-process stub; no real API or spend)
5. Open a pull request using the template. CI (tests, CodeQL, OpenSSF Scorecard) runs on every pull request and on `main`; it must pass before a merge.

## Coding style

`gofmt` formatting and `go vet` clean. Standard Go conventions; keep resource schemas consistent with the API snapshot in `testdata/`.

## Test policy

Every bug fix and every new feature must come with an automated test that fails without the change. Tests run offline and
must never call the real API, spend money or need a real key. The repository's test suite must pass before a change is merged,
and CI runs it on each pull request and each push to `main`.

## Releases

Each release is tagged with its version and listed in [CHANGELOG.md](./CHANGELOG.md); the release notes name the changes and
any fixed vulnerabilities. Builds are published at https://apidly.com/downloads with a checksum list.

## Licence and conduct

By contributing you agree that your contribution is licensed under the Apache License 2.0 (see [LICENSE](./LICENSE)), and
you agree to follow the [Code of Conduct](./CODE_OF_CONDUCT.md).
