# Changelog

Releases follow [Semantic Versioning](https://semver.org/) since v1.0.1: `vMAJOR.MINOR.PATCH`, where MAJOR changes
break the configuration file or the output tables, MINOR adds features, and PATCH fixes bugs, dependencies or the build.
Older releases used date tags (`vYYYY.MM.DD-<topic>`, e.g. `v2026.10.13-linehold1`); they stay published but are not
part of the SemVer sequence. Note that SemVer-aware tools sort them above v1.x (they parse as major 2026), so pin
releases by exact tag.

## Unreleased

### Added

- Keys that the collector does not know, such as a misspelled `delimeter`, are reported with their line by `read` and `write`. They are still ignored.
- `docs/configuration.md` lists the values each key accepts. A test fails when a key is not documented.

### Changed

- `readings.source` must have only lowercase letters, digits and underscores, because the names of partitions are built from it.
- `path` inside `columns` is no longer a known key; it never had any effect.

- README rewritten in English after the [Standard Readme](https://github.com/RichardLitt/standard-readme) specification. The reference moved to `docs/configuration.md`, `docs/reading-modes.md` and `docs/storage.md`, with the keys that were not documented, and building and testing to `CONTRIBUTING.md`.
- `config/config.yml` is now `examples/config.yml`, with two generic inputs.

### Fixed

- A NaN or an empty cell in the last row made the run fail when its column was exported to Prometheus: the rows were stored, but the metric kept the previous value and `growing_file` read the same lines again. It is now exported as `NaN`, with the time of the row.

## v1.2.1 (2026-12-29)

### Fixed

- `postgres_readings`: a row read again with the same content no longer locks the stored one. `ON CONFLICT DO UPDATE` locks the existing row even when its `WHERE` discards the update, and each lock goes to the WAL, so modes that read whole files again (`last_n_files`, `latest`, a file that grows in `new_files`) wrote far more WAL than data. Identical rows are now filtered out before the `INSERT`, with one key lookup per row. What is stored does not change.

## v1.2.0 (2026-12-24)

### Added

- `new_files` mode: reads only the files this output has not read yet, oldest first. Each output keeps, in `state_directory` (required for this mode), the name, size and modification time of every file it wrote (`<hash>.files.json`, next to the `growing_file` state); a file whose size or modification time changes is read again, and a zero-byte file is recorded without reading it. The state is loaded into memory at the start of the run and written atomically every 30 seconds and at the end, so a run that stops early only reads again the files since the last save; losing the state file only means reading the files again. Entries of files that are no longer listed are dropped. Optional `modified_since` (RFC 3339 or `YYYY-MM-DD`) ignores older files, e.g. to start on a directory whose history is already loaded. A run with nothing new does not connect to the database.

### Changed

- Files are stat'ed once when sorted by modification time (it was twice per comparison); the order is the same.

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
