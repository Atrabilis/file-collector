package timescaledb

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/atamostec/file-collector/internal/config"
)

// readFilesSaveInterval bounds the work lost when a run stops before its end:
// the files read since the last save are read again by the next run.
const readFilesSaveInterval = 30 * time.Second

// readFilesStateVersion is written to every state file, so a later layout can
// tell an old one apart.
const readFilesStateVersion = 1

// readFile identifies the content of a file that was read: a file whose size
// or modification time changed is read again.
type readFile struct {
	Size            int64 `json:"size"`
	ModTimeUnixNano int64 `json:"mtime_unix_nano"`
}

// readFilesState is the state file of a new_files input for one output: the
// files already written to it, by name within the input directory.
type readFilesState struct {
	Version   int                 `json:"version"`
	InputName string              `json:"input_name"`
	Directory string              `json:"directory"`
	Schema    string              `json:"schema"`
	Table     string              `json:"table"`
	UpdatedAt time.Time           `json:"updated_at"`
	Files     map[string]readFile `json:"files"`
}

// pendingFile is a file a new_files run has to write, with the identity it had
// when it was listed. If it changes while it is read, the next run sees a
// different identity and reads it again.
type pendingFile struct {
	identity readFile
	reason   string // "new" or "changed"
}

// readFilesTracker keeps the read files of an input and output in memory for a
// run: one lookup per listed file, and the state file is written in full,
// atomically, every readFilesSaveInterval and at the end.
type readFilesTracker struct {
	path     string
	state    readFilesState
	pending  map[string]pendingFile
	dirty    bool
	lastSave time.Time
	now      func() time.Time
}

// readFilesPlan is what a new_files run found in the input directory.
type readFilesPlan struct {
	Files     []string // to write, in the order they were listed
	New       int
	Changed   int
	Unchanged int
	Empty     int // zero-byte files: recorded without reading
	Older     int // modified before modified_since: ignored
}

func readFilesStatePath(input config.Input, output config.Output) string {
	return strings.TrimSuffix(stateFilePath(input, output), ".json") + ".files.json"
}

func openReadFiles(input config.Input, output config.Output) (*readFilesTracker, error) {
	schema, table := outputTarget(output)
	t := &readFilesTracker{
		path: readFilesStatePath(input, output),
		state: readFilesState{
			Version:   readFilesStateVersion,
			InputName: input.Name,
			Directory: input.Directory,
			Schema:    schema,
			Table:     table,
			Files:     map[string]readFile{},
		},
		pending: map[string]pendingFile{},
		now:     time.Now,
	}
	data, err := os.ReadFile(t.path)
	if os.IsNotExist(err) {
		return t, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read state %s: %w", t.path, err)
	}
	var stored readFilesState
	if err := json.Unmarshal(data, &stored); err != nil {
		return nil, fmt.Errorf("parse state %s: %w", t.path, err)
	}
	if stored.Version != readFilesStateVersion {
		return nil, fmt.Errorf("state %s has version %d, this collector reads version %d", t.path, stored.Version, readFilesStateVersion)
	}
	if stored.Files != nil {
		t.state.Files = stored.Files
	}
	return t, nil
}

// plan compares the listed files with the state. Zero-byte files are recorded
// as read right away: there is nothing to read, and if they are written later
// their size changes and they are read then. Entries of files that are no
// longer listed, or are older than since, are dropped, so the state only
// holds files that can still be read.
func (t *readFilesTracker) plan(files []string, since time.Time) (readFilesPlan, error) {
	var p readFilesPlan
	listed := make(map[string]struct{}, len(files))
	for _, filePath := range files {
		info, err := os.Stat(filePath)
		if os.IsNotExist(err) {
			continue // removed since it was listed
		}
		if err != nil {
			return p, err
		}
		if !since.IsZero() && info.ModTime().Before(since) {
			p.Older++
			continue
		}
		name := filepath.Base(filePath)
		listed[name] = struct{}{}
		identity := readFile{Size: info.Size(), ModTimeUnixNano: info.ModTime().UnixNano()}
		stored, known := t.state.Files[name]
		switch {
		case known && stored == identity:
			p.Unchanged++
		case identity.Size == 0:
			t.state.Files[name] = identity
			t.dirty = true
			p.Empty++
		default:
			reason := "new"
			if known {
				reason = "changed"
				p.Changed++
			} else {
				p.New++
			}
			t.pending[filePath] = pendingFile{identity: identity, reason: reason}
			p.Files = append(p.Files, filePath)
		}
	}
	for name := range t.state.Files {
		if _, ok := listed[name]; !ok {
			delete(t.state.Files, name)
			t.dirty = true
		}
	}
	return p, nil
}

// reason tells why a pending file is read: "new" or "changed".
func (t *readFilesTracker) reason(filePath string) string {
	return t.pending[filePath].reason
}

// markRead records a file written to the output, with the identity it had when
// it was listed, and saves the state when the last save is old enough.
func (t *readFilesTracker) markRead(filePath string) error {
	pending, ok := t.pending[filePath]
	if !ok {
		return nil
	}
	t.state.Files[filepath.Base(filePath)] = pending.identity
	t.dirty = true
	if t.now().Sub(t.lastSave) >= readFilesSaveInterval {
		return t.save()
	}
	return nil
}

// save writes the state when it changed: to a temporary file in the same
// directory, synced, then renamed over the old one, so a crash leaves either
// the old state or the new one, never a partial file.
func (t *readFilesTracker) save() error {
	if !t.dirty {
		return nil
	}
	t.state.UpdatedAt = t.now().UTC()
	data, err := json.Marshal(t.state)
	if err != nil {
		return err
	}
	dir := filepath.Dir(t.path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, filepath.Base(t.path)+".tmp-*")
	if err != nil {
		return err
	}
	tmpPath := tmp.Name()
	defer func() { _ = os.Remove(tmpPath) }() // no-op once renamed
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Chmod(tmpPath, 0o644); err != nil {
		return err
	}
	if err := os.Rename(tmpPath, t.path); err != nil {
		return err
	}
	if d, err := os.Open(dir); err == nil {
		_ = d.Sync() // make the rename durable; best effort
		_ = d.Close()
	}
	t.dirty = false
	t.lastSave = t.now()
	return nil
}

// planNewFiles opens the state of a new_files input for an output and keeps
// only the files it still has to write. It prints what it found.
func planNewFiles(input config.Input, output config.Output, files []string) (*readFilesTracker, []string, error) {
	since, err := input.ModifiedSinceTime()
	if err != nil {
		return nil, nil, err
	}
	tracker, err := openReadFiles(input, output)
	if err != nil {
		return nil, nil, err
	}
	p, err := tracker.plan(files, since)
	if err != nil {
		return nil, nil, err
	}
	fmt.Printf("  new_files: to_read=%d (new=%d changed=%d) unchanged=%d empty=%d older=%d state=%s\n",
		len(p.Files), p.New, p.Changed, p.Unchanged, p.Empty, p.Older, tracker.path)
	return tracker, p.Files, nil
}

// printFileStarted logs the start of a file; in new_files it says why the file
// is read.
func printFileStarted(tracker *readFilesTracker, filePath string) {
	if tracker == nil {
		fmt.Printf("  file_started: %s\n", filepath.Base(filePath))
		return
	}
	fmt.Printf("  file_started: %s reason=%s\n", filepath.Base(filePath), tracker.reason(filePath))
}

// markFileRead records a written file when the input uses new_files.
func markFileRead(tracker *readFilesTracker, filePath string) error {
	if tracker == nil {
		return nil
	}
	if err := tracker.markRead(filePath); err != nil {
		return fmt.Errorf("save read files state: %w", err)
	}
	return nil
}

// saveReadFiles writes the state of a new_files input at the end of a run.
func saveReadFiles(tracker *readFilesTracker) error {
	if tracker == nil {
		return nil
	}
	if err := tracker.save(); err != nil {
		return fmt.Errorf("save read files state: %w", err)
	}
	return nil
}
