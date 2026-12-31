# Storage

What each output writes. The keys that select and configure them are in [Configuration](configuration.md#storage).

| Output | Values in | Table |
|---|---|---|
| [`postgres_readings`](#postgres_readings) | JSONB. Any file fits without changing the table | [`sql/readings/readings.sql`](../sql/readings/readings.sql) |
| [`timescaledb`](#timescaledb) | One column per column of the file | Your own |

The collector does not create tables. Both outputs work with plain PostgreSQL.

- [When something fails](#when-something-fails)
- [`postgres_readings`](#postgres_readings)
- [`timescaledb`](#timescaledb)
- [Prometheus metrics](#prometheus-metrics)

## When something fails

Each file is stored whole or not at all, in one transaction. A file or an output that fails does not stop the others, and
the run ends with status 1.

| Mode | What happens with the failed files |
|---|---|
| `growing_file`, `new_files` | The next run reads them again |
| `last_n_files`, `latest`, `all` | The next run reads them again if they are still among the chosen ones |

## `postgres_readings`

One row per line, or per file with `xml`. The key is `(source, plant, device, subdevice, ts, record_key)`.

| Column | Value |
|---|---|
| `source`, `plant`, `device` | From [`readings`](configuration.md#readings) |
| `subdevice` | Value of `subdevice_column`, or empty |
| `ts` | Time of the row |
| `record_key` | Empty, or the line number with `record_key: line_number` |
| `protocol` | `file` |
| `payload` | `{"fields": {column: value}, "meta": {"file": file name, "line": line number}}` |
| `raw` | The line as read, with `raw: true` |
| `collector_version` | Version of the collector |
| `ingested_at` | Last time the row was written |

`tags` and `map_hash` belong to the same table layout, shared with other collectors, and stay empty.

**Repeated rows.** A row that is already stored with the same content is left untouched. If the content changed, it is
replaced and `ingested_at` is updated.

**Values.** `fields` has every column with a name, except the timestamp and the columns it is made of. Names are kept as
in the file.

| In the file | Stored as |
|---|---|
| Number | JSON number, without decimals when it is whole |
| NaN and infinity | The texts `"NaN"`, `"Infinity"` and `"-Infinity"`, which PostgreSQL converts to `double precision` |
| Value that does not fit its declared type | Text |
| Column of type `json` or `jsonb` | JSON |

**Table check.** The table needs the six columns of the key, `payload`, and a primary key or unique index on the six. The
output fails if any is missing. Without the other columns it works, and says which ones it does not write.

**Partitions.** A large table can be partitioned, for example by `source` and year, with names such as
`readings__weather_station__2026`. The statements are in [`sql/readings/readings.sql`](../sql/readings/readings.sql).

## `timescaledb`

One column per column of the file. The name comes from its origin: a plain PostgreSQL table works too.

The table needs these columns, and those of the file you want to keep:

| Column | Value |
|---|---|
| `ts` | Time of the row |
| `source_file` | Name of the file |
| `source_line_number` | Line number |
| `flags` | An empty JSON object, `{}` |

It also needs a primary key, or a unique index on `ts` alone.

**Names.** Column names are converted to lowercase with underscores, also between letters and digits:

| In the file | Column |
|---|---|
| `BattV_Min` | `batt_v_min` |
| `T1` | `t_1` |
| `RH_%` | `rh_pct` |
| `wind m/s` | `wind_m_per_s` |
| `AC Power (kW)` | `ac_power_k_w` |

A column of the file that is not in the table is left out, and the log lists it. A column of the table that is not in the
file keeps its default. NaN is stored as `NULL`.

**Repeated rows.** `on_conflict` decides what to do with a key that already exists:

- `do_update` writes all the columns again, without comparing. With modes that read whole files, every run rewrites every
  row.
- `do_nothing` keeps the stored row. Use it for files that only grow.

`batch_size` is lowered by itself when a statement would exceed the 65535 parameters PostgreSQL accepts.

## Prometheus metrics

With [`prometheus_textfile`](configuration.md#prometheus_textfile), the last row of each file is exported after storing
it. The metrics file is replaced in one step, so node_exporter never reads half of it.

A missing measurement, NaN or an empty cell, is exported as `NaN`, with the time of its row. In PromQL a comparison with
`NaN` is false, so an alert such as `temperature > 40` does not fire. To detect a sensor that stopped measuring, compare
the metric with itself: `temperature != temperature` is only true for `NaN`.

**A text in `value_column`, or a column that is not in the file, makes the run fail.** The rows are already stored, but
the metrics are not updated, and in `growing_file` and `new_files` the next run reads the same lines again.
