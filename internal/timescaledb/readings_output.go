package timescaledb

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/atamostec/file-collector/internal/config"
	"github.com/atamostec/file-collector/internal/promtextfile"
	"github.com/atamostec/file-collector/internal/readings"
	"github.com/atamostec/file-collector/internal/tabular"
)

// readingsProtocol is the protocol column of every row this collector writes.
const readingsProtocol = "file"

// WriteInputFilesToReadings writes the rows of files to a postgres_readings
// output: one row per line (one per file for XML), identified by the input's
// readings settings. Files are written one at a time, each in its own
// transaction; growing_file inputs resume from this output's own state.
func WriteInputFilesToReadings(ctx context.Context, input config.Input, output config.Output, files []string, collectorVersion string) (*WriteResult, error) {
	connCfg, err := ResolveOutput(output)
	if err != nil {
		return nil, err
	}
	opts, err := buildReadOptions(input)
	if err != nil {
		return nil, err
	}

	// new_files: keep only what this output has not read yet. With nothing to
	// read, the run does not connect to the database at all.
	var tracker *readFilesTracker
	if input.Mode == "new_files" {
		tracker, files, err = planNewFiles(input, output, files)
		if err != nil {
			return nil, err
		}
		if len(files) == 0 {
			return &WriteResult{}, tracker.save()
		}
	}

	db, err := sql.Open("pgx", connCfg.DSN())
	if err != nil {
		return nil, err
	}
	defer func() { _ = db.Close() }()
	if err := db.PingContext(ctx); err != nil {
		return nil, err
	}

	table, err := readings.Prepare(ctx, db, connCfg.Schema, connCfg.Table)
	if err != nil {
		return nil, err
	}
	if len(table.Skipped) > 0 {
		fmt.Printf("  output_warning: %s has no column %s; not written\n", table.Target(), strings.Join(table.Skipped, ", "))
	}

	builder := newReadingBuilder(input, collectorVersion)
	result := &WriteResult{}
	var firstErr error
	growingFile := newestFile(files)
	for _, filePath := range files {
		printFileStarted(tracker, filePath)
		fileStartedAt := time.Now()
		fileOpts := opts
		fileOpts.HoldUnterminatedLastLine = filePath == growingFile
		written, err := writeReadingsFile(ctx, db, table, connCfg, input, output, filePath, fileOpts, builder)
		if err != nil {
			fmt.Printf("  file_failed: %s err=%v\n", filepath.Base(filePath), err)
			if firstErr == nil {
				firstErr = fmt.Errorf("write %s: %w", filePath, err)
			}
			continue
		}
		result.RowsInserted += written
		fmt.Printf("  file_completed: %s rows_written=%d elapsed=%s\n", filepath.Base(filePath), written, time.Since(fileStartedAt).Round(time.Millisecond))
		if err := markFileRead(tracker, filePath); err != nil && firstErr == nil {
			firstErr = err
		}
	}
	if err := saveReadFiles(tracker); err != nil && firstErr == nil {
		firstErr = err
	}
	return result, firstErr
}

func writeReadingsFile(ctx context.Context, db *sql.DB, table *readings.Table, connCfg *ConnectionConfig, input config.Input, output config.Output, filePath string, opts tabular.TypedReadOptions, builder *readingBuilder) (int, error) {
	opts.OnSkippedRow = func(row tabular.SkippedRow) {
		fmt.Printf("  skipped_row: file=%s line=%d reason=%q raw=%q\n", filepath.Base(filePath), row.LineNumber, row.Reason, row.Raw)
	}

	var existingState *fileResumeState
	if input.Mode == "growing_file" {
		state, err := loadResumeState(input, output)
		if err != nil {
			return 0, fmt.Errorf("load resume state: %w", err)
		}
		existingState = state

		fileInfo, err := os.Stat(filePath)
		if err != nil {
			return 0, err
		}
		plan := buildResumePlan(existingState, filePath, fileInfo, input.ReplayLines)
		if plan.SkipUnchanged {
			fmt.Printf("  file_skipped: %s reason=unchanged\n", filepath.Base(filePath))
			return 0, nil
		}
		opts.StartOffset = plan.StartOffset
		opts.StartLineNumber = plan.StartLineNumber
		if plan.StartOffset > 0 {
			fmt.Printf("  file_resume: %s offset=%d line=%d replay_lines=%d\n", filepath.Base(filePath), plan.StartOffset, plan.StartLineNumber, input.ReplayLines)
		}
	}

	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer func() { _ = tx.Rollback() }()

	batchSize := output.PostgresReadings.BatchSize
	batch := make([]readings.Reading, 0, batchSize)
	var written int64
	flush := func() error {
		n, err := table.Upsert(ctx, tx, batch, batchSize)
		written += n
		batch = batch[:0]
		return err
	}

	checkpoints := make([]resumeCheckpoint, 0, max(1, input.ReplayLines+1))
	var latestRow *tabular.TypedRow
	err = tabular.ForEachTypedRow(filePath, opts, func(row tabular.TypedRow) error {
		reading, err := builder.build(filePath, row)
		if err != nil {
			return err
		}
		batch = append(batch, reading)
		if len(batch) >= batchSize {
			if err := flush(); err != nil {
				return fmt.Errorf("write batch ending at line %d: %w", row.LineNumber, err)
			}
		}
		if input.Mode == "growing_file" {
			checkpoints = append(checkpoints, resumeCheckpoint{LineNumber: row.LineNumber, NextOffset: row.NextByteOffset})
			checkpoints = trimResumeCheckpoints(checkpoints, input.ReplayLines)
		}
		rowCopy := row
		latestRow = &rowCopy
		return nil
	})
	if err != nil {
		return int(written), err
	}
	if err := flush(); err != nil {
		return int(written), fmt.Errorf("write last batch: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return int(written), err
	}

	if latestRow != nil && input.PrometheusTextfile.Enabled {
		if err := promtextfile.ExportInputMetrics(input, *latestRow); err != nil {
			return int(written), fmt.Errorf("export prometheus textfile: %w", err)
		}
	}

	if input.Mode == "growing_file" {
		fileInfo, err := os.Stat(filePath)
		if err != nil {
			return int(written), err
		}
		state := &fileResumeState{
			InputName:           input.Name,
			Schema:              connCfg.Schema,
			Table:               connCfg.Table,
			FilePath:            filePath,
			FileSize:            fileInfo.Size(),
			FileModTimeUnixNano: fileInfo.ModTime().UnixNano(),
		}
		if existingState != nil && len(checkpoints) == 0 {
			state.Checkpoints = existingState.Checkpoints
		} else {
			state.Checkpoints = checkpoints
		}
		if err := saveResumeState(input, output, state); err != nil {
			return int(written), fmt.Errorf("save resume state: %w", err)
		}
	}
	return int(written), nil
}

// readingBuilder turns the rows of an input's files into readings.
type readingBuilder struct {
	cfg              config.ReadingsConfig
	timestampColumn  string
	skipColumns      map[string]bool // the timestamp and the columns it is built from
	jsonColumns      map[string]bool // columns declared as json or jsonb
	collectorVersion string
}

func newReadingBuilder(input config.Input, collectorVersion string) *readingBuilder {
	b := &readingBuilder{
		cfg:              input.Readings,
		timestampColumn:  input.TimestampColumn,
		skipColumns:      map[string]bool{input.TimestampColumn: true},
		jsonColumns:      map[string]bool{},
		collectorVersion: collectorVersion,
	}
	for _, c := range input.TimestampSourceColumns {
		b.skipColumns[c] = true
	}
	for name, c := range input.Columns {
		if c.Type == "json" || c.Type == "jsonb" {
			b.jsonColumns[name] = true
		}
	}
	for _, f := range input.XML.Fields {
		if f.Type == "json" || f.Type == "jsonb" {
			b.jsonColumns[f.Name] = true
		}
	}
	return b
}

// build makes the reading of one row:
//   - device: readings.device, or the file name;
//   - subdevice: the value of readings.subdevice_column, or ”;
//   - record_key: ” or the line number (readings.record_key: line_number);
//   - payload: every named column but the timestamp ones in fields, under
//     their names in the file, and the file and line in meta;
//   - raw: the line as read, when readings.raw is set.
func (b *readingBuilder) build(filePath string, row tabular.TypedRow) (readings.Reading, error) {
	ts, ok := row.Values[b.timestampColumn].(time.Time)
	if !ok {
		return readings.Reading{}, fmt.Errorf("timestamp column %q is not parsed as time at line %d", b.timestampColumn, row.LineNumber)
	}

	fileName := filepath.Base(filePath)
	r := readings.Reading{
		Source:           b.cfg.Source,
		Plant:            b.cfg.Plant,
		Device:           b.cfg.Device,
		Timestamp:        ts,
		Protocol:         readingsProtocol,
		Fields:           make(map[string]any, len(row.Values)),
		Meta:             map[string]any{"file": fileName, "line": row.LineNumber},
		CollectorVersion: b.collectorVersion,
	}
	if r.Device == "" {
		r.Device = fileName
	}
	if b.cfg.SubdeviceColumn != "" {
		v, ok := row.Values[b.cfg.SubdeviceColumn]
		if !ok || v == nil {
			return readings.Reading{}, fmt.Errorf("subdevice column %q has no value at line %d", b.cfg.SubdeviceColumn, row.LineNumber)
		}
		r.Subdevice = fmt.Sprint(readings.NormalizeValue(v))
	}
	if b.cfg.RecordKey == "line_number" {
		r.RecordKey = strconv.Itoa(row.LineNumber)
	}
	if b.cfg.Raw && row.Line != "" {
		r.Raw = []byte(row.Line)
	}

	for name, v := range row.Values {
		// A header with a trailing delimiter yields a column without a name:
		// it carries no value of its own (the line is still in raw).
		if b.skipColumns[name] || strings.TrimSpace(name) == "" {
			continue
		}
		if s, ok := v.(string); ok && b.jsonColumns[name] && json.Valid([]byte(s)) {
			// Kept as JSON, not as a string holding JSON.
			v = json.RawMessage(s)
		}
		r.Fields[name] = v
	}
	return r, nil
}
