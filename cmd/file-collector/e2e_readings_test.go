package main

// End-to-end tests of the postgres_readings output, against the table in
// sql/readings/readings.sql. Same requirements as e2e_test.go.

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// createReadingsTable creates the contract table of sql/readings/readings.sql
// in the test schema. With partitioned, the table is partitioned by source and
// year, as the end of that file shows.
func (e *e2eEnv) createReadingsTable(t *testing.T, partitioned bool, sources ...string) {
	t.Helper()
	ddl, err := os.ReadFile(filepath.Join("..", "..", "sql", "readings", "readings.sql"))
	if err != nil {
		t.Fatal(err)
	}
	stmt := string(ddl)
	stmt = stmt[strings.Index(stmt, "CREATE TABLE bronze.readings"):]
	stmt = stmt[:strings.Index(stmt, ");")+1]
	stmt = strings.Replace(stmt, "bronze.readings", e.schema+".readings", 1)
	if partitioned {
		stmt += " PARTITION BY LIST (source)"
	}
	mustExec(t, e.db, stmt)
	if !partitioned {
		return
	}
	for _, s := range sources {
		mustExec(t, e.db, fmt.Sprintf("CREATE TABLE %[1]s.readings__%[2]s PARTITION OF %[1]s.readings FOR VALUES IN ('%[2]s') PARTITION BY RANGE (ts)", e.schema, s))
		mustExec(t, e.db, fmt.Sprintf("CREATE TABLE %[1]s.readings__%[2]s__2026 PARTITION OF %[1]s.readings__%[2]s FOR VALUES FROM ('2026-01-01') TO ('2027-01-01')", e.schema, s))
	}
}

func (e *e2eEnv) readingsOutput(name, table string) string {
	return fmt.Sprintf(`        - name: %s
          type: postgres_readings
          enabled: true
          postgres_readings:
            host_env: E2E_PG_HOST
            port_env: E2E_PG_PORT
            user_env: E2E_PG_USER
            password_env: E2E_PG_PASSWORD
            database_env: E2E_PG_DB
            schema: %s
            table: %s
`, name, e.schema, table)
}

// writeFailing runs write and expects it to fail; it returns the output.
func (e *e2eEnv) writeFailing(t *testing.T, configPath, input string) string {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, e.bin, "write", "--config", configPath, "--input", input)
	cmd.Env = e.env
	out, err := cmd.CombinedOutput()
	if err == nil {
		t.Fatalf("file-collector write succeeded, expected a failure\n%s", out)
	}
	return string(out)
}

// A growing logger file written to a typed table and to the readings table in
// the same run: both get every complete line, each output resumes from its own
// state, and lines read again unchanged keep their ingested_at.
func TestE2EReadingsGrowingFileWithTypedOutput(t *testing.T) {
	e := setupE2E(t)
	e.createTable(t, "meteo", map[string]string{"RECORD": "BIGINT", "GHI_Avg": "DOUBLE PRECISION"})
	e.createReadingsTable(t, false)

	dataDir, stateDir := t.TempDir(), t.TempDir()
	dataFile := filepath.Join(dataDir, "logger_meteo.dat")
	header := strings.Join([]string{
		`"TOA5","logger","CR1000X","1","OS","prog","1","Meteo"`,
		`"TIMESTAMP","RECORD","GHI_Avg"`,
		`"TS","RN","W/m^2"`,
		`"","","Avg"`,
	}, "\n") + "\n"
	lines := []string{
		`"2026-10-27 10:00:00",1,800.5`,
		`"2026-10-27 10:01:00",2,NAN`,
		`"2026-10-27 10:02:00",3,820`,
	}
	writeFile(t, dataFile, header+strings.Join(lines, "\n")+"\n"+`"2026-10-27 10:03:00",4,83`, time.Time{})

	configPath := filepath.Join(t.TempDir(), "meteo.yml")
	writeFile(t, configPath, fmt.Sprintf(`inputs:
  - name: e2e__meteo
    directory: %s
    mode: growing_file
    replay_lines: 2
    state_directory: %s
    skip_lines: 4
    header_columns: [TIMESTAMP, RECORD, GHI_Avg]
    timestamp_column: ts
    timestamp_source_columns: [TIMESTAMP]
    timestamp_layouts: ["2006-01-02 15:04:05"]
    delimiter: ","
    include: ["logger_meteo.dat"]
    columns:
      RECORD: {type: int64}
      GHI_Avg: {type: float64}
    readings:
      source: meteo
      plant: site_a
      device: logger
      raw: true
`, dataDir, stateDir)+e.storageBlock("meteo", "do_update")+e.readingsOutput("readings", "readings"), time.Time{})

	out := e.write(t, configPath, "e2e__meteo")
	if n := e.count(t, "meteo"); n != 3 {
		t.Fatalf("typed table: expected 3 rows, got %d\n%s", n, out)
	}
	if n := e.count(t, "readings"); n != 3 {
		t.Fatalf("readings table: expected 3 rows, got %d\n%s", n, out)
	}
	if entries, _ := os.ReadDir(stateDir); len(entries) != 2 {
		t.Fatalf("expected one state file per output, got %d", len(entries))
	}

	var source, plant, device, subdevice, recordKey, protocol, payload, raw, version string
	if err := e.db.QueryRow(`SELECT source, plant, device, subdevice, record_key, protocol, payload::text, convert_from(raw, 'UTF8'), collector_version
		FROM `+e.schema+`.readings WHERE ts = '2026-10-27 10:01:00+00'`).Scan(&source, &plant, &device, &subdevice, &recordKey, &protocol, &payload, &raw, &version); err != nil {
		t.Fatal(err)
	}
	if source != "meteo" || plant != "site_a" || device != "logger" || subdevice != "" || recordKey != "" || protocol != "file" {
		t.Fatalf("identity: %q %q %q %q %q %q", source, plant, device, subdevice, recordKey, protocol)
	}
	if want := `{"meta": {"file": "logger_meteo.dat", "line": 6}, "fields": {"RECORD": 2, "GHI_Avg": "NaN"}}`; payload != want {
		t.Fatalf("payload = %s, want %s", payload, want)
	}
	if raw != lines[1] {
		t.Fatalf("raw = %q, want the line as read %q", raw, lines[1])
	}
	if !strings.HasPrefix(version, "dev+") {
		t.Fatalf("collector_version = %q", version)
	}

	var firstIngest time.Time
	if err := e.db.QueryRow(`SELECT max(ingested_at) FROM ` + e.schema + `.readings`).Scan(&firstIngest); err != nil {
		t.Fatal(err)
	}

	// The held line is completed and a new one arrives; the run replays the
	// last two lines, which have not changed.
	appendFile(t, dataFile, "0.25\n"+`"2026-10-27 10:04:00",5,840`+"\n")
	out = e.write(t, configPath, "e2e__meteo")
	if n := e.count(t, "readings"); n != 5 {
		t.Fatalf("second run: expected 5 rows, got %d\n%s", n, out)
	}
	var changed int
	if err := e.db.QueryRow(`SELECT count(*) FROM `+e.schema+`.readings WHERE ingested_at > $1`, firstIngest).Scan(&changed); err != nil {
		t.Fatal(err)
	}
	if changed != 2 {
		t.Fatalf("only the 2 new rows may be written, %d rows got a new ingested_at\n%s", changed, out)
	}
	var ghi float64
	if err := e.db.QueryRow(`SELECT (payload->'fields'->>'GHI_Avg')::float8 FROM ` + e.schema + `.readings WHERE ts = '2026-10-27 10:03:00+00'`).Scan(&ghi); err != nil {
		t.Fatal(err)
	}
	if ghi != 830.25 {
		t.Fatalf("the held line must be read complete (830.25), got %v", ghi)
	}
	if !strings.Contains(out, "rows_written: 2") {
		t.Fatalf("expected rows_written: 2 in the output:\n%s", out)
	}
}

// A file that interleaves several devices and repeats timestamps, written to a
// table partitioned by source and year: subdevice_column and record_key tell
// the rows apart, and a changed value replaces the stored one.
func TestE2EReadingsPartitionedSubdevicesAndCorrections(t *testing.T) {
	e := setupE2E(t)
	e.createReadingsTable(t, true, "inverters")

	dataDir := t.TempDir()
	dataFile := filepath.Join(dataDir, "inverters.csv")
	writeFile(t, dataFile, "ts;addr;power\n"+
		"2026-05-01T10:00:00Z;1;10,5\n"+
		"2026-05-01T10:00:00Z;2;11,5\n"+
		"2026-05-01T10:00:00Z;2;11,5\n"+ // repeated line: its own row with record_key
		"2026-05-01T10:01:00Z;1;12\n", time.Time{})

	configPath := filepath.Join(t.TempDir(), "inverters.yml")
	writeFile(t, configPath, fmt.Sprintf(`inputs:
  - name: e2e__inverters
    directory: %s
    mode: latest
    timestamp_column: ts
    delimiter: ";"
    decimal_comma: true
    include: ["inverters.csv"]
    columns:
      addr: {type: int64}
      power: {type: float64}
    readings:
      source: inverters
      plant: site_b
      subdevice_column: addr
      record_key: line_number
    storage:
      outputs:
`, dataDir)+e.readingsOutput("readings", "readings"), time.Time{})

	out := e.write(t, configPath, "e2e__inverters")
	if n := e.count(t, "readings"); n != 4 {
		t.Fatalf("expected 4 rows, got %d\n%s", n, out)
	}
	var subdevices string
	if err := e.db.QueryRow(`SELECT string_agg(DISTINCT subdevice, ',' ORDER BY subdevice) FROM ` + e.schema + `.readings`).Scan(&subdevices); err != nil {
		t.Fatal(err)
	}
	if subdevices != "1,2" {
		t.Fatalf("subdevices = %q", subdevices)
	}
	var device string
	if err := e.db.QueryRow(`SELECT DISTINCT device FROM ` + e.schema + `.readings`).Scan(&device); err != nil {
		t.Fatal(err)
	}
	if device != "inverters.csv" {
		t.Fatalf("device must default to the file name, got %q", device)
	}

	// The file is rewritten with a corrected value: that row is replaced.
	writeFile(t, dataFile, "ts;addr;power\n"+
		"2026-05-01T10:00:00Z;1;10,75\n"+
		"2026-05-01T10:00:00Z;2;11,5\n"+
		"2026-05-01T10:00:00Z;2;11,5\n"+
		"2026-05-01T10:01:00Z;1;12\n", time.Time{})
	out = e.write(t, configPath, "e2e__inverters")
	if !strings.Contains(out, "rows_written: 1") {
		t.Fatalf("expected only the corrected row to be written:\n%s", out)
	}
	var power float64
	if err := e.db.QueryRow(`SELECT (payload->'fields'->>'power')::float8 FROM ` + e.schema + `.readings WHERE subdevice = '1' AND record_key = '2'`).Scan(&power); err != nil {
		t.Fatal(err)
	}
	if power != 10.75 {
		t.Fatalf("corrected value = %v, want 10.75", power)
	}
	// The rows read again without changes are not even locked: a lock sets xmax
	// and is written to the WAL. Only the replaced row has it set.
	var touched string
	if err := e.db.QueryRow(`SELECT coalesce(string_agg(record_key, ',' ORDER BY record_key), '') FROM ` + e.schema + `.readings WHERE xmax::text <> '0'`).Scan(&touched); err != nil {
		t.Fatal(err)
	}
	if touched != "2" {
		t.Fatalf("rows touched by the second read = %q, want only the corrected one (2)", touched)
	}
}

// A table that does not meet the contract stops that output with a clear
// message, and the other outputs of the input are still written.
func TestE2EReadingsContractCheck(t *testing.T) {
	e := setupE2E(t)
	e.createTable(t, "power", map[string]string{"power": "DOUBLE PRECISION"})
	// No unique key on the six key columns.
	mustExec(t, e.db, `CREATE TABLE `+e.schema+`.bad_readings (source text NOT NULL, plant text NOT NULL, device text NOT NULL,
		subdevice text NOT NULL DEFAULT '', ts timestamptz NOT NULL, record_key text NOT NULL DEFAULT '', payload jsonb NOT NULL)`)

	dataDir := t.TempDir()
	writeFile(t, filepath.Join(dataDir, "power.csv"), "ts;power\n2026-05-01T10:00:00Z;10\n", time.Time{})
	configPath := filepath.Join(t.TempDir(), "power.yml")
	writeFile(t, configPath, fmt.Sprintf(`inputs:
  - name: e2e__power
    directory: %s
    mode: latest
    timestamp_column: ts
    delimiter: ";"
    include: ["power.csv"]
    readings:
      source: power
      plant: site_c
    storage:
      outputs:
`, dataDir)+e.readingsOutput("bad", "bad_readings")+strings.Replace(e.storageBlock("power", "do_update"), "    storage:\n      outputs:\n", "", 1), time.Time{})

	out := e.writeFailing(t, configPath, "e2e__power")
	if !strings.Contains(out, "has no primary key or unique index on (source, plant, device, subdevice, ts, record_key)") {
		t.Fatalf("expected the contract error, got:\n%s", out)
	}
	if n := e.count(t, "power"); n != 1 {
		t.Fatalf("the typed output must still be written, got %d rows\n%s", n, out)
	}
}

// Daily files read with new_files, to a typed table and to the readings table
// in the same run: each output records what it read, a second run reads
// nothing, a rewritten file and a new one are read on the next run, a file
// older than modified_since is never read and an empty file is recorded
// without reading.
func TestE2ENewFilesReadsOnlyNewAndChangedFiles(t *testing.T) {
	e := setupE2E(t)
	e.createTable(t, "pvstand", map[string]string{"Pmax": "DOUBLE PRECISION"})
	e.createReadingsTable(t, false)

	dataDir, stateDir := t.TempDir(), t.TempDir()
	day := func(d, pmax string) string {
		return "Date\ttime\tPmax\n" +
			d + "\t10:00:00\t" + pmax + "\n" +
			d + "\t10:05:00\t" + pmax + "\n"
	}
	since := time.Date(2026, 10, 25, 0, 0, 0, 0, time.UTC)
	writeFile(t, filepath.Join(dataDir, "a.iud"), day("24.10.2026", "240.0"), since.Add(-time.Hour))
	writeFile(t, filepath.Join(dataDir, "b.iud"), day("25.10.2026", "250.0"), since.Add(24*time.Hour))
	writeFile(t, filepath.Join(dataDir, "c.iud"), day("26.10.2026", "260.0"), since.Add(48*time.Hour))
	writeFile(t, filepath.Join(dataDir, "empty.iud"), "", since.Add(49*time.Hour))

	configPath := filepath.Join(t.TempDir(), "pvstand.yml")
	writeFile(t, configPath, fmt.Sprintf(`inputs:
  - name: e2e__pvstand
    directory: %s
    mode: new_files
    state_directory: %s
    modified_since: "2026-10-25"
    timestamp_column: ts
    timestamp_source_columns: [Date, time]
    timestamp_layouts: ["02.01.2006 15:04:05"]
    include: ["*.iud"]
    columns:
      "Pmax": {type: float64}
    readings:
      source: pvstand_iv
      plant: site_a
      device: module_1
`, dataDir, stateDir)+e.storageBlock("pvstand", "do_nothing")+e.readingsOutput("readings", "readings"), time.Time{})

	out := e.write(t, configPath, "e2e__pvstand")
	if got := strings.Count(out, "new_files: to_read=2 (new=2 changed=0) unchanged=0 empty=1 older=1"); got != 2 {
		t.Fatalf("expected the same plan for both outputs, got %d\n%s", got, out)
	}
	if n := e.count(t, "pvstand"); n != 4 {
		t.Fatalf("typed table: expected the 4 rows of b and c, got %d\n%s", n, out)
	}
	if n := e.count(t, "readings"); n != 4 {
		t.Fatalf("readings table: expected 4 rows, got %d\n%s", n, out)
	}
	states, _ := filepath.Glob(filepath.Join(stateDir, "*.files.json"))
	if len(states) != 2 {
		t.Fatalf("expected one read-files state per output, got %v", states)
	}

	out = e.write(t, configPath, "e2e__pvstand")
	if got := strings.Count(out, "new_files: to_read=0 (new=0 changed=0) unchanged=3 empty=0 older=1"); got != 2 {
		t.Fatalf("second run must read nothing\n%s", out)
	}
	if strings.Contains(out, "file_started") {
		t.Fatalf("second run read a file\n%s", out)
	}

	// c is rewritten with another value and d appears: both are read; the
	// readings table takes the new value, the typed table (do_nothing) keeps
	// the old one.
	writeFile(t, filepath.Join(dataDir, "c.iud"), day("26.10.2026", "999.5"), since.Add(50*time.Hour))
	writeFile(t, filepath.Join(dataDir, "d.iud"), day("27.10.2026", "270.0"), since.Add(72*time.Hour))
	out = e.write(t, configPath, "e2e__pvstand")
	if got := strings.Count(out, "new_files: to_read=2 (new=1 changed=1) unchanged=2 empty=0 older=1"); got != 2 {
		t.Fatalf("third run must read c (changed) and d (new)\n%s", out)
	}
	if !strings.Contains(out, "file_started: c.iud reason=changed") || !strings.Contains(out, "file_started: d.iud reason=new") {
		t.Fatalf("expected the reason of each file\n%s", out)
	}
	if n := e.count(t, "readings"); n != 6 {
		t.Fatalf("readings table: expected 6 rows, got %d\n%s", n, out)
	}
	var readingsPmax, typedPmax float64
	if err := e.db.QueryRow(`SELECT (payload->'fields'->>'Pmax')::float8 FROM ` + e.schema + `.readings WHERE ts = '2026-10-26 10:00:00+00'`).Scan(&readingsPmax); err != nil {
		t.Fatal(err)
	}
	if err := e.db.QueryRow(`SELECT pmax FROM ` + e.schema + `.pvstand WHERE ts = '2026-10-26 10:00:00+00'`).Scan(&typedPmax); err != nil {
		t.Fatal(err)
	}
	if readingsPmax != 999.5 || typedPmax != 260 {
		t.Fatalf("Pmax readings=%v typed=%v, want 999.5 and 260", readingsPmax, typedPmax)
	}
}
