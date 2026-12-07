package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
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
	r := newRunner()
	if err := r.run("version"); err != nil {
		t.Fatalf("version returned error: %v", err)
	}
	if !strings.Contains(r.out(), "neatfolder") {
		t.Errorf("version output = %q, want it to mention neatfolder", r.out())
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
	if len(preview.Before) == 0 {
		t.Error("preview JSON has no before structure")
	}
	if len(preview.After) == 0 {
		t.Error("preview JSON has no after structure")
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
	if err := r.run("stats", "--db", db); err != nil {
		t.Fatalf("stats: %v", err)
	}
	if !strings.Contains(r.out(), "2") {
		t.Errorf("stats output %q should report 2 files processed", r.out())
	}
}

func TestStatsJSONOutput(t *testing.T) {
	db := filepath.Join(t.TempDir(), "history.db")

	r := newRunner()
	if err := r.run("stats", "--db", db, "--output", "json"); err != nil {
		t.Fatalf("stats: %v", err)
	}

	var stats struct {
		TotalOperations int `json:"totalOperations"`
	}
	if err := json.Unmarshal([]byte(r.out()), &stats); err != nil {
		t.Fatalf("stats JSON invalid: %v\n%s", err, r.out())
	}
	if stats.TotalOperations != 0 {
		t.Errorf("TotalOperations = %d, want 0", stats.TotalOperations)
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
	if err := r.run("export", target, "--db", db); err != nil {
		t.Fatalf("export: %v", err)
	}

	data, err := os.ReadFile(target)
	if err != nil {
		t.Fatalf("reading export: %v", err)
	}
	if !json.Valid(data) {
		t.Error("exported file is not valid JSON")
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
