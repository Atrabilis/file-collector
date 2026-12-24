package timescaledb

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/atamostec/file-collector/internal/config"
)

func newFilesInput(dir, stateDir string) (config.Input, config.Output) {
	input := config.Input{Name: "curves", Directory: dir, Mode: "new_files", StateDirectory: stateDir}
	output := config.Output{
		Name:             "bronze",
		Type:             "postgres_readings",
		PostgresReadings: config.PostgresReadingsOutputConfig{Schema: "bronze", Table: "readings"},
	}
	return input, output
}

func writeTestFile(t *testing.T, path, content string, mtime time.Time) {
	t.Helper()
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(path, mtime, mtime); err != nil {
		t.Fatal(err)
	}
}

func TestReadFilesPlanAndReload(t *testing.T) {
	t.Parallel()
	dir, stateDir := t.TempDir(), t.TempDir()
	input, output := newFilesInput(dir, stateDir)
	base := time.Date(2026, 12, 20, 12, 0, 0, 0, time.UTC)
	a, b, empty := filepath.Join(dir, "a.xml"), filepath.Join(dir, "b.xml"), filepath.Join(dir, "empty.xml")
	writeTestFile(t, a, "a", base)
	writeTestFile(t, b, "bb", base.Add(time.Minute))
	writeTestFile(t, empty, "", base.Add(2*time.Minute))

	tracker, err := openReadFiles(input, output)
	if err != nil {
		t.Fatal(err)
	}
	p, err := tracker.plan([]string{a, b, empty}, time.Time{})
	if err != nil {
		t.Fatal(err)
	}
	if len(p.Files) != 2 || p.New != 2 || p.Empty != 1 {
		t.Fatalf("first plan = %+v, want a and b new, empty recorded", p)
	}
	if err := tracker.markRead(a); err != nil {
		t.Fatal(err)
	}
	// b fails to write: it is not marked, so the next run reads it again.
	if err := tracker.save(); err != nil {
		t.Fatal(err)
	}

	// a is rewritten with another size, b is still unread, a new file appears.
	writeTestFile(t, a, "a2", base)
	c := filepath.Join(dir, "c.xml")
	writeTestFile(t, c, "c", base.Add(3*time.Minute))
	tracker, err = openReadFiles(input, output)
	if err != nil {
		t.Fatal(err)
	}
	p, err = tracker.plan([]string{a, b, empty, c}, time.Time{})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Join(p.Files, ",") != strings.Join([]string{a, b, c}, ",") || p.Changed != 1 || p.New != 2 || p.Unchanged != 1 {
		t.Fatalf("second plan = %+v, want a changed, b and c new, empty unchanged", p)
	}
	if got := tracker.reason(a); got != "changed" {
		t.Fatalf("reason(a) = %q, want changed", got)
	}
}

func TestReadFilesSameSizeNewMtimeIsRead(t *testing.T) {
	t.Parallel()
	dir, stateDir := t.TempDir(), t.TempDir()
	input, output := newFilesInput(dir, stateDir)
	f := filepath.Join(dir, "mt10232026.mtd")
	base := time.Date(2026, 10, 23, 11, 30, 0, 0, time.UTC)
	writeTestFile(t, f, "line 1\n", base)

	tracker, _ := openReadFiles(input, output)
	if _, err := tracker.plan([]string{f}, time.Time{}); err != nil {
		t.Fatal(err)
	}
	if err := tracker.markRead(f); err != nil {
		t.Fatal(err)
	}
	if err := tracker.save(); err != nil {
		t.Fatal(err)
	}

	// Rewritten the next day with the same length: only the mtime tells.
	writeTestFile(t, f, "line 2\n", base.Add(17*time.Hour))
	tracker, _ = openReadFiles(input, output)
	p, err := tracker.plan([]string{f}, time.Time{})
	if err != nil {
		t.Fatal(err)
	}
	if p.Changed != 1 {
		t.Fatalf("plan = %+v, want the rewritten file read again", p)
	}
}

func TestReadFilesModifiedSinceAndPruning(t *testing.T) {
	t.Parallel()
	dir, stateDir := t.TempDir(), t.TempDir()
	input, output := newFilesInput(dir, stateDir)
	since := time.Date(2026, 12, 21, 0, 0, 0, 0, time.UTC)
	old, recent, gone := filepath.Join(dir, "old.xml"), filepath.Join(dir, "recent.xml"), filepath.Join(dir, "gone.xml")
	writeTestFile(t, old, "o", since.Add(-time.Hour))
	writeTestFile(t, recent, "r", since.Add(time.Hour))
	writeTestFile(t, gone, "g", since.Add(2*time.Hour))

	tracker, _ := openReadFiles(input, output)
	p, err := tracker.plan([]string{old, recent, gone}, since)
	if err != nil {
		t.Fatal(err)
	}
	if p.Older != 1 || len(p.Files) != 2 {
		t.Fatalf("plan = %+v, want old ignored and 2 files to read", p)
	}
	for _, f := range p.Files {
		if err := tracker.markRead(f); err != nil {
			t.Fatal(err)
		}
	}
	if err := tracker.save(); err != nil {
		t.Fatal(err)
	}

	// gone.xml is deleted: its entry is dropped, recent.xml stays.
	if err := os.Remove(gone); err != nil {
		t.Fatal(err)
	}
	tracker, _ = openReadFiles(input, output)
	if _, err := tracker.plan([]string{old, recent}, since); err != nil {
		t.Fatal(err)
	}
	if err := tracker.save(); err != nil {
		t.Fatal(err)
	}
	tracker, _ = openReadFiles(input, output)
	if len(tracker.state.Files) != 1 {
		t.Fatalf("state files = %v, want only recent.xml", tracker.state.Files)
	}
	if _, ok := tracker.state.Files["recent.xml"]; !ok {
		t.Fatalf("state files = %v, want recent.xml", tracker.state.Files)
	}
}

func TestReadFilesSavesPeriodicallyAndAtomically(t *testing.T) {
	t.Parallel()
	dir, stateDir := t.TempDir(), t.TempDir()
	input, output := newFilesInput(dir, stateDir)
	files := make([]string, 3)
	base := time.Date(2026, 12, 22, 0, 0, 0, 0, time.UTC)
	for i := range files {
		files[i] = filepath.Join(dir, string(rune('a'+i))+".xml")
		writeTestFile(t, files[i], "x", base.Add(time.Duration(i)*time.Minute))
	}

	clock := base
	tracker, _ := openReadFiles(input, output)
	tracker.now = func() time.Time { return clock }
	tracker.lastSave = clock
	if _, err := tracker.plan(files, time.Time{}); err != nil {
		t.Fatal(err)
	}
	if err := tracker.markRead(files[0]); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(tracker.path); !os.IsNotExist(err) {
		t.Fatalf("state saved before the interval: %v", err)
	}
	clock = clock.Add(readFilesSaveInterval)
	if err := tracker.markRead(files[1]); err != nil {
		t.Fatal(err)
	}
	reloaded, err := openReadFiles(input, output)
	if err != nil {
		t.Fatal(err)
	}
	if len(reloaded.state.Files) != 2 {
		t.Fatalf("saved state has %d files, want 2", len(reloaded.state.Files))
	}

	entries, err := os.ReadDir(stateDir)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		if strings.Contains(e.Name(), ".tmp-") {
			t.Fatalf("temporary file left behind: %s", e.Name())
		}
	}
	if !strings.HasSuffix(tracker.path, ".files.json") || tracker.path == stateFilePath(input, output) {
		t.Fatalf("state path %s must differ from the growing_file state", tracker.path)
	}
}

func TestReadFilesRejectsUnknownVersionAndBrokenState(t *testing.T) {
	t.Parallel()
	dir, stateDir := t.TempDir(), t.TempDir()
	input, output := newFilesInput(dir, stateDir)
	path := readFilesStatePath(input, output)
	if err := os.WriteFile(path, []byte(`{"version": 2, "files": {}}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := openReadFiles(input, output); err == nil {
		t.Fatal("openReadFiles accepted an unknown state version")
	}
	if err := os.WriteFile(path, []byte(`{"version": 1, "files": `), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := openReadFiles(input, output); err == nil {
		t.Fatal("openReadFiles accepted a truncated state file")
	}
}
