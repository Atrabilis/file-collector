-- Readings contract: the table a postgres_readings output writes to.
--
-- One row per device, subdevice, timestamp and record key; the values of the
-- row (or line) go in payload. The output checks the table when it starts:
--   * required: the six key columns, payload, and a primary key or unique
--     index on exactly (source, plant, device, subdevice, ts, record_key);
--   * optional: protocol, tags, raw, collector_version, map_hash and
--     ingested_at; a missing one is not written (the output says so);
--   * any other column must be nullable or have a default.
-- Schema and table names are configurable (schema, table); these are the
-- defaults. The table may be partitioned (see the end of this file).
--
-- A row read again with the same content is left untouched; a row whose
-- content changed is replaced and gets a new ingested_at.

CREATE SCHEMA IF NOT EXISTS bronze;

CREATE TABLE bronze.readings (
  source            text        NOT NULL,             -- data stream: the input's readings.source
  plant             text        NOT NULL,             -- the input's readings.plant
  device            text        NOT NULL,             -- readings.device, or the file name
  subdevice         text        NOT NULL DEFAULT '',  -- value of readings.subdevice_column; '' when none
  ts                timestamptz NOT NULL,             -- time the values refer to (UTC)
  record_key        text        NOT NULL DEFAULT '',  -- '' or the line number (readings.record_key: line_number)
  protocol          text,                             -- 'file'
  tags              jsonb,                            -- not used by this collector (NULL)
  payload           jsonb       NOT NULL,             -- {"fields": {column: value}, "meta": {"file": ..., "line": n}}
  raw               bytea,                            -- the source line as read, with readings.raw: true
  collector_version text,                             -- collector version, e.g. v1.1.0
  map_hash          text,                             -- not used by this collector (NULL)
  ingested_at       timestamptz NOT NULL DEFAULT now(), -- last write or correction
  PRIMARY KEY (source, plant, device, subdevice, ts, record_key)
);

-- Values in payload.fields keep the column names of the file. Numbers are
-- JSON numbers (whole ones as integers); NaN and infinities are the strings
-- "NaN", "Infinity" and "-Infinity", which PostgreSQL reads as double
-- precision; a value that does not parse as its column type is kept as text;
-- columns declared json or jsonb are stored as JSON.
--
-- Partitioned by source and then by year, the primary key already includes
-- the partition columns:
--
--   CREATE TABLE bronze.readings (...) PARTITION BY LIST (source);
--   CREATE TABLE bronze.readings__meteo PARTITION OF bronze.readings
--     FOR VALUES IN ('meteo') PARTITION BY RANGE (ts);
--   CREATE TABLE bronze.readings__meteo__2026 PARTITION OF bronze.readings__meteo
--     FOR VALUES FROM ('2026-01-01') TO ('2027-01-01');
