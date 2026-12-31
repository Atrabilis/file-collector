# file-collector

Reads delimited, XML and WebdynSun files from a directory and stores their rows in PostgreSQL.

Many loggers and instruments leave their data in files instead of answering queries. The collector runs once and exits:
it finds the files of an input, reads what is new and writes one row per line. A timer decides how often it runs. It
never changes the files it reads.

- **Files are described in YAML:** delimiter, dates, column types and which files to take.
- **Reads only what is new:** a file that grows is resumed where it was left, and a directory of many files is read once.
- **Safe to repeat:** a line read twice does not create a second row, and a line that is still being written waits for the
  next run.
- **Traceable rows:** each one keeps its file and line number, and optionally the line itself.
- **Metrics:** the last values can also go to Prometheus, through node_exporter.

## Table of Contents

- [Install](#install)
- [Usage](#usage)
- [Documentation](#documentation)
- [Maintainers](#maintainers)
- [Contributing](#contributing)
- [License](#license)

## Install

Download the Linux binary (`amd64` or `arm64`) of the [latest release](https://github.com/Atrabilis/file-collector/releases/latest)
and check it:

```bash
arch=amd64   # or arm64, e.g. Raspberry Pi
base=https://github.com/Atrabilis/file-collector/releases/latest/download
curl -fL --remote-name-all "$base/file-collector-linux-$arch" "$base/SHA256SUMS"
sha256sum --check --ignore-missing SHA256SUMS
sudo install -m 0755 "file-collector-linux-$arch" /usr/local/bin/file-collector
file-collector --version
```

To build it from source, see [CONTRIBUTING.md](CONTRIBUTING.md#building).

### Dependencies

None to read files and show their content. To store the rows, a PostgreSQL server; TimescaleDB is not required.

## Usage

### Look at a file

No configuration or database is needed. For `data/logger_meteo.csv`:

```text
time,temp_c,wind_ms
2026-12-31 10:00:00,21.4,3.2
2026-12-31 10:01:00,21.5,3.0
```

```bash
file-collector read --path data --glob 'logger_*.csv'
```

```text
FILE data/logger_meteo.csv
  delimiter: ","
  columns: 3
  rows: 2
  well_formed_rows: 2
  malformed_rows: 0
  header: time | temp_c | wind_ms
  preview[0]: 2026-12-31 10:00:00 | 21.4 | 3.2
  preview[1]: 2026-12-31 10:01:00 | 21.5 | 3.0
```

### Describe the input

In `config.yml`:

```yaml
inputs:
  - name: meteo
    directory: ./data
    include: ["logger_*.csv"]
    mode: growing_file              # one file that receives new lines
    state_directory: ./state        # where to remember what was read
    timestamp_column: time
    timestamp_layouts: ["2006-01-02 15:04:05"]   # Go layout: this exact date, written as in the file
```

Then check how each value is understood. Nothing is stored:

```bash
file-collector read --config config.yml
```

```text
  parse_errors: 0
  preview[0].typed: map[string]interface {}{"temp_c":21.4, "time":time.Date(2026, time.December, 31, 10, 0, 0, 0, time.UTC), "wind_ms":3.2}
```

### Store the rows

**1. Create the table** in PostgreSQL. The collector does not create it. From a clone of this repository:

```bash
psql -h 127.0.0.1 -U postgres -d postgres -f sql/readings/readings.sql
```

**2. Add the identity of the rows and the output** to the input, at the level of `name`:

```yaml
    readings:
      source: weather_station       # the data stream
      plant: example_plant
      device: logger_1
    storage:
      outputs:
        - name: local
          type: postgres_readings
          enabled: true             # outputs are off unless they say so
          postgres_readings:        # names of environment variables, not values
            host_env: PG_HOST
            port_env: PG_PORT
            user_env: PG_USER
            password_env: PG_PASSWORD
            database_env: PG_DB
```

**3. Run it** with the connection values in the environment:

```bash
export PG_HOST=127.0.0.1 PG_PORT=5432 PG_USER=postgres PG_PASSWORD=change-me PG_DB=postgres
file-collector write --config config.yml --input meteo
```

```text
  file_completed: logger_meteo.csv rows_written=2 elapsed=2ms
```

A second run finds nothing new and writes nothing.

### Run it on a schedule

`write` takes one input, so use one timer per input. A systemd template unit does it, with the name of the input after
the `@`:

```ini
# /etc/systemd/system/file-collector@.service
[Unit]
Description=Read the files of %i

[Service]
Type=oneshot
EnvironmentFile=/etc/file-collector/file-collector.env
ExecStart=/usr/local/bin/file-collector write --config /etc/file-collector/config.yml --input %i

# /etc/systemd/system/file-collector@.timer
[Unit]
Description=Read the files of %i every minute

[Timer]
OnCalendar=minutely

[Install]
WantedBy=timers.target
```

```bash
sudo systemctl enable --now file-collector@meteo.timer
```

### CLI

| Command | Meaning |
|---|---|
| `read --path <file or directory>` | Show the header and first rows, without a configuration |
| `read --config <file>` | Show the files each input takes and how their values are understood. Needs no database |
| `write --config <file> --input <name>` | Read what is new of one input and store it in its enabled outputs |
| `--version` | Print the version, the commit and the Go toolchain |

| Option | Command | Meaning |
|---|---|---|
| `--path` | `read` | File or directory. Not used with `--config` |
| `--glob` | `read` | With `--path`, only the files whose name matches, e.g. `'*power.txt'` |
| `--config` | `read`, `write` | Configuration file |
| `--input` | `read`, `write` | Name of the input. `read` shows all of them without it |
| `--preview-rows` | `read` | Rows to show per file; 3 by default |

**Exit status:** `write` ends with 1 if a file or an output failed, if the configuration is not valid, or if no file
matches; the other files and outputs are still written. Lines that cannot be read are only reported in the log, as
`skipped_row`. An unknown command ends with 2.

## Documentation

| Document | Content |
|---|---|
| [Configuration](docs/configuration.md) | Every key of the YAML file, with its default |
| [Reading modes](docs/reading-modes.md) | Which files each run takes, and what it remembers between runs |
| [Storage](docs/storage.md) | The two outputs, how values are stored, and Prometheus metrics |
| [Example](examples/config.yml) | A configuration with two inputs |
| [Changelog](CHANGELOG.md) | Changes of each version |

## Maintainers

[@Atrabilis](https://github.com/Atrabilis)

## Contributing

Questions and bug reports go in the [issues](https://github.com/Atrabilis/file-collector/issues). Pull requests are
accepted; [CONTRIBUTING.md](CONTRIBUTING.md) explains how to build and test.

## License

[MIT](LICENSE) © Angel Andrade
