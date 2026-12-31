package config

import (
	"fmt"
	"os"
	"regexp"
	"sort"
	"strings"
	"time"

	"gopkg.in/yaml.v3"
)

type Input struct {
	Name                   string                   `yaml:"name"`
	Directory              string                   `yaml:"directory"`
	FileType               string                   `yaml:"file_type"`
	Mode                   string                   `yaml:"mode"`
	LastNFiles             int                      `yaml:"last_n_files"`
	StateDirectory         string                   `yaml:"state_directory"`
	ModifiedSince          string                   `yaml:"modified_since"`
	ReplayLines            int                      `yaml:"replay_lines"`
	Concurrency            int                      `yaml:"concurrency"`
	SkipLines              int                      `yaml:"skip_lines"`
	HeaderColumns          []string                 `yaml:"header_columns"`
	TimestampColumn        string                   `yaml:"timestamp_column"`
	TimestampSourceColumns []string                 `yaml:"timestamp_source_columns"`
	TimestampLayouts       []string                 `yaml:"timestamp_layouts"`
	TimestampTimezone      string                   `yaml:"timestamp_timezone"`
	Delimiter              string                   `yaml:"delimiter"`
	DecimalComma           bool                     `yaml:"decimal_comma"`
	Include                []string                 `yaml:"include"`
	Exclude                []string                 `yaml:"exclude"`
	Columns                map[string]ColumnConfig  `yaml:"columns"`
	Webdynsun              WebdynsunConfig          `yaml:"webdynsun"`
	XML                    XMLConfig                `yaml:"xml"`
	Storage                StorageConfig            `yaml:"storage"`
	Readings               ReadingsConfig           `yaml:"readings"`
	PrometheusTextfile     PrometheusTextfileConfig `yaml:"prometheus_textfile"`
}

// ReadingsConfig identifies the rows a postgres_readings output writes for an
// input. See sql/readings/readings.sql for the table.
type ReadingsConfig struct {
	// Source is the data stream the rows belong to.
	Source string `yaml:"source"`
	// Plant is the site the files come from.
	Plant string `yaml:"plant"`
	// Device is the endpoint the rows come from. Empty: the file name, so
	// each file is its own device.
	Device string `yaml:"device"`
	// SubdeviceColumn names the column (or XML field) whose value is the
	// subdevice, e.g. the inverter address in a file that interleaves several
	// or the module an I-V curve belongs to. Empty: ''.
	SubdeviceColumn string `yaml:"subdevice_column"`
	// RecordKey is "" (default: one row per timestamp) or "line_number"
	// (one row per line, for files that repeat a timestamp).
	RecordKey string `yaml:"record_key"`
	// Raw stores the source line, as read, in the raw column.
	Raw bool `yaml:"raw"`
}

type ColumnConfig struct {
	Type string `yaml:"type"`
}

type XMLConfig struct {
	Fields []XMLFieldConfig `yaml:"fields"`
}

type WebdynsunConfig struct {
	AddressColumn string `yaml:"address_column"`
	TypeColumn    string `yaml:"type_column"`
}

type XMLFieldConfig struct {
	Name string `yaml:"name"`
	Path string `yaml:"path"`
	Type string `yaml:"type"`
}

type StorageConfig struct {
	Outputs []Output `yaml:"outputs"`
}

type Output struct {
	Name             string                       `yaml:"name"`
	Type             string                       `yaml:"type"`
	Enabled          bool                         `yaml:"enabled"`
	TimescaleDB      TimescaleDBOutputConfig      `yaml:"timescaledb"`
	PostgresReadings PostgresReadingsOutputConfig `yaml:"postgres_readings"`
}

// PostgresReadingsOutputConfig is a PostgreSQL table with the readings layout
// (sql/readings/readings.sql): one row per device, subdevice, timestamp and
// record key, with the values in a JSON payload.
type PostgresReadingsOutputConfig struct {
	Host        string `yaml:"host"`
	HostEnv     string `yaml:"host_env"`
	Port        int    `yaml:"port"`
	PortEnv     string `yaml:"port_env"`
	User        string `yaml:"user"`
	UserEnv     string `yaml:"user_env"`
	Password    string `yaml:"password"`
	PasswordEnv string `yaml:"password_env"`
	Database    string `yaml:"database"`
	DatabaseEnv string `yaml:"database_env"`
	Schema      string `yaml:"schema"`
	Table       string `yaml:"table"`
	SSLMode     string `yaml:"sslmode"`
	BatchSize   int    `yaml:"batch_size"`
}

type TimescaleDBOutputConfig struct {
	Host        string `yaml:"host"`
	HostEnv     string `yaml:"host_env"`
	Port        int    `yaml:"port"`
	PortEnv     string `yaml:"port_env"`
	User        string `yaml:"user"`
	UserEnv     string `yaml:"user_env"`
	Password    string `yaml:"password"`
	PasswordEnv string `yaml:"password_env"`
	Database    string `yaml:"database"`
	DatabaseEnv string `yaml:"database_env"`
	Schema      string `yaml:"schema"`
	Table       string `yaml:"table"`
	SSLMode     string `yaml:"sslmode"`
	OnConflict  string `yaml:"on_conflict"`
	BatchSize   int    `yaml:"batch_size"`
}

type PrometheusTextfileConfig struct {
	Enabled   bool                             `yaml:"enabled"`
	Directory string                           `yaml:"directory"`
	FileName  string                           `yaml:"file_name"`
	Metrics   []PrometheusTextfileMetricConfig `yaml:"metrics"`
}

type PrometheusTextfileMetricConfig struct {
	Name                string            `yaml:"name"`
	Help                string            `yaml:"help"`
	Type                string            `yaml:"type"`
	ValueColumn         string            `yaml:"value_column"`
	Labels              map[string]string `yaml:"labels"`
	TimestampMetricName string            `yaml:"timestamp_metric_name"`
	TimestampMetricHelp string            `yaml:"timestamp_metric_help"`
}

type Config struct {
	Inputs []Input `yaml:"inputs"`
}

// sourceRE is what a source may contain: the names of partitions are built from it.
var sourceRE = regexp.MustCompile(`^[a-z0-9_]+$`)

var prometheusMetricNameRE = regexp.MustCompile(`^[a-zA-Z_:][a-zA-Z0-9_:]*$`)
var prometheusLabelNameRE = regexp.MustCompile(`^[a-zA-Z_][a-zA-Z0-9_]*$`)

func Load(path string) (*Config, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}

	var cfg Config
	if err := yaml.Unmarshal(data, &cfg); err != nil {
		return nil, err
	}

	if err := cfg.Validate(); err != nil {
		return nil, err
	}

	return &cfg, nil
}

func (c *Config) Validate() error {
	if len(c.Inputs) == 0 {
		return fmt.Errorf("config must contain at least one input")
	}

	for idx, input := range c.Inputs {
		if strings.TrimSpace(input.Name) == "" {
			return fmt.Errorf("input %d has empty name", idx)
		}
		if strings.TrimSpace(input.Directory) == "" {
			return fmt.Errorf("input %q has empty directory", input.Name)
		}
		if strings.TrimSpace(input.FileType) == "" {
			c.Inputs[idx].FileType = "tabular"
			input.FileType = "tabular"
		}
		if !isSupportedFileType(input.FileType) {
			return fmt.Errorf("input %q has unsupported file_type %q", input.Name, input.FileType)
		}
		if strings.TrimSpace(input.Mode) == "" {
			input.Mode = "all"
			c.Inputs[idx].Mode = "all"
		}
		if !isSupportedMode(input.Mode) {
			return fmt.Errorf("input %q has unsupported mode %q", input.Name, input.Mode)
		}
		if input.Mode == "last_n_files" && input.LastNFiles <= 0 {
			return fmt.Errorf("input %q with mode %q requires last_n_files > 0", input.Name, input.Mode)
		}
		if err := validateNewFiles(input); err != nil {
			return err
		}
		if input.Mode == "growing_file" {
			if input.ReplayLines < 0 {
				return fmt.Errorf("input %q with mode %q requires replay_lines >= 0", input.Name, input.Mode)
			}
			if input.ReplayLines == 0 {
				c.Inputs[idx].ReplayLines = 5
				input.ReplayLines = 5
			}
		}
		if input.Concurrency <= 0 {
			c.Inputs[idx].Concurrency = 1
			input.Concurrency = 1
		}
		if input.SkipLines < 0 {
			return fmt.Errorf("input %q has negative skip_lines", input.Name)
		}
		for headerIdx, headerColumn := range input.HeaderColumns {
			if strings.TrimSpace(headerColumn) == "" {
				return fmt.Errorf("input %q has empty header_columns[%d]", input.Name, headerIdx)
			}
		}
		if strings.TrimSpace(input.TimestampColumn) == "" {
			return fmt.Errorf("input %q has empty timestamp_column", input.Name)
		}
		for sourceIdx, sourceColumn := range input.TimestampSourceColumns {
			if strings.TrimSpace(sourceColumn) == "" {
				return fmt.Errorf("input %q has empty timestamp_source_columns[%d]", input.Name, sourceIdx)
			}
		}
		if len(input.TimestampSourceColumns) > 0 && len(input.TimestampLayouts) == 0 {
			return fmt.Errorf("input %q with timestamp_source_columns requires timestamp_layouts", input.Name)
		}
		if input.Delimiter != "" && len([]rune(input.Delimiter)) != 1 {
			return fmt.Errorf("input %q delimiter must be a single character", input.Name)
		}
		if len(input.Include) == 0 {
			return fmt.Errorf("input %q must define at least one include glob", input.Name)
		}
		switch input.FileType {
		case "webdynsun":
			if len(input.HeaderColumns) == 0 {
				return fmt.Errorf("input %q with file_type webdynsun must define header_columns", input.Name)
			}
			if strings.TrimSpace(input.Webdynsun.AddressColumn) == "" {
				c.Inputs[idx].Webdynsun.AddressColumn = "addr"
			}
		case "xml":
			if len(input.XML.Fields) == 0 {
				return fmt.Errorf("input %q with file_type xml must define xml.fields", input.Name)
			}
			for fieldIdx, field := range input.XML.Fields {
				if strings.TrimSpace(field.Name) == "" {
					return fmt.Errorf("input %q xml.fields[%d] has empty name", input.Name, fieldIdx)
				}
				if strings.TrimSpace(field.Path) == "" {
					return fmt.Errorf("input %q xml.fields[%d] has empty path", input.Name, fieldIdx)
				}
				if !isSupportedColumnType(field.Type) {
					return fmt.Errorf("input %q xml.fields[%d] %q has unsupported type %q", input.Name, fieldIdx, field.Name, field.Type)
				}
			}
		default:
			for columnName, column := range input.Columns {
				if strings.TrimSpace(columnName) == "" {
					return fmt.Errorf("input %q has empty column name override", input.Name)
				}
				if !isSupportedColumnType(column.Type) {
					return fmt.Errorf("input %q column %q has unsupported type %q", input.Name, columnName, column.Type)
				}
			}
		}
		for outputIdx, output := range input.Storage.Outputs {
			if strings.TrimSpace(output.Name) == "" {
				return fmt.Errorf("input %q output %d has empty name", input.Name, outputIdx)
			}
			if strings.TrimSpace(output.Type) == "" {
				return fmt.Errorf("input %q output %q has empty type", input.Name, output.Name)
			}
			if !isSupportedOutputType(output.Type) {
				return fmt.Errorf("input %q output %q has unsupported type %q", input.Name, output.Name, output.Type)
			}
			if strings.TrimSpace(output.TimescaleDB.SSLMode) == "" {
				c.Inputs[idx].Storage.Outputs[outputIdx].TimescaleDB.SSLMode = "disable"
				output.TimescaleDB.SSLMode = "disable"
			}
			if strings.TrimSpace(output.TimescaleDB.OnConflict) == "" {
				c.Inputs[idx].Storage.Outputs[outputIdx].TimescaleDB.OnConflict = "do_update"
				output.TimescaleDB.OnConflict = "do_update"
			}
			if output.TimescaleDB.BatchSize <= 0 {
				c.Inputs[idx].Storage.Outputs[outputIdx].TimescaleDB.BatchSize = 5000
				output.TimescaleDB.BatchSize = 5000
			}
			switch output.Type {
			case "timescaledb":
				if err := validateTimescaleDBOutput(input.Name, output); err != nil {
					return err
				}
			case "postgres_readings":
				applyPostgresReadingsDefaults(&c.Inputs[idx].Storage.Outputs[outputIdx].PostgresReadings)
				if err := validatePostgresReadingsOutput(input.Name, c.Inputs[idx].Storage.Outputs[outputIdx]); err != nil {
					return err
				}
				if output.Enabled {
					if err := validateReadings(input); err != nil {
						return err
					}
				}
			}
		}
		if err := validatePrometheusTextfile(&c.Inputs[idx]); err != nil {
			return err
		}
	}

	return nil
}

func validateTimescaleDBOutput(inputName string, output Output) error {
	cfg := output.TimescaleDB
	if strings.TrimSpace(cfg.Host) == "" && strings.TrimSpace(cfg.HostEnv) == "" {
		return fmt.Errorf("input %q output %q timescaledb requires host or host_env", inputName, output.Name)
	}
	if cfg.Port == 0 && strings.TrimSpace(cfg.PortEnv) == "" {
		return fmt.Errorf("input %q output %q timescaledb requires port or port_env", inputName, output.Name)
	}
	if strings.TrimSpace(cfg.User) == "" && strings.TrimSpace(cfg.UserEnv) == "" {
		return fmt.Errorf("input %q output %q timescaledb requires user or user_env", inputName, output.Name)
	}
	if strings.TrimSpace(cfg.Password) == "" && strings.TrimSpace(cfg.PasswordEnv) == "" {
		return fmt.Errorf("input %q output %q timescaledb requires password or password_env", inputName, output.Name)
	}
	if strings.TrimSpace(cfg.Database) == "" && strings.TrimSpace(cfg.DatabaseEnv) == "" {
		return fmt.Errorf("input %q output %q timescaledb requires database or database_env", inputName, output.Name)
	}
	if strings.TrimSpace(cfg.Schema) == "" {
		return fmt.Errorf("input %q output %q timescaledb requires schema", inputName, output.Name)
	}
	if strings.TrimSpace(cfg.Table) == "" {
		return fmt.Errorf("input %q output %q timescaledb requires table", inputName, output.Name)
	}
	if !isSupportedOnConflict(cfg.OnConflict) {
		return fmt.Errorf("input %q output %q timescaledb has unsupported on_conflict %q", inputName, output.Name, cfg.OnConflict)
	}
	if cfg.BatchSize <= 0 {
		return fmt.Errorf("input %q output %q timescaledb requires batch_size > 0", inputName, output.Name)
	}
	return nil
}

func applyPostgresReadingsDefaults(cfg *PostgresReadingsOutputConfig) {
	if strings.TrimSpace(cfg.Schema) == "" {
		cfg.Schema = "bronze"
	}
	if strings.TrimSpace(cfg.Table) == "" {
		cfg.Table = "readings"
	}
	if strings.TrimSpace(cfg.SSLMode) == "" {
		cfg.SSLMode = "disable"
	}
	if cfg.BatchSize <= 0 {
		cfg.BatchSize = 1000
	}
}

func validatePostgresReadingsOutput(inputName string, output Output) error {
	cfg := output.PostgresReadings
	prefix := fmt.Sprintf("input %q output %q postgres_readings", inputName, output.Name)
	if strings.TrimSpace(cfg.Host) == "" && strings.TrimSpace(cfg.HostEnv) == "" {
		return fmt.Errorf("%s requires host or host_env", prefix)
	}
	if cfg.Port == 0 && strings.TrimSpace(cfg.PortEnv) == "" {
		return fmt.Errorf("%s requires port or port_env", prefix)
	}
	if strings.TrimSpace(cfg.User) == "" && strings.TrimSpace(cfg.UserEnv) == "" {
		return fmt.Errorf("%s requires user or user_env", prefix)
	}
	if strings.TrimSpace(cfg.Password) == "" && strings.TrimSpace(cfg.PasswordEnv) == "" {
		return fmt.Errorf("%s requires password or password_env", prefix)
	}
	if strings.TrimSpace(cfg.Database) == "" && strings.TrimSpace(cfg.DatabaseEnv) == "" {
		return fmt.Errorf("%s requires database or database_env", prefix)
	}
	return nil
}

// validateReadings checks the row identity an enabled postgres_readings
// output needs.
func validateReadings(input Input) error {
	cfg := input.Readings
	if strings.TrimSpace(cfg.Source) == "" {
		return fmt.Errorf("input %q has a postgres_readings output and requires readings.source", input.Name)
	}
	if !sourceRE.MatchString(cfg.Source) {
		return fmt.Errorf("input %q readings.source must have only lowercase letters, digits and underscores, got %q", input.Name, cfg.Source)
	}
	if strings.TrimSpace(cfg.Plant) == "" {
		return fmt.Errorf("input %q has a postgres_readings output and requires readings.plant", input.Name)
	}
	switch cfg.RecordKey {
	case "", "line_number":
	default:
		return fmt.Errorf("input %q has unsupported readings.record_key %q (use \"\" or \"line_number\")", input.Name, cfg.RecordKey)
	}
	if cfg.Raw && strings.TrimSpace(input.FileType) == "xml" {
		return fmt.Errorf("input %q: readings.raw is not supported for file_type xml (a file is one record, not a line)", input.Name)
	}
	return nil
}

func isSupportedColumnType(value string) bool {
	switch strings.TrimSpace(value) {
	case "timestamp", "float64", "int64", "string", "bool", "json", "jsonb":
		return true
	default:
		return false
	}
}

func isSupportedFileType(value string) bool {
	switch strings.TrimSpace(value) {
	case "tabular", "columnar", "xml", "webdynsun":
		return true
	default:
		return false
	}
}

func isSupportedMode(value string) bool {
	switch strings.TrimSpace(value) {
	case "all", "latest", "last_n_files", "growing_file", "new_files":
		return true
	default:
		return false
	}
}

// modifiedSinceLayouts are the accepted forms of modified_since.
var modifiedSinceLayouts = []string{time.RFC3339, "2006-01-02"}

// ModifiedSinceTime returns modified_since as a time; zero when it is not set.
// A date alone means midnight UTC.
func (i Input) ModifiedSinceTime() (time.Time, error) {
	value := strings.TrimSpace(i.ModifiedSince)
	if value == "" {
		return time.Time{}, nil
	}
	for _, layout := range modifiedSinceLayouts {
		if t, err := time.Parse(layout, value); err == nil {
			return t, nil
		}
	}
	return time.Time{}, fmt.Errorf("modified_since %q is neither RFC 3339 nor YYYY-MM-DD", i.ModifiedSince)
}

// validateNewFiles checks the settings of the new_files mode. Its state must be
// in a directory the operator chose: the default one may not survive a restart,
// and losing the state makes the next run read every file again.
func validateNewFiles(input Input) error {
	if input.Mode != "new_files" {
		if strings.TrimSpace(input.ModifiedSince) != "" {
			return fmt.Errorf("input %q: modified_since is only valid with mode new_files", input.Name)
		}
		return nil
	}
	if strings.TrimSpace(input.StateDirectory) == "" {
		return fmt.Errorf("input %q with mode new_files requires state_directory", input.Name)
	}
	if _, err := input.ModifiedSinceTime(); err != nil {
		return fmt.Errorf("input %q: %w", input.Name, err)
	}
	return nil
}

func isSupportedOutputType(value string) bool {
	switch strings.TrimSpace(value) {
	case "timescaledb", "postgres_readings":
		return true
	default:
		return false
	}
}

func isSupportedOnConflict(value string) bool {
	switch strings.TrimSpace(value) {
	case "do_update", "do_nothing":
		return true
	default:
		return false
	}
}

func validatePrometheusTextfile(input *Input) error {
	cfg := &input.PrometheusTextfile
	if !cfg.Enabled {
		return nil
	}
	if strings.TrimSpace(cfg.Directory) == "" {
		return fmt.Errorf("input %q prometheus_textfile requires directory", input.Name)
	}
	if strings.TrimSpace(cfg.FileName) == "" {
		cfg.FileName = input.Name + ".prom"
	}
	if len(cfg.Metrics) == 0 {
		return fmt.Errorf("input %q prometheus_textfile requires at least one metric", input.Name)
	}

	seen := make(map[string]struct{}, len(cfg.Metrics))
	for metricIdx := range cfg.Metrics {
		metric := &cfg.Metrics[metricIdx]
		if strings.TrimSpace(metric.Name) == "" {
			return fmt.Errorf("input %q prometheus_textfile metric %d has empty name", input.Name, metricIdx)
		}
		if !prometheusMetricNameRE.MatchString(metric.Name) {
			return fmt.Errorf("input %q prometheus_textfile metric %q has invalid name", input.Name, metric.Name)
		}
		if strings.TrimSpace(metric.Type) == "" {
			metric.Type = "gauge"
		}
		if strings.TrimSpace(metric.Type) != "gauge" {
			return fmt.Errorf("input %q prometheus_textfile metric %q has unsupported type %q", input.Name, metric.Name, metric.Type)
		}
		if strings.TrimSpace(metric.ValueColumn) == "" {
			return fmt.Errorf("input %q prometheus_textfile metric %q requires value_column", input.Name, metric.Name)
		}
		for labelName, labelValue := range metric.Labels {
			if strings.TrimSpace(labelName) == "" {
				return fmt.Errorf("input %q prometheus_textfile metric %q has empty label name", input.Name, metric.Name)
			}
			if !prometheusLabelNameRE.MatchString(labelName) {
				return fmt.Errorf("input %q prometheus_textfile metric %q has invalid label name %q", input.Name, metric.Name, labelName)
			}
			if strings.TrimSpace(labelValue) == "" {
				return fmt.Errorf("input %q prometheus_textfile metric %q label %q has empty value", input.Name, metric.Name, labelName)
			}
		}
		signature := metric.Name + "|" + labelsSignature(metric.Labels)
		if _, exists := seen[signature]; exists {
			return fmt.Errorf("input %q prometheus_textfile defines duplicate metric %q with identical labels", input.Name, metric.Name)
		}
		seen[signature] = struct{}{}

		if strings.TrimSpace(metric.TimestampMetricName) == "" {
			continue
		}
		if !prometheusMetricNameRE.MatchString(metric.TimestampMetricName) {
			return fmt.Errorf("input %q prometheus_textfile metric %q has invalid timestamp_metric_name %q", input.Name, metric.Name, metric.TimestampMetricName)
		}
		tsSignature := metric.TimestampMetricName + "|" + labelsSignature(metric.Labels)
		if _, exists := seen[tsSignature]; exists {
			return fmt.Errorf("input %q prometheus_textfile defines duplicate metric %q with identical labels", input.Name, metric.TimestampMetricName)
		}
		seen[tsSignature] = struct{}{}
	}

	return nil
}

func labelsSignature(labels map[string]string) string {
	if len(labels) == 0 {
		return ""
	}
	keys := make([]string, 0, len(labels))
	for key := range labels {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	parts := make([]string, 0, len(keys))
	for _, key := range keys {
		parts = append(parts, key+"="+labels[key])
	}
	return strings.Join(parts, ",")
}
