# Changelog

All notable changes to this project are listed here. The format follows [Keep a Changelog](https://keepachangelog.com/en/1.1.0/).
Release notes for every published build are also on https://apidly.com/changelog.

## [Unreleased]

- Clearer wording in the resource and data source documentation.
- Spending-limit wording (checked every minute) in the budget and endpoint docs, simpler wording for the server hold and term end.

## [0.1.0] - 2026-12-04

- Documentation: contributing guide (bug reports, proposing changes, coding style, test policy), status note and CodeQL / OpenSSF Scorecard badges in the README.
- Synced with the Apidly monorepo: `apidly_gpus` and `apidly_regions` data sources, the full `apidly_plans` filter set, `apidly_registry` example, registry docs generated from the schema (`internal/docgen`, `cmd`) with a sync test, a schema best-practice audit test, and monthly spending limit wording (spending is checked every minute).

## [0.1]

- Initial public release of the source in this repository (Apidly Terraform provider), licensed under the Apache License 2.0.
- Continuous integration, issue and pull request templates, and weekly dependency updates.
