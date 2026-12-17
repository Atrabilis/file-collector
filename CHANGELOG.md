# Changelog

Releases follow [Semantic Versioning](https://semver.org/) since v1.0.1: `vMAJOR.MINOR.PATCH`, where MAJOR changes
break the configuration file or the output tables, MINOR adds features, and PATCH fixes bugs, dependencies or the build.
Older releases used date tags (`vYYYY.MM.DD-<topic>`, e.g. `v2026.10.13-linehold1`); they stay published but are not
part of the SemVer sequence. Note that SemVer-aware tools sort them above v1.x (they parse as major 2026), so pin
releases by exact tag.

## Unreleased

## v1.0.1 (2026-12-17)

First SemVer release. Same code as `v2026.12.17-security1`; only the version scheme changes. v1.0.0 was never
published here: it is the baseline other repositories assigned to the build that was running on the sites in
November 2026.

### Security

- `golang.org/x/text` v0.29.0 → v0.41.0 (CVE-2026-56851, CVE-2026-56852: denial of service on crafted input).
- Release workflow: the manual tag input is passed through `env:` instead of being expanded inside the `run:` script
  (script injection).
- Build toolchain: `toolchain go1.27.5` in `go.mod`. Releases were built with the exact `go` line (Go 1.25, no longer
  supported) and carried its standard-library vulnerabilities. The `go` line stays as the minimum.
