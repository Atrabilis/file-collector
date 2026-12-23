package timescaledb

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/atamostec/file-collector/internal/config"
	"github.com/atamostec/file-collector/internal/tabular"
)

func TestReadingBuilderDefaults(t *testing.T) {
	input := config.Input{
		TimestampColumn:        "ts",
		TimestampSourceColumns: []string{"TIMESTAMP"},
		Readings:               config.ReadingsConfig{Source: "meteo", Plant: "site"},
	}
	ts := time.Date(2026, 10, 27, 10, 0, 0, 0, time.UTC)
	r, err := newReadingBuilder(input, "v1.2.0").build("/data/CRx_6857_Meteo.dat", tabular.TypedRow{
		LineNumber: 5,
		Line:       `"2026-10-27 10:00:00",1,800.5`,
		Values:     map[string]any{"ts": ts, "TIMESTAMP": "2026-10-27 10:00:00", "RECORD": 1.0, "GHI_Avg": 800.5},
	})
	if err != nil {
		t.Fatal(err)
	}
	if r.Source != "meteo" || r.Plant != "site" || r.Device != "CRx_6857_Meteo.dat" || r.Subdevice != "" || r.RecordKey != "" {
		t.Errorf("identity = %q %q %q %q %q", r.Source, r.Plant, r.Device, r.Subdevice, r.RecordKey)
	}
	if !r.Timestamp.Equal(ts) || r.Protocol != "file" || r.CollectorVersion != "v1.2.0" {
		t.Errorf("ts/protocol/version = %v %q %q", r.Timestamp, r.Protocol, r.CollectorVersion)
	}
	if _, ok := r.Fields["ts"]; ok {
		t.Error("the timestamp column must not be in fields")
	}
	if _, ok := r.Fields["TIMESTAMP"]; ok {
		t.Error("timestamp source columns must not be in fields")
	}
	if r.Fields["RECORD"] != 1.0 || r.Fields["GHI_Avg"] != 800.5 {
		t.Errorf("fields = %#v", r.Fields)
	}
	if r.Meta["file"] != "CRx_6857_Meteo.dat" || r.Meta["line"] != 5 {
		t.Errorf("meta = %#v", r.Meta)
	}
	if r.Raw != nil {
		t.Error("raw must be empty unless readings.raw is set")
	}
}

func TestReadingBuilderOptions(t *testing.T) {
	input := config.Input{
		TimestampColumn: "Date",
		Columns:         map[string]config.ColumnConfig{"curve": {Type: "json"}},
		Readings: config.ReadingsConfig{
			Source: "inverters", Plant: "site", Device: "datalogger",
			SubdeviceColumn: "addr", RecordKey: "line_number", Raw: true,
		},
	}
	r, err := newReadingBuilder(input, "").build("/data/x.csv.gz", tabular.TypedRow{
		LineNumber: 12,
		Line:       "line as read",
		Values: map[string]any{
			"Date": time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC), "addr": 3.0, "curve": "[1,2]", "note": "[not json]",
			"": "", " ": "NaN", // columns without a name, from a trailing delimiter
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	if r.Device != "datalogger" || r.Subdevice != "3" || r.RecordKey != "12" || string(r.Raw) != "line as read" {
		t.Errorf("device/subdevice/record_key/raw = %q %q %q %q", r.Device, r.Subdevice, r.RecordKey, r.Raw)
	}
	if _, ok := r.Fields["curve"].(json.RawMessage); !ok {
		t.Errorf("a json column must be kept as JSON, got %#v", r.Fields["curve"])
	}
	if len(r.Fields) != 3 {
		t.Errorf("columns without a name must be left out, fields = %#v", r.Fields)
	}
	if r.Fields["note"] != "[not json]" || r.Fields["addr"] != 3.0 {
		t.Errorf("fields = %#v", r.Fields)
	}

	if _, err := newReadingBuilder(input, "").build("/data/x", tabular.TypedRow{
		LineNumber: 1,
		Values:     map[string]any{"Date": time.Now()},
	}); err == nil {
		t.Error("a row without the subdevice column must fail")
	}
}

func TestStateFilesAreKeptPerOutput(t *testing.T) {
	input := config.Input{Name: "in", Directory: "/d", StateDirectory: "/s"}
	timescale := config.Output{Type: "timescaledb", TimescaleDB: config.TimescaleDBOutputConfig{Schema: "site", Table: "meteo"}}
	readings := config.Output{Type: "postgres_readings", PostgresReadings: config.PostgresReadingsOutputConfig{Schema: "bronze", Table: "readings"}}

	// A timescaledb output keeps the state file name it had before
	// (sha1 of "name|directory|schema|table"), so it does not start over.
	if got, want := stateFilePath(input, timescale), "/s/f03f844aaf45e059a4ab21d67102e6a636bbd730.json"; got != want {
		t.Fatalf("stateFilePath(timescaledb) = %s, want %s", got, want)
	}
	if stateFilePath(input, readings) == stateFilePath(input, timescale) {
		t.Fatal("two outputs of one input share a state file")
	}
}
