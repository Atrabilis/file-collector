# Changelog

Releases follow [Semantic Versioning](https://semver.org/) since v1.0.1: `vMAJOR.MINOR.PATCH`, where MAJOR changes
break the configuration file or the output tables, MINOR adds features, and PATCH fixes bugs, dependencies or the build.
Older releases used date tags (`vYYYY.MM.DD-<topic>`, e.g. `v2026.10.13-linehold1`); they stay published but are not
part of the SemVer sequence. Note that SemVer-aware tools sort them above v1.x (they parse as major 2026), so pin
releases by exact tag.

## v1.1.0 (2026-12-23)

### Added

- `postgres_readings` output: writes every line (every file for XML) to a generic readings table keyed by `(source, plant, device, subdevice, ts, record_key)` with the values in a JSONB payload, as documented in `sql/readings/readings.sql`. It checks the table against that contract at startup. Rows are identified by a new per-input `readings` block (`source`, `plant`, optional `device`, `subdevice_column`, `record_key` and `raw`). `subdevice_column` also works with XML fields; columns without a name (from a trailing delimiter) are left out of the payload. A row read again with the same content is left untouched; a changed one is replaced and gets a new `ingested_at`.

- `-version` (also `--version` and `version`): prints the version, the commit and the Go toolchain. It comes from the build label (`-X main.version`, the release tag) and the commit Go stores in the binary; a plain build reports `dev+<commit>`.
- CI: `security` workflow on every push and pull request with pinned scanners: gitleaks (new commits), Semgrep `p/default`, Trivy (dependencies, misconfigurations, licenses) and govulncheck. Any finding fails the check, except vulnerabilities without a fixed version (only reported) and permissive licenses (only restricted or forbidden ones fail).

### Changed

- `write` writes to every enabled output of the input, in config order, instead of only the first enabled `timescaledb` one. Each output keeps its own `growing_file` state (existing state files keep their names), and one that fails does not stop the others; the command still fails if any output failed. With no enabled output the error is now `has no enabled output`.

- Release assets: one `SHA256SUMS` for both binaries (was one `.sha256` file per binary) and an SPDX SBOM (`sbom.spdx.json`). Binaries are built with the tag as their version, and the release fails if `-version` does not report it.
- Workflows reference actions by commit SHA instead of mutable tags, and run with read-only permissions unless they publish.
- The SHA-1 that names the resume state files is marked as a non-security use for Semgrep; the file names do not change.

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
