package store

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/kiranojhanp/neatfolder/internal/organize"
	"github.com/kiranojhanp/neatfolder/internal/plan"
)

func newStore(t *testing.T) *Store {
	t.Helper()
	s, err := Open(":memory:")
	if err != nil {
		t.Fatalf("opening in-memory store: %v", err)
	}
	t.Cleanup(func() {
		if err := s.Close(); err != nil {
			t.Errorf("closing store: %v", err)
		}
	})
	return s
}

func writeFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatalf("creating parent of %s: %v", path, err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatalf("writing %s: %v", path, err)
	}
}

// organiseRealFiles runs the organizer against a temp directory and returns the
// resulting record, so undo and redo are tested against real moves.
func organiseRealFiles(t *testing.T) (organize.Result, string) {
	t.Helper()
	root := t.TempDir()
	writeFile(t, filepath.Join(root, "photo.png"), "img")
	writeFile(t, filepath.Join(root, "notes.md"), "doc")

	result, err := organize.Run(context.Background(), root, organize.Options{
		Method: plan.MethodExtension, MaxDepth: 5,
	})
	if err != nil {
		t.Fatalf("organise.Run: %v", err)
	}
	return result, root
}

func TestOpenCreatesEmptySchema(t *testing.T) {
	s := newStore(t)

	stats, err := s.Stats()
	if err != nil {
		t.Fatalf("Stats: %v", err)
	}
	if stats.TotalOperations != 0 {
		t.Errorf("TotalOperations = %d, want 0", stats.TotalOperations)
	}
	if stats.LastOperation != nil {
		t.Errorf("LastOperation = %v, want nil", stats.LastOperation)
	}
}

func TestLogPersistsAllFields(t *testing.T) {
	s := newStore(t)
	modified := time.Date(2024, time.January, 2, 3, 4, 5, 0, time.UTC)

	record := Record{
		Directory:      "/tmp/example",
		Method:         "extension",
		FilesProcessed: 2,
		BytesMoved:     1500,
		Duration:       1.25,
		Before:         map[string][]string{"example": {"a.png", "b.md"}},
		After:          map[string][]string{"example/images": {"a.png"}, "example/documents": {"b.md"}},
		Mappings: []organize.Mapping{{
			SourcePath: "/tmp/example/a.png",
			TargetPath: "/tmp/example/images/a.png",
			Size:       1000,
			Modified:   modified,
		}},
		Errors:  []string{"boom"},
		Skipped: []string{"skip me"},
	}

	id, err := s.Log(record)
	if err != nil {
		t.Fatalf("Log: %v", err)
	}
	if id <= 0 {
		t.Fatalf("Log returned id %d, want positive", id)
	}

	history, err := s.History(10, "")
	if err != nil {
		t.Fatalf("History: %v", err)
	}
	if len(history) != 1 {
		t.Fatalf("History returned %d records, want 1", len(history))
	}

	got := history[0]
	if got.Directory != record.Directory {
		t.Errorf("Directory = %q, want %q", got.Directory, record.Directory)
	}
	if got.Method != record.Method {
		t.Errorf("Method = %q, want %q", got.Method, record.Method)
	}
	if got.FilesProcessed != 2 || got.BytesMoved != 1500 {
		t.Errorf("counters = %d/%d, want 2/1500", got.FilesProcessed, got.BytesMoved)
	}
	if got.Duration != 1.25 {
		t.Errorf("Duration = %v, want 1.25", got.Duration)
	}
	if len(got.Before["example"]) != 2 {
		t.Errorf("Before = %v, want two files under example", got.Before)
	}
	if len(got.After["example/images"]) != 1 {
		t.Errorf("After = %v, want one file under example/images", got.After)
	}
	if len(got.Mappings) != 1 || got.Mappings[0].SourcePath != "/tmp/example/a.png" {
		t.Errorf("Mappings = %+v, want one mapping for a.png", got.Mappings)
	}
	if !got.Mappings[0].Modified.Equal(modified) {
		t.Errorf("Modified = %v, want %v", got.Mappings[0].Modified, modified)
	}
	if len(got.Errors) != 1 || got.Errors[0] != "boom" {
		t.Errorf("Errors = %v, want [boom]", got.Errors)
	}
	if len(got.Skipped) != 1 || got.Skipped[0] != "skip me" {
		t.Errorf("Skipped = %v, want [skip me]", got.Skipped)
	}
	if got.IsReversed {
		t.Error("IsReversed = true, want false")
	}
}

func TestHistoryIsNewestFirstAndLimited(t *testing.T) {
	s := newStore(t)
	base := time.Date(2024, time.January, 1, 0, 0, 0, 0, time.UTC)

	for i := 0; i < 3; i++ {
		if _, err := s.Log(Record{
			Timestamp: base.Add(time.Duration(i) * time.Hour),
			Directory: "/tmp/dir" + string(rune('a'+i)),
			Method:    "extension",
		}); err != nil {
			t.Fatalf("Log %d: %v", i, err)
		}
	}

	history, err := s.History(2, "")
	if err != nil {
		t.Fatalf("History: %v", err)
	}
	if len(history) != 2 {
		t.Fatalf("History(2) returned %d records, want 2", len(history))
	}
	if history[0].Directory != "/tmp/dirc" || history[1].Directory != "/tmp/dirb" {
		t.Errorf("history order = %q, %q; want dir c then b",
			history[0].Directory, history[1].Directory)
	}
}

func TestHistoryFiltersByDirectory(t *testing.T) {
	s := newStore(t)
	for _, dir := range []string{"/tmp/a", "/tmp/b", "/tmp/a"} {
		if _, err := s.Log(Record{Directory: dir, Method: "extension"}); err != nil {
			t.Fatalf("Log: %v", err)
		}
	}

	history, err := s.History(10, "/tmp/a")
	if err != nil {
		t.Fatalf("History: %v", err)
	}
	if len(history) != 2 {
		t.Fatalf("History(/tmp/a) returned %d, want 2", len(history))
	}
	for _, record := range history {
		if record.Directory != "/tmp/a" {
			t.Errorf("unexpected directory %q", record.Directory)
		}
	}
}

func TestUndoRestoresFilesAndMarksOperation(t *testing.T) {
	s := newStore(t)
	result, root := organiseRealFiles(t)

	id, err := s.Log(RecordFromResult(result))
	if err != nil {
		t.Fatalf("Log: %v", err)
	}

	// The organization moved the files away.
	if _, err := os.Stat(filepath.Join(root, "photo.png")); !os.IsNotExist(err) {
		t.Fatalf("photo.png should have been moved, stat err = %v", err)
	}

	outcome, err := s.Undo(0)
	if err != nil {
		t.Fatalf("Undo: %v", err)
	}
	if !outcome.Undone {
		t.Fatalf("Undo did not run: %s", outcome.Reason)
	}
	if outcome.FilesRestored != 2 {
		t.Errorf("FilesRestored = %d, want 2", outcome.FilesRestored)
	}

	got, err := os.ReadFile(filepath.Join(root, "photo.png"))
	if err != nil {
		t.Fatalf("photo.png was not restored: %v", err)
	}
	if string(got) != "img" {
		t.Errorf("restored content = %q, want %q", got, "img")
	}

	history, err := s.History(10, "")
	if err != nil {
		t.Fatalf("History: %v", err)
	}
	if len(history) != 2 {
		t.Fatalf("History returned %d records, want 2 (organise + undo)", len(history))
	}
	if !history[0].IsReversed {
		t.Error("newest record should be the undo")
	}
	if history[0].OriginalOperationID == nil || *history[0].OriginalOperationID != id {
		t.Errorf("undo OriginalOperationID = %v, want %d", history[0].OriginalOperationID, id)
	}
}

func TestUndoTwiceIsRejected(t *testing.T) {
	s := newStore(t)
	result, _ := organiseRealFiles(t)
	if _, err := s.Log(RecordFromResult(result)); err != nil {
		t.Fatalf("Log: %v", err)
	}

	if _, err := s.Undo(0); err != nil {
		t.Fatalf("first Undo: %v", err)
	}

	outcome, err := s.Undo(0)
	if err != nil {
		t.Fatalf("second Undo returned error: %v", err)
	}
	if outcome.Undone {
		t.Error("second Undo should be rejected")
	}
	if !strings.Contains(strings.ToLower(outcome.Reason), "no operation") {
		t.Errorf("Reason = %q, want a 'no operation' explanation", outcome.Reason)
	}
}

func TestUndoWithEmptyHistoryExplainsItself(t *testing.T) {
	s := newStore(t)

	outcome, err := s.Undo(0)
	if err != nil {
		t.Fatalf("Undo: %v", err)
	}
	if outcome.Undone {
		t.Error("Undo on empty history reported success")
	}
	if outcome.Reason == "" {
		t.Error("Undo on empty history gave no reason")
	}
}

func TestRedoReappliesUndoneOperation(t *testing.T) {
	s := newStore(t)
	result, root := organiseRealFiles(t)
	if _, err := s.Log(RecordFromResult(result)); err != nil {
		t.Fatalf("Log: %v", err)
	}
	if _, err := s.Undo(0); err != nil {
		t.Fatalf("Undo: %v", err)
	}

	outcome, err := s.Redo(0)
	if err != nil {
		t.Fatalf("Redo: %v", err)
	}
	if !outcome.Redone {
		t.Fatalf("Redo did not run: %s", outcome.Reason)
	}
	if outcome.FilesMoved != 2 {
		t.Errorf("FilesMoved = %d, want 2", outcome.FilesMoved)
	}

	if _, err := os.Stat(filepath.Join(root, "images", "photo.png")); err != nil {
		t.Errorf("photo.png was not re-applied: %v", err)
	}
	if _, err := os.Stat(filepath.Join(root, "photo.png")); !os.IsNotExist(err) {
		t.Errorf("photo.png should be gone from the root again, stat err = %v", err)
	}
}

func TestRedoWithoutUndoIsRejected(t *testing.T) {
	s := newStore(t)
	result, _ := organiseRealFiles(t)
	if _, err := s.Log(RecordFromResult(result)); err != nil {
		t.Fatalf("Log: %v", err)
	}

	outcome, err := s.Redo(0)
	if err != nil {
		t.Fatalf("Redo: %v", err)
	}
	if outcome.Redone {
		t.Error("Redo without a preceding undo reported success")
	}
	if outcome.Reason == "" {
		t.Error("Redo without a preceding undo gave no reason")
	}
}

func TestStatsCountsUndoableAndRedoable(t *testing.T) {
	s := newStore(t)
	result, _ := organiseRealFiles(t)
	if _, err := s.Log(RecordFromResult(result)); err != nil {
		t.Fatalf("Log: %v", err)
	}

	stats, err := s.Stats()
	if err != nil {
		t.Fatalf("Stats: %v", err)
	}
	if stats.TotalOperations != 1 {
		t.Errorf("TotalOperations = %d, want 1", stats.TotalOperations)
	}
	if stats.TotalFilesProcessed != 2 {
		t.Errorf("TotalFilesProcessed = %d, want 2", stats.TotalFilesProcessed)
	}
	if stats.AvailableUndos != 1 || stats.AvailableRedos != 0 {
		t.Errorf("undos/redos = %d/%d, want 1/0", stats.AvailableUndos, stats.AvailableRedos)
	}

	if _, err := s.Undo(0); err != nil {
		t.Fatalf("Undo: %v", err)
	}

	stats, err = s.Stats()
	if err != nil {
		t.Fatalf("Stats after undo: %v", err)
	}
	if stats.AvailableUndos != 0 || stats.AvailableRedos != 1 {
		t.Errorf("undos/redos after undo = %d/%d, want 0/1",
			stats.AvailableUndos, stats.AvailableRedos)
	}
	if stats.TotalFilesProcessed != 2 {
		t.Errorf("TotalFilesProcessed = %d after undo, want 2 (undo must not inflate)", stats.TotalFilesProcessed)
	}
}

func TestGetReturnsBeforeAndAfterStructures(t *testing.T) {
	s := newStore(t)
	result, root := organiseRealFiles(t)
	id, err := s.Log(RecordFromResult(result))
	if err != nil {
		t.Fatalf("Log: %v", err)
	}

	record, err := s.Get(id)
	if err != nil {
		t.Fatalf("Get: %v", err)
	}

	// Exact structures: a length check would still pass if before and after
	// were swapped or empty maps with one dummy key each.
	base := filepath.Base(root)
	wantBefore := map[string][]string{
		base: {"notes.md", "photo.png"},
	}
	wantAfter := map[string][]string{
		base + "/documents": {"notes.md"},
		base + "/images":    {"photo.png"},
	}

	if !reflect.DeepEqual(record.Before, wantBefore) {
		t.Errorf("Before = %v, want %v", record.Before, wantBefore)
	}
	if !reflect.DeepEqual(record.After, wantAfter) {
		t.Errorf("After = %v, want %v", record.After, wantAfter)
	}
}

func TestGetMissingIDReturnsError(t *testing.T) {
	s := newStore(t)
	if _, err := s.Get(9999); err == nil {
		t.Fatal("Get(9999) returned nil error")
	}
}

func TestExportWritesJSONDocument(t *testing.T) {
	s := newStore(t)
	result, _ := organiseRealFiles(t)
	if _, err := s.Log(RecordFromResult(result)); err != nil {
		t.Fatalf("Log: %v", err)
	}

	out := filepath.Join(t.TempDir(), "history.json")
	if err := s.Export(out); err != nil {
		t.Fatalf("Export: %v", err)
	}

	data, err := os.ReadFile(out)
	if err != nil {
		t.Fatalf("reading export: %v", err)
	}

	var doc struct {
		ExportedAt   string           `json:"exportedAt"`
		TotalRecords int              `json:"totalRecords"`
		History      []map[string]any `json:"history"`
	}
	if err := json.Unmarshal(data, &doc); err != nil {
		t.Fatalf("export is not valid JSON: %v", err)
	}
	if doc.TotalRecords != 1 || len(doc.History) != 1 {
		t.Errorf("export has %d/%d records, want 1/1", doc.TotalRecords, len(doc.History))
	}
	if doc.ExportedAt == "" {
		t.Error("exportedAt is empty")
	}
}

func TestClearRemovesEverything(t *testing.T) {
	s := newStore(t)
	result, _ := organiseRealFiles(t)
	if _, err := s.Log(RecordFromResult(result)); err != nil {
		t.Fatalf("Log: %v", err)
	}

	if err := s.Clear(); err != nil {
		t.Fatalf("Clear: %v", err)
	}

	history, err := s.History(10, "")
	if err != nil {
		t.Fatalf("History: %v", err)
	}
	if len(history) != 0 {
		t.Errorf("History after Clear returned %d records, want 0", len(history))
	}
}

func TestDataSurvivesReopen(t *testing.T) {
	path := filepath.Join(t.TempDir(), "history.db")

	first, err := Open(path)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	if _, err := first.Log(Record{Directory: "/tmp/persisted", Method: "size"}); err != nil {
		t.Fatalf("Log: %v", err)
	}
	if err := first.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}

	second, err := Open(path)
	if err != nil {
		t.Fatalf("reopening: %v", err)
	}
	defer second.Close()

	history, err := second.History(10, "")
	if err != nil {
		t.Fatalf("History: %v", err)
	}
	if len(history) != 1 || history[0].Directory != "/tmp/persisted" {
		t.Errorf("history after reopen = %+v, want one record for /tmp/persisted", history)
	}
}

func TestRecordFromResultUsesOnlyAppliedMappings(t *testing.T) {
	first := organize.Mapping{
		SourcePath: "/tmp/demo/a.png",
		TargetPath: "/tmp/demo/images/a.png",
		Size:       1,
	}
	second := organize.Mapping{
		SourcePath: "/tmp/demo/b.png",
		TargetPath: "/tmp/demo/images/b.png",
		Size:       1,
	}

	result := organize.Result{
		Root:     "/tmp/demo",
		Method:   plan.MethodExtension,
		Mappings: []organize.Mapping{first, second},
		Applied:  []organize.Mapping{first},
	}

	record := RecordFromResult(result)

	if len(record.Mappings) != 1 || record.Mappings[0].SourcePath != first.SourcePath {
		t.Errorf("record Mappings = %+v, want only the applied mapping", record.Mappings)
	}
	wantAfter := map[string][]string{"demo/images": {"a.png"}}
	if !reflect.DeepEqual(record.After, wantAfter) {
		t.Errorf("record After = %v, want %v (applied only)", record.After, wantAfter)
	}
}

func TestUndoWithMissingTargetIsNotReportedAsSuccess(t *testing.T) {
	s := newStore(t)
	result, root := organiseRealFiles(t)
	if _, err := s.Log(RecordFromResult(result)); err != nil {
		t.Fatalf("Log: %v", err)
	}

	// The user moved one of the organised files away before undoing.
	away := filepath.Join(t.TempDir(), "photo-elsewhere.png")
	if err := os.Rename(filepath.Join(root, "images", "photo.png"), away); err != nil {
		t.Fatalf("moving photo away: %v", err)
	}

	outcome, err := s.Undo(0)
	if err != nil {
		t.Fatalf("Undo returned error: %v", err)
	}

	if outcome.Undone {
		t.Error("a partial undo was reported as a success")
	}
	if outcome.FilesRestored != 1 {
		t.Errorf("FilesRestored = %d, want 1", outcome.FilesRestored)
	}
	if len(outcome.Failed) != 1 {
		t.Errorf("Failed = %v, want one entry for the missing file", outcome.Failed)
	}
	if !strings.Contains(strings.Join(outcome.Failed, "\n"), "photo.png") {
		t.Errorf("Failed = %v, want it to name photo.png", outcome.Failed)
	}

	// The operation must stay undoable so the user can fix it and retry.
	history, err := s.History(10, "")
	if err != nil {
		t.Fatalf("History: %v", err)
	}
	if len(history) != 1 {
		t.Errorf("history has %d records, want 1 (an incomplete undo must not be logged)", len(history))
	}
	stats, err := s.Stats()
	if err != nil {
		t.Fatalf("Stats: %v", err)
	}
	if stats.AvailableUndos != 1 {
		t.Errorf("AvailableUndos = %d, want 1 so undo can be retried", stats.AvailableUndos)
	}
}

func TestRedoWithMissingSourceIsNotReportedAsSuccess(t *testing.T) {
	s := newStore(t)
	result, root := organiseRealFiles(t)
	if _, err := s.Log(RecordFromResult(result)); err != nil {
		t.Fatalf("Log: %v", err)
	}
	if _, err := s.Undo(0); err != nil {
		t.Fatalf("Undo: %v", err)
	}

	// One of the restored files disappears before the redo.
	away := filepath.Join(t.TempDir(), "notes-elsewhere.md")
	if err := os.Rename(filepath.Join(root, "notes.md"), away); err != nil {
		t.Fatalf("moving notes away: %v", err)
	}

	outcome, err := s.Redo(0)
	if err != nil {
		t.Fatalf("Redo returned error: %v", err)
	}

	if outcome.Redone {
		t.Error("a partial redo was reported as a success")
	}
	if outcome.FilesMoved != 1 {
		t.Errorf("FilesMoved = %d, want 1", outcome.FilesMoved)
	}
	if len(outcome.Failed) != 1 {
		t.Errorf("Failed = %v, want one entry for the missing file", outcome.Failed)
	}
}

func TestUndoRetryCompletesOnceFilesAreReturned(t *testing.T) {
	s := newStore(t)
	result, root := organiseRealFiles(t)
	if _, err := s.Log(RecordFromResult(result)); err != nil {
		t.Fatalf("Log: %v", err)
	}

	// One target is missing for the first attempt.
	away := filepath.Join(t.TempDir(), "photo-elsewhere.png")
	target := filepath.Join(root, "images", "photo.png")
	if err := os.Rename(target, away); err != nil {
		t.Fatalf("moving photo away: %v", err)
	}

	first, err := s.Undo(0)
	if err != nil {
		t.Fatalf("first Undo: %v", err)
	}
	if first.Undone {
		t.Fatal("first undo should report that it was incomplete")
	}

	// The user puts the file back and retries.
	if err := os.Rename(away, target); err != nil {
		t.Fatalf("restoring photo target: %v", err)
	}

	second, err := s.Undo(0)
	if err != nil {
		t.Fatalf("second Undo: %v", err)
	}

	// The file restored by the first attempt is already in place, not a
	// failure, so the retry must complete cleanly.
	if !second.Undone {
		t.Fatalf("retry did not complete: %s %v", second.Reason, second.Failed)
	}
	if len(second.Failed) != 0 {
		t.Errorf("retry reported failures: %v", second.Failed)
	}
	if second.AlreadyRestored != 1 {
		t.Errorf("AlreadyRestored = %d, want 1", second.AlreadyRestored)
	}

	for _, name := range []string{"photo.png", "notes.md"} {
		if _, err := os.Stat(filepath.Join(root, name)); err != nil {
			t.Errorf("%s was not restored: %v", name, err)
		}
	}

	stats, err := s.Stats()
	if err != nil {
		t.Fatalf("Stats: %v", err)
	}
	if stats.AvailableUndos != 0 {
		t.Errorf("AvailableUndos = %d after a completed retry, want 0", stats.AvailableUndos)
	}
}
