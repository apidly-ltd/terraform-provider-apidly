# Changelog

All notable changes to this project are listed here. The format follows [Keep a Changelog](https://keepachangelog.com/en/1.1.0/).
Release notes for every published build are also on https://apidly.com/changelog.

## [Unreleased]

- Neutral hosting tiers: `hosting` is now `enhanced` or `standard`. The previous values are still accepted and show no change in a plan. New `warmup_check` block on `apidly_endpoint`; `gchat` webhook format. OpenAPI test snapshot refreshed.
- New resource `apidly_api_key`: API keys with a monthly spending limit, changed in place; the secret is kept in the state.
- New data source `apidly_budget_status`: this month's spend against the budget, for `check` blocks and preconditions.
- Security: docs-generator dependency goldmark updated to 1.7.17 (fixes GO-2026-5320, a documentation-tooling dependency that is not part of the shipped provider).
- Product name in package descriptions and docs is now plain "Apidly"
- Clearer description of virtual-machine servers.
- Clearer wording in the resource and data source documentation.
- Spending-limit wording (checked every minute) in the budget and endpoint docs, simpler wording for the server hold and term end.

## [0.1.0] - 2026-12-04

- Documentation: contributing guide (bug reports, proposing changes, coding style, test policy), status note and CodeQL / OpenSSF Scorecard badges in the README.
- ## [0.1]

- Initial public release of the source in this repository (Apidly Terraform provider), licensed under the Apache License 2.0.
- Continuous integration, issue and pull request templates, and weekly dependency updates.
