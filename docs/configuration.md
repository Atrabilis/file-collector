# Configuration

Reference of the YAML file given with `--config`. There is a short example in the [README](../README.md#usage) and a
longer one in [`examples/config.yml`](../examples/config.yml).

The file has one key, `inputs`, with a list of inputs. The whole file is validated before reading anything, also for
`read`: one invalid input stops them all. Check a new input with `file-collector read --config config.yml`.

In the tables, **Values** lists everything a key accepts. A key without a default, and not marked as required, can be left
out. Keys that the collector does not know are ignored, with a warning:

```text
WARNING: config.yml line 4: unknown key "delimeter" in "inputs"; it is ignored
```

- [Which files](#which-files)
- [Lines and columns](#lines-and-columns)
- [Timestamps](#timestamps)
- [`columns`](#columns)
- [File types](#file-types)
- [`readings`](#readings)
- [`storage`](#storage)
- [`prometheus_textfile`](#prometheus_textfile)

## Which files

| Key | Values | Default | Meaning |
|---|---|---|---|
| `name` | text | | Name of the input, used with `--input`. Required |
| `directory` | path | | Where the files are. Subdirectories are not read. Required |
| `include` | list of patterns, with `*`, `?` and `[a-z]` | | List of patterns the file name must match, e.g. `"*_power.txt"`. Required |
| `exclude` | list of patterns | | List of patterns for the files to leave out, among the included ones |
| `mode` | `growing_file`, `new_files`, `last_n_files`, `latest`, `all` | `all` | Which files each run reads. See [Reading modes](reading-modes.md) |
| `last_n_files` | 1 or more | | How many files, in the mode of that name. Required there |
| `replay_lines` | 1 or more | `5` | Lines read again in each run of `growing_file` |
| `modified_since` | date (`2026-12-21`) or RFC 3339 time | | Only in `new_files`: leaves out files modified before this moment. A date means midnight UTC |
| `state_directory` | path | `~/.local/state/file-collector` | Where `growing_file` and `new_files` remember what they read. Required in `new_files` |
| `concurrency` | 1 or more | `1` | Files read at the same time. Only in mode `all` with a `timescaledb` output |

## Lines and columns

| Key | Values | Default | Meaning |
|---|---|---|---|
| `file_type` | `tabular`, `xml`, `webdynsun` | `tabular` | Format of the files; `columnar` is an old name for `tabular`. See [File types](#file-types) |
| `delimiter` | one character | detected | Without it, the most frequent of `;`, `,`, tab and `\|` in the header |
| `decimal_comma` | `true`, `false` | `false` | Numbers use a comma for decimals |
| `skip_lines` | 0 or more | `0` | Lines to skip before the header |
| `header_columns` | list of texts | | Names of the columns, for files without a header line |

A line is skipped, and reported as `skipped_row`, when it has more or fewer columns than the header, contains NUL bytes,
or its timestamp cannot be read.

Quotes around a value are removed, but a delimiter inside quotes still splits it: `"a,b"` counts as two columns.

## Timestamps

| Key | Values | Default | Meaning |
|---|---|---|---|
| `timestamp_column` | text | | Column with the time of the row. Required |
| `timestamp_source_columns` | list of texts | | Columns that form the time together, e.g. `[Date, Time]`. They are joined with a space, and `timestamp_column` is then a new name that must not be in the file |
| `timestamp_layouts` | list of [Go layouts](https://pkg.go.dev/time#pkg-constants) | `2006_01_02 15:04:05` and RFC 3339 | Formats to try. A layout is the date *2 January 2006, 15:04:05* written as the file writes dates. Required with `timestamp_source_columns` |
| `timestamp_timezone` | [IANA name](https://en.wikipedia.org/wiki/List_of_tz_database_time_zones) | `UTC` | Zone of times that do not carry one, e.g. `America/Santiago` |

| In the file | Layout |
|---|---|
| `2026-12-31 10:00:00` | `2006-01-02 15:04:05` |
| `31.12.2026 10:00:00` | `02.01.2006 15:04:05` |
| `12/31/2026 3:04 PM` | `01/02/2006 3:04 PM` |

## `columns`

Type of the columns, by their name in the file:

```yaml
columns:
  serial: {type: string}
  cycles: {type: int64}
```

| Type | Content |
|---|---|
| `float64` | Number |
| `int64` | Whole number; decimals are cut off |
| `string` | Text |
| `bool` | `true`, `t`, `1`, `yes`, `y`, `on`, or `false`, `f`, `0`, `no`, `n`, `off`, in any case |
| `timestamp` | Time, with `timestamp_layouts` |
| `json`, `jsonb` | JSON text, stored as JSON by `postgres_readings` |

A column that is not listed takes the first type that fits its value: time, number, boolean or text. **Declare text
columns as `string` if they can hold a value such as `N` or `on`,** which would otherwise become a boolean. A value that
does not fit its declared type is kept as text.

## File types

### `tabular`

Delimited text. For example, a Campbell Scientific logger file (TOA5) starts with one line about the logger, followed by
names, units and processing:

```yaml
file_type: tabular
skip_lines: 1                 # the line about the logger
delimiter: ","
timestamp_column: TIMESTAMP
timestamp_layouts: ["2006-01-02 15:04:05"]
```

The two lines after the names have no timestamp, so they are skipped.

### `xml`

Each file is one row, made of the ones listed in `fields`:

```yaml
file_type: xml
timestamp_column: measured_at
timestamp_layouts: ["2006-01-02T15:04:05"]
xml:
  fields:
    - {name: measured_at, path: Test.Date, type: timestamp}
    - {name: module, path: Test.Module@serial, type: string}
    - {name: points, path: Test.Curve.Point, type: json}
```

All the keys of a field are required:

| Key | Values | Meaning |
|---|---|---|
| `name` | text | Name of the field |
| `path` | text | Elements from the root, separated by dots. `@name` at the end takes an attribute |
| `type` | any of [`columns`](#columns) | Type of the value |

When a path matches several elements, `json`, `jsonb` and `string` keep all of them as a JSON list, and the other types
take the first. Fields that are not in the file are left out.

### `webdynsun`

Files of WebdynSun gateways, plain or compressed (`.gz`), which list one inverter after another. `header_columns` is
required, and the delimiter is `;` unless set.

| Key of `webdynsun` | Values | Default | Meaning |
|---|---|---|---|
| `address_column` | text | `addr` | Name for the address of the inverter, taken from the start of its block and added to each row |
| `type_column` | text | | Name for the type of the inverter. Not added when it is empty |

Lines that cannot be read are skipped without a message.

## `readings`

Identity of the rows. Required by the `postgres_readings` output.

| Key | Values | Default | Meaning |
|---|---|---|---|
| `source` | lowercase letters, digits and `_` | | Data stream the rows belong to, e.g. `weather_station`. The limit on the characters is because the names of [partitions](storage.md#postgres_readings) are built from it. Required |
| `plant` | text | | Site the files come from. Required |
| `device` | text | the file name | Device the rows come from |
| `subdevice_column` | text | | Column whose value identifies a part of the device, e.g. the address of an inverter |
| `record_key` | `""`, `line_number` | `""` | `line_number` keeps lines that repeat a timestamp as separate rows. With `""`, the last one wins |
| `raw` | `true`, `false` | `false` | Store also the line as read. Not available for `xml` |

## `storage`

`storage` has one key, `outputs`, with a list of outputs. `write` sends the rows to all the enabled ones.

| Key | Values | Default | Meaning |
|---|---|---|---|
| `name` | text | | Name shown in the log. Required |
| `type` | `postgres_readings`, `timescaledb` | | How the rows are laid out. See [Storage](storage.md). Required |
| `enabled` | `true`, `false` | `false` | **Outputs are off unless this is `true`** |
| `postgres_readings` or `timescaledb` | block | | Settings, in a block with the name of the type |

Settings of the block:

| Key | Values | Default | Meaning |
|---|---|---|---|
| `host`, `port`, `user`, `password`, `database` | text; `port`: 1 to 65535 | | Connection values |
| `host_env`, `port_env`, `user_env`, `password_env`, `database_env` | name of a variable | | The same, as names of environment variables. Each value needs one of the two forms; use this one for the password |
| `schema` | text | `bronze` in `postgres_readings` | Schema of the table. Required in `timescaledb` |
| `table` | text | `readings` in `postgres_readings` | Table. Required in `timescaledb` |
| `sslmode` | `disable`, `allow`, `prefer`, `require`, `verify-ca`, `verify-full` | `disable` | TLS mode of PostgreSQL. Use `require` or stricter when the server is not in a trusted network |
| `batch_size` | 1 or more | `1000`; `5000` in `timescaledb` | Rows per `INSERT` |
| `on_conflict` | `do_update`, `do_nothing` | `do_update` | Only in `timescaledb`: what to do with a row that already exists. See [Storage](storage.md#timescaledb) |

## `prometheus_textfile`

Writes values of the last row read to a file for the
[textfile collector](https://github.com/prometheus/node_exporter#textfile-collector) of node_exporter:

```yaml
prometheus_textfile:
  enabled: true
  directory: /var/lib/node_exporter/textfile_collector
  metrics:
    - name: weather_temperature_celsius
      help: Latest air temperature.
      value_column: temp_c
      labels: {plant: example_plant}
      timestamp_metric_name: weather_sample_timestamp_seconds
```

| Key | Values | Default | Meaning |
|---|---|---|---|
| `enabled` | `true`, `false` | `false` | `true` writes the file |
| `directory` | path | | Directory that node_exporter reads. Required |
| `file_name` | text | `<name of the input>.prom` | File to write |
| `metrics` | list | | List of metrics; at least one |

Each metric:

| Key | Values | Default | Meaning |
|---|---|---|---|
| `name` | text | | Name of the metric. Required |
| `help` | text | | Description |
| `type` | `gauge` | `gauge` | Type of the metric |
| `value_column` | text | | Column with the value, by its name in the file. Required |
| `labels` | map of texts | | Labels with fixed values |
| `timestamp_metric_name` | text | | Another metric with the time of the row, to detect old data |
| `timestamp_metric_help` | text | | Description of that metric |

See [Prometheus metrics](storage.md#prometheus-metrics) for when the file is written.
