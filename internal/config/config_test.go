package config

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestLoadValidConfig(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	path := filepath.Join(dir, "config.yml")
	content := `
inputs:
  - name: ac_power
    directory: /tmp/power
    mode: latest
    file_type: tabular
    timestamp_column: TimeStamp
    delimiter: ";"
    decimal_comma: true
    include:
      - "*_ACpower.txt"
    storage:
      outputs:
        - name: local_timescale
          type: timescaledb
          enabled: true
          timescaledb:
            host_env: TIMESCALE_HOST_LOCAL
            port_env: TIMESCALE_PORT_LOCAL
            user_env: TIMESCALE_USER_LOCAL
            password_env: TIMESCALE_PASSWORD_LOCAL
            database_env: TIMESCALE_DB_LOCAL
            schema: ua
            table: cdaq2_ac_power
`

	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatalf("WriteFile() error = %v", err)
	}

	cfg, err := Load(path)
	if err != nil {
		t.Fatalf("Load() error = %v", err)
	}

	if got := len(cfg.Inputs); got != 1 {
		t.Fatalf("len(Inputs) = %d, want 1", got)
	}
	if cfg.Inputs[0].Name != "ac_power" {
		t.Fatalf("Inputs[0].Name = %q, want %q", cfg.Inputs[0].Name, "ac_power")
	}
	if cfg.Inputs[0].TimestampColumn != "TimeStamp" {
		t.Fatalf("Inputs[0].TimestampColumn = %q, want %q", cfg.Inputs[0].TimestampColumn, "TimeStamp")
	}
	if cfg.Inputs[0].Mode != "latest" {
		t.Fatalf("Inputs[0].Mode = %q, want %q", cfg.Inputs[0].Mode, "latest")
	}
	if cfg.Inputs[0].FileType != "tabular" {
		t.Fatalf("Inputs[0].FileType = %q, want %q", cfg.Inputs[0].FileType, "tabular")
	}
	if cfg.Inputs[0].Delimiter != ";" {
		t.Fatalf("Inputs[0].Delimiter = %q, want %q", cfg.Inputs[0].Delimiter, ";")
	}
	if !cfg.Inputs[0].DecimalComma {
		t.Fatalf("Inputs[0].DecimalComma = false, want true")
	}
	if got := len(cfg.Inputs[0].Storage.Outputs); got != 1 {
		t.Fatalf("len(Storage.Outputs) = %d, want 1", got)
	}
	if cfg.Inputs[0].Storage.Outputs[0].Type != "timescaledb" {
		t.Fatalf("Storage.Outputs[0].Type = %q, want %q", cfg.Inputs[0].Storage.Outputs[0].Type, "timescaledb")
	}
	if cfg.Inputs[0].Storage.Outputs[0].TimescaleDB.BatchSize != 5000 {
		t.Fatalf("Storage.Outputs[0].TimescaleDB.BatchSize = %d, want 5000", cfg.Inputs[0].Storage.Outputs[0].TimescaleDB.BatchSize)
	}
}

func TestValidateRejectsMissingInclude(t *testing.T) {
	t.Parallel()

	cfg := &Config{
		Inputs: []Input{
			{
				Name:      "ac_power",
				Directory: "/tmp/power",
			},
		},
	}

	if err := cfg.Validate(); err == nil {
		t.Fatalf("Validate() expected error, got nil")
	}
}

func TestValidateRejectsUnsupportedColumnType(t *testing.T) {
	t.Parallel()

	cfg := &Config{
		Inputs: []Input{
			{
				Name:      "ac_power",
				Directory: "/tmp/power",
				Include:   []string{"*_ACpower.txt"},
				Columns: map[string]ColumnConfig{
					"TimeStamp": {Type: "datetime64"},
				},
			},
		},
	}

	if err := cfg.Validate(); err == nil {
		t.Fatalf("Validate() expected error, got nil")
	}
}

func TestValidateRejectsMissingTimestampColumn(t *testing.T) {
	t.Parallel()

	cfg := &Config{
		Inputs: []Input{
			{
				Name:      "ac_power",
				Directory: "/tmp/power",
				Include:   []string{"*_ACpower.txt"},
			},
		},
	}

	if err := cfg.Validate(); err == nil {
		t.Fatalf("Validate() expected error, got nil")
	}
}

func TestValidateDefaultsWebdynsunAddressColumn(t *testing.T) {
	t.Parallel()

	cfg := &Config{
		Inputs: []Input{
			{
				Name:            "webdynsun_oeste",
				Directory:       "/tmp/webdynsun",
				FileType:        "webdynsun",
				TimestampColumn: "ts",
				HeaderColumns:   []string{"TIMESTAMP", "pmax"},
				Include:         []string{"*.gz"},
			},
		},
	}

	if err := cfg.Validate(); err != nil {
		t.Fatalf("Validate() error = %v", err)
	}
	if cfg.Inputs[0].Webdynsun.AddressColumn != "addr" {
		t.Fatalf("Webdynsun.AddressColumn = %q, want %q", cfg.Inputs[0].Webdynsun.AddressColumn, "addr")
	}
}

func TestValidateAllowsCombinedTimestampColumns(t *testing.T) {
	t.Parallel()

	cfg := &Config{
		Inputs: []Input{
			{
				Name:                   "het1fixed",
				Directory:              "/tmp/pvstand",
				TimestampColumn:        "ts",
				TimestampSourceColumns: []string{"Date", "time"},
				TimestampLayouts:       []string{"02.01.2006 15:04:05"},
				Include:                []string{"*.iud"},
			},
		},
	}

	if err := cfg.Validate(); err != nil {
		t.Fatalf("Validate() error = %v", err)
	}
}

func TestValidateRejectsCombinedTimestampWithoutLayouts(t *testing.T) {
	t.Parallel()

	cfg := &Config{
		Inputs: []Input{
			{
				Name:                   "het1fixed",
				Directory:              "/tmp/pvstand",
				TimestampColumn:        "ts",
				TimestampSourceColumns: []string{"Date", "time"},
				Include:                []string{"*.iud"},
			},
		},
	}

	if err := cfg.Validate(); err == nil {
		t.Fatalf("Validate() expected error, got nil")
	}
}

func TestValidateDefaultsModeToAll(t *testing.T) {
	t.Parallel()

	cfg := &Config{
		Inputs: []Input{
			{
				Name:            "ac_power",
				Directory:       "/tmp/power",
				TimestampColumn: "TimeStamp",
				Include:         []string{"*_ACpower.txt"},
			},
		},
	}

	if err := cfg.Validate(); err != nil {
		t.Fatalf("Validate() error = %v", err)
	}
	if cfg.Inputs[0].Mode != "all" {
		t.Fatalf("Mode = %q, want %q", cfg.Inputs[0].Mode, "all")
	}
}

func TestValidateRejectsLastNFilesWithoutCount(t *testing.T) {
	t.Parallel()

	cfg := &Config{
		Inputs: []Input{
			{
				Name:            "ac_power",
				Directory:       "/tmp/power",
				Mode:            "last_n_files",
				TimestampColumn: "TimeStamp",
				Include:         []string{"*_ACpower.txt"},
			},
		},
	}

	if err := cfg.Validate(); err == nil {
		t.Fatalf("Validate() expected error, got nil")
	}
}

func TestValidateDefaultsReplayLinesForGrowingFile(t *testing.T) {
	t.Parallel()

	cfg := &Config{
		Inputs: []Input{
			{
				Name:            "meteo_psda",
				Directory:       "/tmp/meteo",
				Mode:            "growing_file",
				TimestampColumn: "TIMESTAMP",
				Include:         []string{"*.dat"},
			},
		},
	}

	if err := cfg.Validate(); err != nil {
		t.Fatalf("Validate() error = %v", err)
	}
	if cfg.Inputs[0].ReplayLines != 5 {
		t.Fatalf("ReplayLines = %d, want 5", cfg.Inputs[0].ReplayLines)
	}
}

func TestValidateRejectsNegativeReplayLinesForGrowingFile(t *testing.T) {
	t.Parallel()

	cfg := &Config{
		Inputs: []Input{
			{
				Name:            "meteo_psda",
				Directory:       "/tmp/meteo",
				Mode:            "growing_file",
				ReplayLines:     -1,
				TimestampColumn: "TIMESTAMP",
				Include:         []string{"*.dat"},
			},
		},
	}

	if err := cfg.Validate(); err == nil {
		t.Fatalf("Validate() expected error, got nil")
	}
}

func TestValidateRejectsInvalidTimescaleOutput(t *testing.T) {
	t.Parallel()

	cfg := &Config{
		Inputs: []Input{
			{
				Name:            "ac_power",
				Directory:       "/tmp/power",
				TimestampColumn: "TimeStamp",
				Include:         []string{"*_ACpower.txt"},
				Storage: StorageConfig{
					Outputs: []Output{
						{
							Name:    "local_timescale",
							Type:    "timescaledb",
							Enabled: true,
							TimescaleDB: TimescaleDBOutputConfig{
								Host:     "127.0.0.1",
								Port:     5432,
								User:     "collector",
								Password: "secret",
								Database: "telemetry",
								Schema:   "ua",
							},
						},
					},
				},
			},
		},
	}

	if err := cfg.Validate(); err == nil {
		t.Fatalf("Validate() expected error, got nil")
	}
}

func TestValidateAllowsCustomTimescaleBatchSize(t *testing.T) {
	t.Parallel()

	cfg := &Config{
		Inputs: []Input{
			{
				Name:            "ac_power",
				Directory:       "/tmp/power",
				TimestampColumn: "TimeStamp",
				Include:         []string{"*_ACpower.txt"},
				Storage: StorageConfig{
					Outputs: []Output{
						{
							Name:    "local_timescale",
							Type:    "timescaledb",
							Enabled: true,
							TimescaleDB: TimescaleDBOutputConfig{
								Host:       "127.0.0.1",
								Port:       5432,
								User:       "collector",
								Password:   "secret",
								Database:   "telemetry",
								Schema:     "ua",
								Table:      "cdaq2_ac_power",
								BatchSize:  250,
								OnConflict: "do_nothing",
							},
						},
					},
				},
			},
		},
	}

	if err := cfg.Validate(); err != nil {
		t.Fatalf("Validate() error = %v", err)
	}
	if cfg.Inputs[0].Storage.Outputs[0].TimescaleDB.BatchSize != 250 {
		t.Fatalf("BatchSize = %d, want 250", cfg.Inputs[0].Storage.Outputs[0].TimescaleDB.BatchSize)
	}
}

func TestValidateDefaultsFileTypeToTabular(t *testing.T) {
	t.Parallel()

	cfg := &Config{
		Inputs: []Input{
			{
				Name:            "ac_power",
				Directory:       "/tmp/power",
				TimestampColumn: "TimeStamp",
				Include:         []string{"*_ACpower.txt"},
			},
		},
	}

	if err := cfg.Validate(); err != nil {
		t.Fatalf("Validate() error = %v", err)
	}
	if cfg.Inputs[0].FileType != "tabular" {
		t.Fatalf("FileType = %q, want %q", cfg.Inputs[0].FileType, "tabular")
	}
}

func TestValidateAllowsXMLConfig(t *testing.T) {
	t.Parallel()

	cfg := &Config{
		Inputs: []Input{
			{
				Name:            "daystar_iv",
				Directory:       "/tmp/daystar",
				FileType:        "xml",
				TimestampColumn: "ts",
				Include:         []string{"*.xml"},
				XML: XMLConfig{
					Fields: []XMLFieldConfig{
						{Name: "ts", Path: "Curve.Date_Time", Type: "timestamp"},
						{Name: "guid", Path: "Curve.GUID", Type: "string"},
						{Name: "points", Path: "Curve.Points.Point", Type: "json"},
					},
				},
			},
		},
	}

	if err := cfg.Validate(); err != nil {
		t.Fatalf("Validate() error = %v", err)
	}
}

func TestValidateAllowsPrometheusTextfileMetrics(t *testing.T) {
	t.Parallel()

	cfg := &Config{
		Inputs: []Input{
			{
				Name:            "psda__meteo_6852",
				Directory:       "/tmp/meteo",
				Mode:            "growing_file",
				TimestampColumn: "ts",
				Include:         []string{"*.dat"},
				PrometheusTextfile: PrometheusTextfileConfig{
					Enabled:   true,
					Directory: "/var/lib/node_exporter/textfile_collector",
					Metrics: []PrometheusTextfileMetricConfig{
						{
							Name:                "atamostec_radiometry_dni_avg_watts_per_square_meter",
							ValueColumn:         "DNI_Avg",
							Labels:              map[string]string{"plant": "psda", "sensor": "meteo6852"},
							TimestampMetricName: "atamostec_radiometry_sample_timestamp_seconds",
						},
					},
				},
			},
		},
	}

	if err := cfg.Validate(); err != nil {
		t.Fatalf("Validate() error = %v", err)
	}
	if cfg.Inputs[0].PrometheusTextfile.FileName != "psda__meteo_6852.prom" {
		t.Fatalf("PrometheusTextfile.FileName = %q, want %q", cfg.Inputs[0].PrometheusTextfile.FileName, "psda__meteo_6852.prom")
	}
	if cfg.Inputs[0].PrometheusTextfile.Metrics[0].Type != "gauge" {
		t.Fatalf("PrometheusTextfile.Metrics[0].Type = %q, want %q", cfg.Inputs[0].PrometheusTextfile.Metrics[0].Type, "gauge")
	}
}

func TestValidateRejectsPrometheusTextfileMetricWithoutDirectory(t *testing.T) {
	t.Parallel()

	cfg := &Config{
		Inputs: []Input{
			{
				Name:            "psda__meteo_6852",
				Directory:       "/tmp/meteo",
				TimestampColumn: "ts",
				Include:         []string{"*.dat"},
				PrometheusTextfile: PrometheusTextfileConfig{
					Enabled: true,
					Metrics: []PrometheusTextfileMetricConfig{
						{
							Name:        "atamostec_radiometry_dni_avg_watts_per_square_meter",
							ValueColumn: "DNI_Avg",
						},
					},
				},
			},
		},
	}

	if err := cfg.Validate(); err == nil {
		t.Fatalf("Validate() expected error, got nil")
	}
}

func TestValidateRejectsDuplicatePrometheusTextfileMetricSignature(t *testing.T) {
	t.Parallel()

	cfg := &Config{
		Inputs: []Input{
			{
				Name:            "psda__meteo_6852",
				Directory:       "/tmp/meteo",
				TimestampColumn: "ts",
				Include:         []string{"*.dat"},
				PrometheusTextfile: PrometheusTextfileConfig{
					Enabled:   true,
					Directory: "/var/lib/node_exporter/textfile_collector",
					Metrics: []PrometheusTextfileMetricConfig{
						{
							Name:        "atamostec_radiometry_dni_avg_watts_per_square_meter",
							ValueColumn: "DNI_Avg",
							Labels:      map[string]string{"plant": "psda"},
						},
						{
							Name:        "atamostec_radiometry_dni_avg_watts_per_square_meter",
							ValueColumn: "DNI_Max",
							Labels:      map[string]string{"plant": "psda"},
						},
					},
				},
			},
		},
	}

	if err := cfg.Validate(); err == nil {
		t.Fatalf("Validate() expected error, got nil")
	}
}

func readingsInput(readings ReadingsConfig, output PostgresReadingsOutputConfig) Input {
	return Input{
		Name:            "meteo",
		Directory:       "/tmp/meteo",
		TimestampColumn: "ts",
		Include:         []string{"*.dat"},
		Readings:        readings,
		Storage: StorageConfig{Outputs: []Output{{
			Name: "bronze", Type: "postgres_readings", Enabled: true, PostgresReadings: output,
		}}},
	}
}

var readingsConnection = PostgresReadingsOutputConfig{
	HostEnv: "PG_HOST", PortEnv: "PG_PORT", UserEnv: "PG_USER", PasswordEnv: "PG_PASSWORD", DatabaseEnv: "PG_DB",
}

func TestValidatePostgresReadingsDefaults(t *testing.T) {
	t.Parallel()

	cfg := &Config{Inputs: []Input{readingsInput(ReadingsConfig{Source: "meteo", Plant: "site"}, readingsConnection)}}
	if err := cfg.Validate(); err != nil {
		t.Fatalf("Validate() error = %v", err)
	}
	got := cfg.Inputs[0].Storage.Outputs[0].PostgresReadings
	if got.Schema != "bronze" || got.Table != "readings" || got.SSLMode != "disable" || got.BatchSize != 1000 {
		t.Fatalf("defaults = %+v", got)
	}
}

func TestValidatePostgresReadingsRejects(t *testing.T) {
	t.Parallel()

	noHost := readingsConnection
	noHost.HostEnv = ""
	cases := map[string]Input{
		"missing source":     readingsInput(ReadingsConfig{Plant: "site"}, readingsConnection),
		"source with dash":   readingsInput(ReadingsConfig{Source: "weather-station", Plant: "site"}, readingsConnection),
		"source in capitals": readingsInput(ReadingsConfig{Source: "Meteo", Plant: "site"}, readingsConnection),
		"missing plant":      readingsInput(ReadingsConfig{Source: "meteo"}, readingsConnection),
		"unknown record_key": readingsInput(ReadingsConfig{Source: "meteo", Plant: "site", RecordKey: "row"}, readingsConnection),
		"missing host":       readingsInput(ReadingsConfig{Source: "meteo", Plant: "site"}, noHost),
	}
	xmlRaw := readingsInput(ReadingsConfig{Source: "iv", Plant: "site", Raw: true}, readingsConnection)
	xmlRaw.FileType = "xml"
	xmlRaw.XML.Fields = []XMLFieldConfig{{Name: "ts", Path: "a/b", Type: "timestamp"}}
	cases["raw with xml"] = xmlRaw

	xmlSubdevice := readingsInput(ReadingsConfig{Source: "iv", Plant: "site", SubdeviceColumn: "module_id"}, readingsConnection)
	xmlSubdevice.FileType = "xml"
	xmlSubdevice.XML.Fields = []XMLFieldConfig{{Name: "ts", Path: "a/b", Type: "timestamp"}}
	if err := (&Config{Inputs: []Input{xmlSubdevice}}).Validate(); err != nil {
		t.Errorf("subdevice_column with xml must be accepted: %v", err)
	}

	for name, input := range cases {
		cfg := &Config{Inputs: []Input{input}}
		if err := cfg.Validate(); err == nil {
			t.Errorf("%s: Validate() expected error, got nil", name)
		}
	}
}

func TestValidateReadingsNotRequiredWhenOutputDisabled(t *testing.T) {
	t.Parallel()

	input := readingsInput(ReadingsConfig{}, readingsConnection)
	input.Storage.Outputs[0].Enabled = false
	cfg := &Config{Inputs: []Input{input}}
	if err := cfg.Validate(); err != nil {
		t.Fatalf("Validate() error = %v", err)
	}
}

func TestValidateNewFiles(t *testing.T) {
	t.Parallel()

	base := func(mode, stateDir, since string) *Config {
		return &Config{Inputs: []Input{{
			Name:            "curves",
			Directory:       "/tmp/curves",
			Mode:            mode,
			StateDirectory:  stateDir,
			ModifiedSince:   since,
			TimestampColumn: "ts",
			Include:         []string{"*.xml"},
		}}}
	}
	for _, tc := range []struct {
		name, mode, stateDir, since string
		ok                          bool
	}{
		{"state directory and no date", "new_files", "/var/lib/fc", "", true},
		{"date only", "new_files", "/var/lib/fc", "2026-12-21", true},
		{"RFC 3339", "new_files", "/var/lib/fc", "2026-12-21T00:00:00-03:00", true},
		{"no state directory", "new_files", "", "", false},
		{"bad date", "new_files", "/var/lib/fc", "21-12-2026", false},
		{"modified_since with another mode", "all", "", "2026-12-21", false},
	} {
		err := base(tc.mode, tc.stateDir, tc.since).Validate()
		if (err == nil) != tc.ok {
			t.Errorf("%s: Validate() error = %v, want ok=%v", tc.name, err, tc.ok)
		}
	}

	got, err := (Input{ModifiedSince: "2026-12-21"}).ModifiedSinceTime()
	if err != nil || !got.Equal(time.Date(2026, 12, 21, 0, 0, 0, 0, time.UTC)) {
		t.Fatalf("ModifiedSinceTime() = %v, %v; want 2026-12-21 00:00 UTC", got, err)
	}
}
