package organize

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/kiranojhanp/neatfolder/internal/plan"
)

// writeFile creates a file with the given content, creating parents as needed.
func writeFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatalf("creating parent of %s: %v", path, err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatalf("writing %s: %v", path, err)
	}
}

func mustExist(t *testing.T, path string) {
	t.Helper()
	if _, err := os.Stat(path); err != nil {
		t.Fatalf("expected %s to exist: %v", path, err)
	}
}

func mustNotExist(t *testing.T, path string) {
	t.Helper()
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("expected %s not to exist, stat err = %v", path, err)
	}
}

func sortedFiles(t *testing.T, root string) []string {
	t.Helper()
	var files []string
	err := filepath.WalkDir(root, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if !d.IsDir() {
			rel, relErr := filepath.Rel(root, path)
			if relErr != nil {
				return relErr
			}
			files = append(files, filepath.ToSlash(rel))
		}
		return nil
	})
	if err != nil {
		t.Fatalf("walking %s: %v", root, err)
	}
	sort.Strings(files)
	return files
}

func TestScanNonRecursiveFindsOnlyTopLevelFiles(t *testing.T) {
	root := t.TempDir()
	writeFile(t, filepath.Join(root, "a.txt"), "a")
	writeFile(t, filepath.Join(root, "nested", "b.txt"), "b")

	files, err := Scan(root, Options{Method: plan.MethodExtension, MaxDepth: 5})
	if err != nil {
		t.Fatalf("Scan returned error: %v", err)
	}

	if len(files) != 1 || filepath.Base(files[0]) != "a.txt" {
		t.Errorf("Scan = %v, want only a.txt", files)
	}
}

func TestScanRecursiveFindsNestedFiles(t *testing.T) {
	root := t.TempDir()
	writeFile(t, filepath.Join(root, "a.txt"), "a")
	writeFile(t, filepath.Join(root, "nested", "b.txt"), "b")

	files, err := Scan(root, Options{Method: plan.MethodExtension, Recursive: true, MaxDepth: 5})
	if err != nil {
		t.Fatalf("Scan returned error: %v", err)
	}

	if len(files) != 2 {
		t.Errorf("Scan found %d files, want 2: %v", len(files), files)
	}
}

func TestScanRespectsMaxDepth(t *testing.T) {
	root := t.TempDir()
	writeFile(t, filepath.Join(root, "top.txt"), "0")
	writeFile(t, filepath.Join(root, "d1", "one.txt"), "1")
	writeFile(t, filepath.Join(root, "d1", "d2", "two.txt"), "2")

	files, err := Scan(root, Options{Method: plan.MethodExtension, Recursive: true, MaxDepth: 1})
	if err != nil {
		t.Fatalf("Scan returned error: %v", err)
	}

	var names []string
	for _, f := range files {
		names = append(names, filepath.Base(f))
	}
	sort.Strings(names)

	want := []string{"one.txt", "top.txt"}
	if strings.Join(names, ",") != strings.Join(want, ",") {
		t.Errorf("Scan(MaxDepth=1) = %v, want %v", names, want)
	}
}

func TestScanSkipsDotDirectoriesButReturnsDotfiles(t *testing.T) {
	root := t.TempDir()
	writeFile(t, filepath.Join(root, "visible.txt"), "v")
	writeFile(t, filepath.Join(root, ".hidden.txt"), "h")
	writeFile(t, filepath.Join(root, ".git", "config"), "c")

	files, err := Scan(root, Options{
		Method: plan.MethodExtension, Recursive: true, MaxDepth: 5, IgnoreDotfiles: true,
	})
	if err != nil {
		t.Fatalf("Scan returned error: %v", err)
	}

	// Dotfiles are handed to the planner so it can report them as skipped;
	// dot directories are never descended into.
	var names []string
	for _, file := range files {
		names = append(names, filepath.Base(file))
	}
	sort.Strings(names)

	want := []string{".hidden.txt", "visible.txt"}
	if strings.Join(names, ",") != strings.Join(want, ",") {
		t.Errorf("Scan = %v, want %v", names, want)
	}
}

func TestRunReportsIgnoredDotfiles(t *testing.T) {
	root := t.TempDir()
	writeFile(t, filepath.Join(root, "visible.txt"), "v")
	writeFile(t, filepath.Join(root, ".hidden.txt"), "h")

	result, err := Run(context.Background(), root, Options{
		Method: plan.MethodExtension, MaxDepth: 5, IgnoreDotfiles: true,
	})
	if err != nil {
		t.Fatalf("Run returned error: %v", err)
	}

	mustExist(t, filepath.Join(root, ".hidden.txt"))
	if len(result.Mappings) != 1 {
		t.Errorf("Mappings = %d, want 1 (the dotfile must not move)", len(result.Mappings))
	}
	if joined := strings.Join(result.Stats.Skipped, "\n"); !strings.Contains(joined, ".hidden.txt") {
		t.Errorf("Skipped = %v, want it to name the dotfile", result.Stats.Skipped)
	}
}

func TestScanMissingRootReturnsError(t *testing.T) {
	_, err := Scan(filepath.Join(t.TempDir(), "does-not-exist"), Options{MaxDepth: 5})
	if err == nil {
		t.Fatal("Scan on a missing directory returned nil error")
	}
}

func TestRunDryRunMovesNothing(t *testing.T) {
	root := t.TempDir()
	writeFile(t, filepath.Join(root, "photo.png"), "img")
	writeFile(t, filepath.Join(root, "notes.md"), "doc")

	result, err := Run(context.Background(), root, Options{
		Method: plan.MethodExtension, MaxDepth: 5, DryRun: true,
	})
	if err != nil {
		t.Fatalf("Run returned error: %v", err)
	}

	mustExist(t, filepath.Join(root, "photo.png"))
	mustExist(t, filepath.Join(root, "notes.md"))
	mustNotExist(t, filepath.Join(root, "images"))

	if result.Stats.FilesProcessed != 2 {
		t.Errorf("FilesProcessed = %d, want 2", result.Stats.FilesProcessed)
	}

	// The dry run still reports the planned structure.
	base := filepath.Base(root)
	if got := result.After[base+"/images"]; len(got) != 1 || got[0] != "photo.png" {
		t.Errorf("After[images] = %v, want [photo.png]", got)
	}
}

func TestRunMovesFilesIntoCategoryDirectories(t *testing.T) {
	root := t.TempDir()
	writeFile(t, filepath.Join(root, "photo.png"), "img")
	writeFile(t, filepath.Join(root, "notes.md"), "doc")
	writeFile(t, filepath.Join(root, "mystery.xyz"), "other")

	result, err := Run(context.Background(), root, Options{
		Method: plan.MethodExtension, MaxDepth: 5,
	})
	if err != nil {
		t.Fatalf("Run returned error: %v", err)
	}

	mustExist(t, filepath.Join(root, "images", "photo.png"))
	mustExist(t, filepath.Join(root, "documents", "notes.md"))
	mustExist(t, filepath.Join(root, "others", "mystery.xyz"))

	if len(result.Stats.Errors) != 0 {
		t.Errorf("unexpected errors: %v", result.Stats.Errors)
	}
	if result.Stats.FilesProcessed != 3 {
		t.Errorf("FilesProcessed = %d, want 3", result.Stats.FilesProcessed)
	}

	content, err := os.ReadFile(filepath.Join(root, "images", "photo.png"))
	if err != nil {
		t.Fatalf("reading moved file: %v", err)
	}
	if string(content) != "img" {
		t.Errorf("moved file content = %q, want %q", content, "img")
	}
}

func TestRunResolvesNameCollisionsWithoutDataLoss(t *testing.T) {
	root := t.TempDir()
	writeFile(t, filepath.Join(root, "one", "dup.txt"), "first")
	writeFile(t, filepath.Join(root, "two", "dup.txt"), "second")

	_, err := Run(context.Background(), root, Options{
		Method: plan.MethodExtension, Recursive: true, MaxDepth: 5,
	})
	if err != nil {
		t.Fatalf("Run returned error: %v", err)
	}

	original := filepath.Join(root, "documents", "dup.txt")
	renamed := filepath.Join(root, "documents", "dup (1).txt")

	firstContent, err := os.ReadFile(original)
	if err != nil {
		t.Fatalf("reading %s: %v", original, err)
	}
	secondContent, err := os.ReadFile(renamed)
	if err != nil {
		t.Fatalf("reading %s: %v", renamed, err)
	}

	if string(firstContent) == string(secondContent) {
		t.Fatalf("collision overwrote data: both files contain %q", firstContent)
	}

	contents := []string{string(firstContent), string(secondContent)}
	sort.Strings(contents)
	if contents[0] != "first" || contents[1] != "second" {
		t.Errorf("collision contents = %v, want both originals preserved", contents)
	}
}

func TestRunSkipsFilesAlreadyInPlace(t *testing.T) {
	root := t.TempDir()
	writeFile(t, filepath.Join(root, "images", "a.png"), "a")

	result, err := Run(context.Background(), root, Options{
		Method: plan.MethodExtension, Recursive: true, MaxDepth: 5,
	})
	if err != nil {
		t.Fatalf("Run returned error: %v", err)
	}

	mustExist(t, filepath.Join(root, "images", "a.png"))
	if result.Stats.FilesProcessed != 0 {
		t.Errorf("FilesProcessed = %d, want 0", result.Stats.FilesProcessed)
	}
	if len(result.Stats.Skipped) == 0 {
		t.Error("expected the already-organised file to be reported as skipped")
	}
}

func TestRunFiltersBySize(t *testing.T) {
	root := t.TempDir()
	writeFile(t, filepath.Join(root, "tiny.bin"), strings.Repeat("x", 10))
	writeFile(t, filepath.Join(root, "huge.bin"), strings.Repeat("x", 5000))
	writeFile(t, filepath.Join(root, "just-right.bin"), strings.Repeat("x", 500))

	result, err := Run(context.Background(), root, Options{
		Method: plan.MethodExtension, MaxDepth: 5, MinSize: 100, MaxSize: 1000,
	})
	if err != nil {
		t.Fatalf("Run returned error: %v", err)
	}

	mustNotExist(t, filepath.Join(root, "others", "tiny.bin"))
	mustNotExist(t, filepath.Join(root, "others", "huge.bin"))
	mustExist(t, filepath.Join(root, "others", "just-right.bin"))

	if result.Stats.FilesProcessed != 1 {
		t.Errorf("FilesProcessed = %d, want 1", result.Stats.FilesProcessed)
	}

	joined := strings.Join(result.Stats.Skipped, "\n")
	if !strings.Contains(joined, "tiny.bin") || !strings.Contains(joined, "huge.bin") {
		t.Errorf("Skipped = %v, want both tiny.bin and huge.bin", result.Stats.Skipped)
	}
}

func TestRunDateMethodCreatesNestedDirectories(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "report.pdf")
	writeFile(t, path, "r")

	// Pin the modification time so the expected year/month are exact. A glob
	// for documents/*/* would pass for any year and month.
	fixed := time.Date(2021, time.July, 4, 12, 0, 0, 0, time.UTC)
	if err := os.Chtimes(path, fixed, fixed); err != nil {
		t.Fatalf("setting mtime: %v", err)
	}

	if _, err := Run(context.Background(), root, Options{
		Method: plan.MethodDate, MaxDepth: 5,
	}); err != nil {
		t.Fatalf("Run returned error: %v", err)
	}

	want := filepath.Join(root, "documents", "2021", "07", "report.pdf")
	if _, err := os.Stat(want); err != nil {
		t.Errorf("expected the file at %s: %v", want, err)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Errorf("original file still present, stat err = %v", err)
	}
}

func TestRunNameMethodUsesFirstLetter(t *testing.T) {
	root := t.TempDir()
	writeFile(t, filepath.Join(root, "Report.pdf"), "r")
	writeFile(t, filepath.Join(root, "2024.csv"), "c")

	if _, err := Run(context.Background(), root, Options{
		Method: plan.MethodName, MaxDepth: 5,
	}); err != nil {
		t.Fatalf("Run returned error: %v", err)
	}

	mustExist(t, filepath.Join(root, "r", "Report.pdf"))
	mustExist(t, filepath.Join(root, "2", "2024.csv"))
}

func TestRunRecordsBeforeAndAfterStructures(t *testing.T) {
	root := t.TempDir()
	writeFile(t, filepath.Join(root, "a.png"), "a")
	writeFile(t, filepath.Join(root, "sub", "b.md"), "b")

	result, err := Run(context.Background(), root, Options{
		Method: plan.MethodExtension, Recursive: true, MaxDepth: 5, DryRun: true,
	})
	if err != nil {
		t.Fatalf("Run returned error: %v", err)
	}

	base := filepath.Base(root)

	if got := result.Before[base]; len(got) != 1 || got[0] != "a.png" {
		t.Errorf("Before[root] = %v, want [a.png]", got)
	}
	if got := result.Before[base+"/sub"]; len(got) != 1 || got[0] != "b.md" {
		t.Errorf("Before[root/sub] = %v, want [b.md]", got)
	}
	if got := result.After[base+"/images"]; len(got) != 1 || got[0] != "a.png" {
		t.Errorf("After[images] = %v, want [a.png]", got)
	}
	if got := result.After[base+"/documents"]; len(got) != 1 || got[0] != "b.md" {
		t.Errorf("After[documents] = %v, want [b.md]", got)
	}
}

func TestRunCountsBytesMoved(t *testing.T) {
	root := t.TempDir()
	writeFile(t, filepath.Join(root, "a.png"), "12345")
	writeFile(t, filepath.Join(root, "b.png"), "123")

	result, err := Run(context.Background(), root, Options{
		Method: plan.MethodExtension, MaxDepth: 5,
	})
	if err != nil {
		t.Fatalf("Run returned error: %v", err)
	}

	if result.Stats.BytesMoved != 8 {
		t.Errorf("BytesMoved = %d, want 8", result.Stats.BytesMoved)
	}
}

func TestRunReturnsErrorWhenContextCancelled(t *testing.T) {
	root := t.TempDir()
	writeFile(t, filepath.Join(root, "a.png"), "a")

	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	if _, err := Run(ctx, root, Options{Method: plan.MethodExtension, MaxDepth: 5}); err == nil {
		t.Fatal("Run with a cancelled context returned nil error")
	}

	// Nothing should have moved.
	mustExist(t, filepath.Join(root, "a.png"))
}

func TestRunIsIdempotentAcrossInvocations(t *testing.T) {
	root := t.TempDir()
	writeFile(t, filepath.Join(root, "a.png"), "a")
	writeFile(t, filepath.Join(root, "n.md"), "n")

	opts := Options{Method: plan.MethodExtension, Recursive: true, MaxDepth: 5}

	first, err := Run(context.Background(), root, opts)
	if err != nil {
		t.Fatalf("first Run: %v", err)
	}
	if first.Stats.FilesProcessed != 2 {
		t.Fatalf("first FilesProcessed = %d, want 2", first.Stats.FilesProcessed)
	}

	second, err := Run(context.Background(), root, opts)
	if err != nil {
		t.Fatalf("second Run: %v", err)
	}
	if second.Stats.FilesProcessed != 0 {
		t.Errorf("second FilesProcessed = %d, want 0 (nothing left to move)", second.Stats.FilesProcessed)
	}
	if len(second.Stats.Errors) != 0 {
		t.Errorf("second run errors = %v, want none", second.Stats.Errors)
	}

	want := []string{"documents/n.md", "images/a.png"}
	if got := sortedFiles(t, root); strings.Join(got, ",") != strings.Join(want, ",") {
		t.Errorf("files = %v, want %v", got, want)
	}
}

func TestStructureAfterUsesOnlyAppliedMappings(t *testing.T) {
	root := "/tmp/demo"
	first := Mapping{SourcePath: "/tmp/demo/a.png", TargetPath: "/tmp/demo/images/a.png", Size: 1}
	second := Mapping{SourcePath: "/tmp/demo/b.png", TargetPath: "/tmp/demo/images/b.png", Size: 1}

	// A cancelled run has planned both but applied only the first.
	got := StructureAfter(root, []Mapping{first, second}[0:1])

	want := map[string][]string{"demo/images": {"a.png"}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("StructureAfter = %v, want %v", got, want)
	}
}

func TestRunReportsAppliedMappings(t *testing.T) {
	root := t.TempDir()
	writeFile(t, filepath.Join(root, "a.png"), "a")

	result, err := Run(context.Background(), root, Options{
		Method: plan.MethodExtension, MaxDepth: 5,
	})
	if err != nil {
		t.Fatalf("Run returned error: %v", err)
	}

	if len(result.Applied) != 1 {
		t.Fatalf("Applied = %d mappings, want 1", len(result.Applied))
	}
	if result.Applied[0].TargetPath != result.Mappings[0].TargetPath {
		t.Errorf("Applied target = %q, want %q",
			result.Applied[0].TargetPath, result.Mappings[0].TargetPath)
	}
}

func TestApplyExecutesTheApprovedPlanOnly(t *testing.T) {
	root := t.TempDir()
	writeFile(t, filepath.Join(root, "a.png"), "a")

	preview, err := Run(context.Background(), root, Options{
		Method: plan.MethodExtension, MaxDepth: 5, DryRun: true,
	})
	if err != nil {
		t.Fatalf("preview: %v", err)
	}

	// A file appears after the user saw the preview. Applying the approved
	// plan must not sweep it up as a surprise.
	writeFile(t, filepath.Join(root, "late.png"), "late")

	result, err := Apply(context.Background(), preview, Options{
		Method: plan.MethodExtension, MaxDepth: 5,
	})
	if err != nil {
		t.Fatalf("Apply: %v", err)
	}

	if len(result.Applied) != 1 {
		t.Errorf("Applied = %d moves, want 1 (only the approved file)", len(result.Applied))
	}
	mustExist(t, filepath.Join(root, "images", "a.png"))
	mustExist(t, filepath.Join(root, "late.png"))
	mustNotExist(t, filepath.Join(root, "images", "late.png"))
}

func TestPlannedTargetsAreUniqueCaseInsensitively(t *testing.T) {
	root := t.TempDir()
	writeFile(t, filepath.Join(root, "one", "README.md"), "1")
	writeFile(t, filepath.Join(root, "two", "Readme.md"), "2")
	writeFile(t, filepath.Join(root, "three", "webOS.js"), "3")
	writeFile(t, filepath.Join(root, "four", "webos.js"), "4")

	result, err := Run(context.Background(), root, Options{
		Method: plan.MethodExtension, Recursive: true, MaxDepth: 5, DryRun: true,
	})
	if err != nil {
		t.Fatalf("Run: %v", err)
	}

	// macOS and Windows are case-insensitive but case-preserving. Two targets
	// that differ only by case are the same file, so the plan must not contain
	// both or the second rename fails.
	seen := map[string]string{}
	for _, mapping := range result.Mappings {
		key := strings.ToLower(mapping.TargetPath)
		if previous, ok := seen[key]; ok {
			t.Errorf("targets collide case-insensitively:\n  %s\n  %s", previous, mapping.TargetPath)
		}
		seen[key] = mapping.TargetPath
	}
}

func TestRunResolvesCaseInsensitiveCollisionsWithoutErrors(t *testing.T) {
	root := t.TempDir()
	writeFile(t, filepath.Join(root, "one", "README.md"), "1")
	writeFile(t, filepath.Join(root, "two", "Readme.md"), "2")

	result, err := Run(context.Background(), root, Options{
		Method: plan.MethodExtension, Recursive: true, MaxDepth: 5,
	})
	if err != nil {
		t.Fatalf("Run: %v", err)
	}

	if len(result.Stats.Errors) != 0 {
		t.Errorf("errors = %v, want both files moved", result.Stats.Errors)
	}
	if result.Stats.FilesProcessed != 2 {
		t.Errorf("FilesProcessed = %d, want 2", result.Stats.FilesProcessed)
	}
}

func TestDescribeMoveFailureExplainsReadOnlyDirectories(t *testing.T) {
	message := describeMoveFailure("/data/train/x.jpg", fs.ErrPermission)

	if !strings.Contains(message, "read-only") {
		t.Errorf("permission failure = %q, want it to mention a read-only directory", message)
	}
	if !strings.Contains(message, "chmod u+w") {
		t.Errorf("permission failure = %q, want an actionable hint", message)
	}

	other := describeMoveFailure("/data/x.jpg", errors.New("boom"))
	if strings.Contains(other, "read-only") {
		t.Errorf("unrelated failure = %q, should not blame permissions", other)
	}
}
