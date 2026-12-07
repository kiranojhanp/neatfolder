package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// runner builds an isolated command tree whose output is captured.
type runner struct {
	stdout      *bytes.Buffer
	stderr      *bytes.Buffer
	stdin       string
	interactive bool
}

func newRunner() *runner {
	return &runner{stdout: new(bytes.Buffer), stderr: new(bytes.Buffer)}
}

func (r *runner) run(args ...string) error {
	app := newApp(r.stdout, r.stderr)
	app.stdin = strings.NewReader(r.stdin)
	app.interactive = r.interactive
	root := app.rootCmd()
	root.SetArgs(args)
	root.SetOut(r.stdout)
	root.SetErr(r.stderr)
	return root.Execute()
}

func (r *runner) out() string    { return r.stdout.String() }
func (r *runner) errOut() string { return r.stderr.String() }

func writeFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatalf("creating parent of %s: %v", path, err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatalf("writing %s: %v", path, err)
	}
}

func exists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

func TestVersionCommand(t *testing.T) {
	// Override the ldflags-injected values so the assertion is exact rather
	// than "output contains the word neatfolder".
	oldVersion, oldCommit, oldDate := version, commit, date
	t.Cleanup(func() { version, commit, date = oldVersion, oldCommit, oldDate })
	version, commit, date = "1.2.3-test", "abc123", "2026-01-02T03:04:05Z"

	r := newRunner()
	if err := r.run("version"); err != nil {
		t.Fatalf("version returned error: %v", err)
	}

	want := "neatfolder 1.2.3-test (commit: abc123, built: 2026-01-02T03:04:05Z)\n" +
		"go: " + runtime.Version() + "\n"

	if got := r.out(); got != want {
		t.Errorf("version output =\n%q\nwant:\n%q", got, want)
	}
}

func TestHelpListsCoreFlags(t *testing.T) {
	r := newRunner()
	if err := r.run("--help"); err != nil {
		t.Fatalf("--help returned error: %v", err)
	}
	out := r.out()
	for _, want := range []string{"--method", "--dry-run", "--yes", "--db"} {
		if !strings.Contains(out, want) {
			t.Errorf("help output does not mention %q", want)
		}
	}
}

func TestDryRunDoesNotMoveFiles(t *testing.T) {
	dir := t.TempDir()
	db := filepath.Join(t.TempDir(), "history.db")
	writeFile(t, filepath.Join(dir, "photo.png"), "img")

	r := newRunner()
	if err := r.run(dir, "--dry-run", "--db", db); err != nil {
		t.Fatalf("dry run returned error: %v", err)
	}

	if !exists(filepath.Join(dir, "photo.png")) {
		t.Error("dry run moved the file out of the root")
	}
	if exists(filepath.Join(dir, "images")) {
		t.Error("dry run created the images directory")
	}
	if !strings.Contains(r.out(), "After") {
		t.Errorf("dry run output %q should show the planned structure", r.out())
	}
}

func TestNonInteractiveWithoutYesRefusesToMove(t *testing.T) {
	dir := t.TempDir()
	db := filepath.Join(t.TempDir(), "history.db")
	writeFile(t, filepath.Join(dir, "photo.png"), "img")

	r := newRunner()
	err := r.run(dir, "--db", db)
	if err == nil {
		t.Fatal("non-interactive run without --yes returned nil error")
	}
	if !strings.Contains(strings.ToLower(err.Error()+r.errOut()), "yes") {
		t.Errorf("refusal message should suggest --yes, got err=%v stderr=%q", err, r.errOut())
	}
	if !exists(filepath.Join(dir, "photo.png")) {
		t.Error("files were moved despite the refusal")
	}
}

func TestYesMovesFilesAndLogsOperation(t *testing.T) {
	dir := t.TempDir()
	db := filepath.Join(t.TempDir(), "history.db")
	writeFile(t, filepath.Join(dir, "photo.png"), "img")
	writeFile(t, filepath.Join(dir, "notes.md"), "doc")

	r := newRunner()
	if err := r.run(dir, "--yes", "--db", db); err != nil {
		t.Fatalf("organize returned error: %v", err)
	}

	if !exists(filepath.Join(dir, "images", "photo.png")) {
		t.Error("photo.png was not organised into images/")
	}
	if !exists(filepath.Join(dir, "documents", "notes.md")) {
		t.Error("notes.md was not organised into documents/")
	}
	if !strings.Contains(r.out(), "Organization complete") {
		t.Errorf("output %q should confirm completion", r.out())
	}

	history := newRunner()
	if err := history.run("history", "--db", db); err != nil {
		t.Fatalf("history returned error: %v", err)
	}
	if !strings.Contains(history.out(), "ORGANIZE") {
		t.Errorf("history output %q should contain the logged operation", history.out())
	}
}

func TestConfirmationAcceptedMovesFiles(t *testing.T) {
	dir := t.TempDir()
	db := filepath.Join(t.TempDir(), "history.db")
	writeFile(t, filepath.Join(dir, "photo.png"), "img")

	r := newRunner()
	r.interactive = true
	r.stdin = "y\n"

	if err := r.run(dir, "--db", db); err != nil {
		t.Fatalf("organize returned error: %v", err)
	}
	if !exists(filepath.Join(dir, "images", "photo.png")) {
		t.Error("confirming did not move the file")
	}
}

func TestConfirmationDeclinedLeavesFilesAlone(t *testing.T) {
	dir := t.TempDir()
	db := filepath.Join(t.TempDir(), "history.db")
	writeFile(t, filepath.Join(dir, "photo.png"), "img")

	r := newRunner()
	r.interactive = true
	r.stdin = "n\n"

	if err := r.run(dir, "--db", db); err != nil {
		t.Fatalf("organize returned error: %v", err)
	}
	if !exists(filepath.Join(dir, "photo.png")) {
		t.Error("declining the prompt still moved the file")
	}
	if !strings.Contains(strings.ToLower(r.out()), "cancel") {
		t.Errorf("output %q should report cancellation", r.out())
	}
}

func TestInvalidMethodIsUsageError(t *testing.T) {
	r := newRunner()
	err := r.run(t.TempDir(), "--dry-run", "--method", "nonsense")
	if err == nil {
		t.Fatal("invalid method returned nil error")
	}

	var exit *exitError
	if !asExitError(err, &exit) {
		t.Fatalf("error %v is not an exitError", err)
	}
	if exit.code != 2 {
		t.Errorf("exit code = %d, want 2 (usage)", exit.code)
	}
}

func TestInvalidSizeIsUsageError(t *testing.T) {
	r := newRunner()
	err := r.run(t.TempDir(), "--dry-run", "--max-size", "lots")
	if err == nil {
		t.Fatal("invalid size returned nil error")
	}
	var exit *exitError
	if !asExitError(err, &exit) || exit.code != 2 {
		t.Errorf("error %v should be a usage error (exit 2)", err)
	}
}

func TestMinSizeGreaterThanMaxIsUsageError(t *testing.T) {
	r := newRunner()
	err := r.run(t.TempDir(), "--dry-run", "--min-size", "10MB", "--max-size", "1KB")
	if err == nil {
		t.Fatal("min > max returned nil error")
	}
	var exit *exitError
	if !asExitError(err, &exit) || exit.code != 2 {
		t.Errorf("error %v should be a usage error (exit 2)", err)
	}
}

func TestHistoryJSONOutput(t *testing.T) {
	dir := t.TempDir()
	db := filepath.Join(t.TempDir(), "history.db")
	writeFile(t, filepath.Join(dir, "photo.png"), "img")

	setup := newRunner()
	if err := setup.run(dir, "--yes", "--db", db, "--quiet"); err != nil {
		t.Fatalf("organize: %v", err)
	}

	r := newRunner()
	if err := r.run("history", "--db", db, "--output", "json"); err != nil {
		t.Fatalf("history: %v", err)
	}

	var records []struct {
		ID             int64  `json:"id"`
		Directory      string `json:"directory"`
		FilesProcessed int    `json:"filesProcessed"`
		IsReversed     bool   `json:"isReversed"`
	}
	if err := json.Unmarshal([]byte(r.out()), &records); err != nil {
		t.Fatalf("history output is not valid JSON array: %v\n%s", err, r.out())
	}
	if len(records) != 1 {
		t.Fatalf("history JSON has %d records, want 1", len(records))
	}
	if records[0].Directory != dir || records[0].FilesProcessed != 1 {
		t.Errorf("record = %+v, want directory %s and 1 file", records[0], dir)
	}
}

func TestPreviewJSONOutput(t *testing.T) {
	dir := t.TempDir()
	db := filepath.Join(t.TempDir(), "history.db")
	writeFile(t, filepath.Join(dir, "photo.png"), "img")

	r := newRunner()
	if err := r.run(dir, "--dry-run", "--db", db, "--output", "json"); err != nil {
		t.Fatalf("preview: %v", err)
	}

	var preview struct {
		Before map[string][]string `json:"before"`
		After  map[string][]string `json:"after"`
	}
	if err := json.Unmarshal([]byte(r.out()), &preview); err != nil {
		t.Fatalf("preview output is not valid JSON: %v\n%s", err, r.out())
	}

	base := filepath.Base(dir)
	if got := preview.Before[base]; len(got) != 1 || got[0] != "photo.png" {
		t.Errorf("before[%s] = %v, want [photo.png]", base, got)
	}
	if got := preview.After[base+"/images"]; len(got) != 1 || got[0] != "photo.png" {
		t.Errorf("after[%s/images] = %v, want [photo.png]", base, got)
	}
}

func TestUndoAndRedoThroughCLI(t *testing.T) {
	dir := t.TempDir()
	db := filepath.Join(t.TempDir(), "history.db")
	writeFile(t, filepath.Join(dir, "photo.png"), "img")

	organize := newRunner()
	if err := organize.run(dir, "--yes", "--db", db, "--quiet"); err != nil {
		t.Fatalf("organize: %v", err)
	}
	if !exists(filepath.Join(dir, "images", "photo.png")) {
		t.Fatal("setup failed: file was not organized")
	}

	undo := newRunner()
	if err := undo.run("undo", "--db", db); err != nil {
		t.Fatalf("undo: %v", err)
	}
	if !exists(filepath.Join(dir, "photo.png")) {
		t.Error("undo did not restore the file")
	}

	redo := newRunner()
	if err := redo.run("redo", "--db", db); err != nil {
		t.Fatalf("redo: %v", err)
	}
	if !exists(filepath.Join(dir, "images", "photo.png")) {
		t.Error("redo did not re-apply the move")
	}
}

func TestUndoWithEmptyHistorySucceedsWithWarning(t *testing.T) {
	db := filepath.Join(t.TempDir(), "history.db")

	r := newRunner()
	if err := r.run("undo", "--db", db); err != nil {
		t.Fatalf("undo on empty history returned error: %v", err)
	}
	if !strings.Contains(strings.ToLower(r.out()), "no operation") {
		t.Errorf("output %q should explain there is nothing to undo", r.out())
	}
}

func TestStatsShowsTotals(t *testing.T) {
	dir := t.TempDir()
	db := filepath.Join(t.TempDir(), "history.db")
	writeFile(t, filepath.Join(dir, "photo.png"), "img")
	writeFile(t, filepath.Join(dir, "notes.md"), "doc")

	organize := newRunner()
	if err := organize.run(dir, "--yes", "--db", db, "--quiet"); err != nil {
		t.Fatalf("organize: %v", err)
	}

	r := newRunner()
	if err := r.run("stats", "--db", db, "--no-color"); err != nil {
		t.Fatalf("stats: %v", err)
	}

	// Exact lines: a bare "2" would also match the timestamp.
	for _, want := range []string{
		"Total operations: 1",
		"Total files processed: 2",
		"Total data processed: 6 B",
		"Available undos: 1",
		"Available redos: 0",
	} {
		if !strings.Contains(r.out(), want) {
			t.Errorf("stats output missing %q:\n%s", want, r.out())
		}
	}
}

func TestStatsJSONOutput(t *testing.T) {
	dir := t.TempDir()
	db := filepath.Join(t.TempDir(), "history.db")
	writeFile(t, filepath.Join(dir, "photo.png"), "hello")

	organize := newRunner()
	if err := organize.run(dir, "--yes", "--db", db, "--quiet"); err != nil {
		t.Fatalf("organize: %v", err)
	}

	r := newRunner()
	if err := r.run("stats", "--db", db, "--output", "json"); err != nil {
		t.Fatalf("stats: %v", err)
	}

	var stats struct {
		TotalOperations     int   `json:"totalOperations"`
		TotalFilesProcessed int   `json:"totalFilesProcessed"`
		TotalBytesProcessed int64 `json:"totalBytesProcessed"`
		AvailableUndos      int   `json:"availableUndos"`
		AvailableRedos      int   `json:"availableRedos"`
	}
	if err := json.Unmarshal([]byte(r.out()), &stats); err != nil {
		t.Fatalf("stats JSON invalid: %v\n%s", err, r.out())
	}

	want := struct {
		TotalOperations     int
		TotalFilesProcessed int
		TotalBytesProcessed int64
		AvailableUndos      int
		AvailableRedos      int
	}{1, 1, 5, 1, 0}

	if stats.TotalOperations != want.TotalOperations ||
		stats.TotalFilesProcessed != want.TotalFilesProcessed ||
		stats.TotalBytesProcessed != want.TotalBytesProcessed ||
		stats.AvailableUndos != want.AvailableUndos ||
		stats.AvailableRedos != want.AvailableRedos {
		t.Errorf("stats = %+v, want %+v", stats, want)
	}
}

func TestExportWritesFile(t *testing.T) {
	dir := t.TempDir()
	db := filepath.Join(t.TempDir(), "history.db")
	writeFile(t, filepath.Join(dir, "photo.png"), "img")

	organize := newRunner()
	if err := organize.run(dir, "--yes", "--db", db, "--quiet"); err != nil {
		t.Fatalf("organize: %v", err)
	}

	target := filepath.Join(t.TempDir(), "export.json")
	r := newRunner()
	if err := r.run("export", target, "--db", db, "--no-color"); err != nil {
		t.Fatalf("export: %v", err)
	}

	data, err := os.ReadFile(target)
	if err != nil {
		t.Fatalf("reading export: %v", err)
	}

	// Assert the document's contents, not merely that it parses: "{}" is valid
	// JSON and would pass a json.Valid check.
	var doc struct {
		ExportedAt   string `json:"exportedAt"`
		TotalRecords int    `json:"totalRecords"`
		History      []struct {
			Directory      string `json:"directory"`
			FilesProcessed int    `json:"filesProcessed"`
		} `json:"history"`
	}
	if err := json.Unmarshal(data, &doc); err != nil {
		t.Fatalf("exported file is not valid JSON: %v", err)
	}

	if doc.ExportedAt == "" {
		t.Error("exportedAt is empty")
	}
	if doc.TotalRecords != 1 || len(doc.History) != 1 {
		t.Fatalf("export has %d/%d records, want 1/1", doc.TotalRecords, len(doc.History))
	}
	if doc.History[0].Directory != dir {
		t.Errorf("exported directory = %q, want %q", doc.History[0].Directory, dir)
	}
	if doc.History[0].FilesProcessed != 1 {
		t.Errorf("exported FilesProcessed = %d, want 1", doc.History[0].FilesProcessed)
	}
}

func TestStructureRequiresOperationID(t *testing.T) {
	r := newRunner()
	err := r.run("structure", "--db", filepath.Join(t.TempDir(), "history.db"))
	if err == nil {
		t.Fatal("structure without an id returned nil error")
	}
	var exit *exitError
	if !asExitError(err, &exit) || exit.code != 2 {
		t.Errorf("error %v should be a usage error (exit 2)", err)
	}
}

func TestClearRemovesHistory(t *testing.T) {
	dir := t.TempDir()
	db := filepath.Join(t.TempDir(), "history.db")
	writeFile(t, filepath.Join(dir, "photo.png"), "img")

	organize := newRunner()
	if err := organize.run(dir, "--yes", "--db", db, "--quiet"); err != nil {
		t.Fatalf("organize: %v", err)
	}

	clear := newRunner()
	clear.interactive = true
	clear.stdin = "y\n"
	if err := clear.run("clear", "--db", db); err != nil {
		t.Fatalf("clear: %v", err)
	}

	history := newRunner()
	if err := history.run("history", "--db", db, "--output", "json"); err != nil {
		t.Fatalf("history: %v", err)
	}
	if strings.TrimSpace(history.out()) != "[]" {
		t.Errorf("history after clear = %q, want []", history.out())
	}
}

func TestQuietSuppressesSummary(t *testing.T) {
	dir := t.TempDir()
	db := filepath.Join(t.TempDir(), "history.db")
	writeFile(t, filepath.Join(dir, "photo.png"), "img")

	r := newRunner()
	if err := r.run(dir, "--yes", "--quiet", "--db", db); err != nil {
		t.Fatalf("organize: %v", err)
	}
	if strings.Contains(r.out(), "Organization Summary") {
		t.Errorf("quiet output contained a summary:\n%s", r.out())
	}
}

func TestUndoPartialFailureExitsNonZero(t *testing.T) {
	dir := t.TempDir()
	db := filepath.Join(t.TempDir(), "history.db")
	writeFile(t, filepath.Join(dir, "photo.png"), "img")
	writeFile(t, filepath.Join(dir, "notes.md"), "doc")

	organize := newRunner()
	if err := organize.run(dir, "--yes", "--db", db, "--quiet"); err != nil {
		t.Fatalf("organize: %v", err)
	}

	// Simulate the user moving one organised file away.
	if err := os.Rename(filepath.Join(dir, "images", "photo.png"), filepath.Join(t.TempDir(), "p.png")); err != nil {
		t.Fatalf("moving file: %v", err)
	}

	r := newRunner()
	err := r.run("undo", "--db", db, "--no-color")
	if err == nil {
		t.Fatal("a partial undo exited successfully")
	}

	var exit *exitError
	if !asExitError(err, &exit) || exit.code != 1 {
		t.Errorf("error %v = exit %v, want exit 1", err, exit)
	}
	if !strings.Contains(r.out(), "could not be restored") {
		t.Errorf("output %q should explain that some files could not be restored", r.out())
	}
	if !strings.Contains(r.out(), "photo.png") {
		t.Errorf("output %q should name the file that failed", r.out())
	}
}

func TestJSONModeAppliesWhenConfirmed(t *testing.T) {
	dir := t.TempDir()
	db := filepath.Join(t.TempDir(), "history.db")
	writeFile(t, filepath.Join(dir, "a.png"), "x")

	r := newRunner()
	if err := r.run(dir, "--yes", "--output", "json", "--db", db); err != nil {
		t.Fatalf("json run: %v", err)
	}

	// JSON output must describe a real run, not silently behave like --dry-run.
	if !exists(filepath.Join(dir, "images", "a.png")) {
		t.Fatal("--output json with --yes did not move the file")
	}

	var result struct {
		Applied     bool  `json:"applied"`
		OperationID int64 `json:"operationId"`
		Mappings    []struct {
			Source string `json:"source"`
			Target string `json:"target"`
		} `json:"mappings"`
	}
	if err := json.Unmarshal([]byte(r.out()), &result); err != nil {
		t.Fatalf("json run output invalid: %v\n%s", err, r.out())
	}
	if !result.Applied {
		t.Error("applied = false, want true")
	}
	if result.OperationID == 0 {
		t.Error("operationId = 0, want the logged operation id")
	}
	if len(result.Mappings) != 1 {
		t.Errorf("mappings = %d, want 1", len(result.Mappings))
	}
}

func TestJSONDryRunDoesNotApply(t *testing.T) {
	dir := t.TempDir()
	db := filepath.Join(t.TempDir(), "history.db")
	writeFile(t, filepath.Join(dir, "a.png"), "x")

	r := newRunner()
	if err := r.run(dir, "--dry-run", "--output", "json", "--db", db); err != nil {
		t.Fatalf("json dry run: %v", err)
	}

	if !exists(filepath.Join(dir, "a.png")) {
		t.Error("--dry-run moved the file")
	}
	if exists(filepath.Join(dir, "images")) {
		t.Error("--dry-run created the target directory")
	}

	var result struct {
		Applied bool `json:"applied"`
	}
	if err := json.Unmarshal([]byte(r.out()), &result); err != nil {
		t.Fatalf("json output invalid: %v\n%s", err, r.out())
	}
	if result.Applied {
		t.Error("applied = true for a dry run")
	}
}

func TestQuietSuppressesPreviewTrees(t *testing.T) {
	dir := t.TempDir()
	db := filepath.Join(t.TempDir(), "history.db")
	writeFile(t, filepath.Join(dir, "a.png"), "x")

	r := newRunner()
	if err := r.run(dir, "--yes", "--quiet", "--db", db); err != nil {
		t.Fatalf("run: %v", err)
	}

	for _, noisy := range []string{"Before:", "After (dry run):", "Previewing organization"} {
		if strings.Contains(r.out(), noisy) {
			t.Errorf("quiet output still contains %q:\n%s", noisy, r.out())
		}
	}
	if !strings.Contains(r.out(), "Organization complete") {
		t.Errorf("quiet output should still confirm the result:\n%s", r.out())
	}
}

func TestPlanOutputDescribesEachMove(t *testing.T) {
	dir := t.TempDir()
	db := filepath.Join(t.TempDir(), "history.db")
	writeFile(t, filepath.Join(dir, "a.png"), "x")
	writeFile(t, filepath.Join(dir, ".hidden"), "h")

	r := newRunner()
	if err := r.run(dir, "--dry-run", "--output", "plan", "--no-color", "--db", db); err != nil {
		t.Fatalf("plan: %v", err)
	}

	out := r.out()
	if !strings.HasPrefix(out, "PLAN ") {
		t.Errorf("plan output should start with PLAN:\n%s", out)
	}
	if !strings.Contains(out, "  move   a.png -> images/a.png") {
		t.Errorf("plan missing the exact move line:\n%s", out)
	}
	if !strings.Contains(out, "  skip   ") || !strings.Contains(out, ".hidden") {
		t.Errorf("plan should list the skipped dotfile:\n%s", out)
	}
	if !strings.Contains(out, "1 to move") {
		t.Errorf("plan should total the moves:\n%s", out)
	}
}

func TestPlanOutputMarksCollisionsAsRenames(t *testing.T) {
	dir := t.TempDir()
	db := filepath.Join(t.TempDir(), "history.db")
	writeFile(t, filepath.Join(dir, "one", "dup.txt"), "first")
	writeFile(t, filepath.Join(dir, "two", "dup.txt"), "second")

	r := newRunner()
	if err := r.run(dir, "--recursive", "--dry-run", "--output", "plan", "--no-color", "--db", db); err != nil {
		t.Fatalf("plan: %v", err)
	}

	out := r.out()
	if !strings.Contains(out, "  rename dup.txt -> documents/dup (1).txt") {
		t.Errorf("plan should show the collision rename:\n%s", out)
	}
}

func TestLargePreviewIsTruncated(t *testing.T) {
	dir := t.TempDir()
	db := filepath.Join(t.TempDir(), "history.db")
	for i := 0; i < 80; i++ {
		writeFile(t, filepath.Join(dir, fmt.Sprintf("f%02d.png", i)), "x")
	}

	r := newRunner()
	if err := r.run(dir, "--dry-run", "--no-color", "--db", db); err != nil {
		t.Fatalf("preview: %v", err)
	}

	out := r.out()
	if !strings.Contains(out, "more entries") {
		t.Errorf("large preview was not truncated:\n%s", out)
	}
	if lines := strings.Count(out, "\n"); lines > 150 {
		t.Errorf("preview printed %d lines, want a bounded amount", lines)
	}
}

// readOnlyFixture creates a directory containing one file in a read-only
// subdirectory, so moving the file out is impossible for a normal user.
func readOnlyFixture(t *testing.T) (dir, db string) {
	t.Helper()
	if os.Geteuid() == 0 {
		t.Skip("root can write to read-only directories")
	}

	dir = t.TempDir()
	db = filepath.Join(t.TempDir(), "history.db")
	locked := filepath.Join(dir, "locked")
	writeFile(t, filepath.Join(locked, "a.jpg"), "x")
	if err := os.Chmod(locked, 0o555); err != nil {
		t.Fatalf("chmod: %v", err)
	}
	t.Cleanup(func() { os.Chmod(locked, 0o755) })

	return dir, db
}

func TestFailedMovesExitNonZero(t *testing.T) {
	dir, db := readOnlyFixture(t)

	r := newRunner()
	err := r.run(dir, "--recursive", "--yes", "--db", db, "--no-color")
	if err == nil {
		t.Fatal("a run with a failed move exited successfully")
	}

	var exit *exitError
	if !asExitError(err, &exit) || exit.code != 1 {
		t.Errorf("error = %v, want a runtime failure (exit 1)", err)
	}
}

func TestQuietStillReportsErrors(t *testing.T) {
	dir, db := readOnlyFixture(t)

	r := newRunner()
	if err := r.run(dir, "--recursive", "--yes", "--quiet", "--db", db, "--no-color"); err == nil {
		t.Fatal("expected the run to fail")
	}

	// Quiet suppresses the preview and summary, never diagnostics.
	if !strings.Contains(r.errOut(), "read-only") {
		t.Errorf("stderr = %q, want an explanation of the read-only directory", r.errOut())
	}
}
