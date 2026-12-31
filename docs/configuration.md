# Configuration

Reference of the YAML file given with `--config`. There is a short example in the [README](../README.md#usage) and a
longer one in [`examples/config.yml`](../examples/config.yml).

The file has one key, `inputs`, with a list of inputs. The whole file is validated before reading anything, also for
`read`: one invalid input stops them all. Keys that the collector does not know are ignored without a warning, so check a
new input with `file-collector read --config config.yml`.

- [Which files](#which-files)
- [Lines and columns](#lines-and-columns)
- [Timestamps](#timestamps)
- [`columns`](#columns)
- [File types](#file-types)
- [`readings`](#readings)
- [`storage`](#storage)
- [`prometheus_textfile`](#prometheus_textfile)

## Which files

| Key | Default | Meaning |
|---|---|---|
| `name` | | Name of the input, used with `--input`. Required |
| `directory` | | Where the files are. Subdirectories are not read. Required |
| `include` | | List of patterns the file name must match, e.g. `"*_power.txt"`. Required |
| `exclude` | | List of patterns for the files to leave out, among the included ones |
| `mode` | `all` | `growing_file`, `new_files`, `last_n_files`, `latest` or `all`. See [Reading modes](reading-modes.md) |
| `last_n_files` | | How many files, in the mode of that name. Required there |
| `replay_lines` | `5` | Lines read again in each run of `growing_file`. `0` also means 5 |
| `modified_since` | | Only in `new_files`: leaves out files modified before this date (`2026-12-21`, midnight UTC) or time (RFC 3339) |
| `state_directory` | `~/.local/state/file-collector` | Where `growing_file` and `new_files` remember what they read. Required in `new_files` |
| `concurrency` | `1` | Files read at the same time. Only in mode `all` with a `timescaledb` output |

## Lines and columns

| Key | Default | Meaning |
|---|---|---|
| `file_type` | `tabular` | `tabular`, `xml` or `webdynsun`. See [File types](#file-types) |
| `delimiter` | detected | One character. Without it, the most frequent of `;`, `,`, tab and `\|` in the header |
| `decimal_comma` | `false` | Numbers use a comma for decimals |
| `skip_lines` | `0` | Lines to skip before the header |
| `header_columns` | | Names of the columns, for files without a header line |

A line is skipped, and reported as `skipped_row`, when it has more or fewer columns than the header, contains NUL bytes,
or its timestamp cannot be read.

Quotes around a value are removed, but a delimiter inside quotes still splits it: `"a,b"` counts as two columns.

## Timestamps

| Key | Default | Meaning |
|---|---|---|
| `timestamp_column` | | Column with the time of the row. Required |
| `timestamp_source_columns` | | Columns that form the time together, e.g. `[Date, Time]`. They are joined with a space, and `timestamp_column` is then a new name that must not be in the file |
| `timestamp_layouts` | `2006_01_02 15:04:05` and RFC 3339 | Formats to try, as [Go layouts](https://pkg.go.dev/time#pkg-constants): the date *2 January 2006, 15:04:05* written as the file writes dates. Required with `timestamp_source_columns` |
| `timestamp_timezone` | `UTC` | Zone of times that do not carry one, e.g. `America/Santiago` |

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

Each file is one row, made of the listed fields:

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

| Key | Meaning |
|---|---|
| `name` | Name of the field |
| `path` | Elements from the root, separated by dots. `@name` at the end takes an attribute |
| `type` | One of the types of [`columns`](#columns) |

When a path matches several elements, `json`, `jsonb` and `string` keep all of them as a JSON list, and the other types
take the first. Fields that are not in the file are left out.

### `webdynsun`

Files of WebdynSun gateways, plain or compressed (`.gz`), which list one inverter after another. `header_columns` is
required, and the delimiter is `;` unless set.

| Key of `webdynsun` | Default | Meaning |
|---|---|---|
| `address_column` | `addr` | Name for the address of the inverter, taken from the start of its block and added to each row |
| `type_column` | | Name for the type of the inverter. Not added when it is empty |

Lines that cannot be read are skipped without a message.

## `readings`

Identity of the rows. Required by the `postgres_readings` output.

| Key | Default | Meaning |
|---|---|---|
| `source` | | Data stream the rows belong to. Required |
| `plant` | | Site the files come from. Required |
| `device` | the file name | Device the rows come from |
| `subdevice_column` | | Column whose value identifies a part of the device, e.g. the address of an inverter |
| `record_key` | `""` | `line_number` keeps lines that repeat a timestamp as separate rows. With `""`, the last one wins |
| `raw` | `false` | Store also the line as read. Not available for `xml` |

## `storage`

`storage.outputs` is a list, and `write` sends the rows to all the enabled ones. What each output writes is in
[Storage](storage.md).

| Key | Default | Meaning |
|---|---|---|
| `name` | | Name shown in the log. Required |
| `type` | | `postgres_readings` or `timescaledb`. Required |
| `enabled` | `false` | **Outputs are off unless this is `true`** |
| `postgres_readings` or `timescaledb` | | Settings, in a block with the name of the type |

Settings of the block:

| Key | Default | Meaning |
|---|---|---|
| `host`, `port`, `user`, `password`, `database` | | Connection values |
| `host_env`, `port_env`, `user_env`, `password_env`, `database_env` | | The same, as names of environment variables. Each value needs one of the two forms; use this one for the password |
| `schema` | `bronze` in `postgres_readings` | Schema of the table. Required in `timescaledb` |
| `table` | `readings` in `postgres_readings` | Table. Required in `timescaledb` |
| `sslmode` | `disable` | TLS mode of PostgreSQL. Use `require` or stricter when the server is not in a trusted network |
| `batch_size` | `1000`; `5000` in `timescaledb` | Rows per `INSERT` |
| `on_conflict` | `do_update` | Only in `timescaledb`: `do_update` or `do_nothing`. See [Storage](storage.md#timescaledb) |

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

| Key | Default | Meaning |
|---|---|---|
| `enabled` | `false` | |
| `directory` | | Directory that node_exporter reads. Required |
| `file_name` | `<name of the input>.prom` | File to write |
| `metrics` | | List of metrics; at least one |

Each metric:

| Key | Default | Meaning |
|---|---|---|
| `name` | | Name of the metric. Required |
| `help` | | Description |
| `type` | `gauge` | Only `gauge` |
| `value_column` | | Column with the value, by its name in the file. Required |
| `labels` | | Labels with fixed values |
| `timestamp_metric_name` | | Another metric with the time of the row, to detect old data |
| `timestamp_metric_help` | | Description of that metric |

See [Prometheus metrics](storage.md#prometheus-metrics) for when the file is written.
