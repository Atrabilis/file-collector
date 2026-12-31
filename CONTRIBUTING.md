# Contributing

Questions and bug reports go in the [issues](https://github.com/Atrabilis/file-collector/issues). For a bug, include the
output of `file-collector --version`, the input of the configuration, and a few lines of a file that shows the problem,
without data that should stay private.

Pull requests are accepted. Before opening one:

- run the [tests](#testing); a change of behavior comes with a test;
- update the [documentation](README.md#documentation) if the change alters how the collector is configured or used;
- describe it in [CHANGELOG.md](CHANGELOG.md).

## Building

With the Go version of [`go.mod`](go.mod) or later:

```bash
go build -o file-collector ./cmd/file-collector
```

A binary built this way reports `dev+<commit>` as its version. Releases follow [Semantic Versioning](https://semver.org/):
pushing a tag `vX.Y.Z` runs the [release workflow](.github/workflows/release.yml), which tests, builds and publishes the
binaries.

## Testing

```bash
go vet ./...
go test ./...
```

`cmd/file-collector/e2e_test.go` builds the binary and runs `write` as a timer does, over files in a temporary directory
and a real PostgreSQL, and checks the rows. It covers a logger file that grows, daily files read again, WebdynSun files
and the outputs. It is skipped unless `FILE_COLLECTOR_E2E_PG` points to a PostgreSQL server:

```bash
docker run -d --rm --name fc-e2e-pg -e POSTGRES_PASSWORD=e2e -p 127.0.0.1:55433:5432 postgres:17.9
FILE_COLLECTOR_E2E_PG=postgres://postgres:e2e@127.0.0.1:55433/postgres go test ./cmd/file-collector
docker stop fc-e2e-pg
```

CI starts PostgreSQL as a service and publishes the coverage of the tests and the binary in the summary of the job.
