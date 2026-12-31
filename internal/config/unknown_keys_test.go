package config

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
)

func TestUnknownKeys(t *testing.T) {
	const config = `
inputs:
  - name: a
    delimeter: ";"
    columns:
      any name: {type: string, tipe: x}
    storage: &storage
      outputs:
        - {name: local, enable: true, postgres_readings: {hostenv: PG_HOST}}
  - name: b
    storage: *storage
input: []
`
	path := filepath.Join(t.TempDir(), "config.yml")
	if err := os.WriteFile(path, []byte(config), 0o600); err != nil {
		t.Fatal(err)
	}
	got, err := UnknownKeys(path, Config{})
	if err != nil {
		t.Fatal(err)
	}
	want := []string{
		`line 4: unknown key "delimeter" in "inputs"; it is ignored`,
		`line 6: unknown key "tipe" in "any name"; it is ignored`,
		`line 9: unknown key "enable" in "outputs"; it is ignored`,
		`line 9: unknown key "hostenv" in "postgres_readings"; it is ignored`,
		`line 12: unknown key "input" at the top level; it is ignored`,
	}
	if !slices.Equal(got, want) {
		t.Errorf("got  %q\nwant %q", got, want)
	}
}
