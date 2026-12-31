package promtextfile

import (
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/atamostec/file-collector/internal/config"
	"github.com/atamostec/file-collector/internal/tabular"
)

// A row without a valid measurement replaces the previous one, with its time.
func TestExportInputMetricsMissingValues(t *testing.T) {
	for name, tc := range map[string]struct {
		value any
		want  string // empty: an error, and the file is left as it was
	}{
		"nan":       {math.NaN(), "temperature NaN\n"},
		"empty":     {"", "temperature NaN\n"},
		"infinity":  {math.Inf(-1), "temperature -Inf\n"},
		"text":      {"broken", ""},
		"no column": {nil, ""},
	} {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			path := filepath.Join(dir, "a.prom")
			const previous = "temperature 20\n"
			if err := os.WriteFile(path, []byte(previous), 0o600); err != nil {
				t.Fatal(err)
			}
			input := config.Input{TimestampColumn: "ts", PrometheusTextfile: config.PrometheusTextfileConfig{
				Enabled: true, Directory: dir, FileName: "a.prom",
				Metrics: []config.PrometheusTextfileMetricConfig{
					{Name: "temperature", ValueColumn: "t", TimestampMetricName: "sample_time"},
				},
			}}
			values := map[string]any{"ts": time.Unix(1719055500, 0)}
			if tc.value != nil {
				values["t"] = tc.value
			}
			err := ExportInputMetrics(input, tabular.TypedRow{Values: values})
			content, readErr := os.ReadFile(path)
			if readErr != nil {
				t.Fatal(readErr)
			}
			if tc.want == "" {
				if err == nil || string(content) != previous {
					t.Fatalf("err = %v, content = %q; want an error and the file untouched", err, content)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if !strings.Contains(string(content), tc.want) || !strings.Contains(string(content), "sample_time 1719055500\n") {
				t.Fatalf("content = %q, want %q and the time of the row", content, tc.want)
			}
		})
	}
}
