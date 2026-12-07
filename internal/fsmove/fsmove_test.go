package fsmove

import (
	"os"
	"path/filepath"
	"testing"
)

func TestFileMovesAndPreservesContent(t *testing.T) {
	dir := t.TempDir()
	source := filepath.Join(dir, "a.txt")
	target := filepath.Join(dir, "sub", "a.txt")

	if err := os.WriteFile(source, []byte("payload"), 0o644); err != nil {
		t.Fatalf("writing source: %v", err)
	}
	if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
		t.Fatalf("creating target dir: %v", err)
	}

	if err := File(source, target); err != nil {
		t.Fatalf("File() returned error: %v", err)
	}

	if _, err := os.Stat(source); !os.IsNotExist(err) {
		t.Errorf("source still exists after move, stat err = %v", err)
	}

	got, err := os.ReadFile(target)
	if err != nil {
		t.Fatalf("reading target: %v", err)
	}
	if string(got) != "payload" {
		t.Errorf("content = %q, want %q", got, "payload")
	}
}

func TestFileRefusesToOverwriteExistingTarget(t *testing.T) {
	dir := t.TempDir()
	source := filepath.Join(dir, "source.txt")
	target := filepath.Join(dir, "target.txt")

	if err := os.WriteFile(source, []byte("new"), 0o644); err != nil {
		t.Fatalf("writing source: %v", err)
	}
	if err := os.WriteFile(target, []byte("existing"), 0o644); err != nil {
		t.Fatalf("writing target: %v", err)
	}

	if err := File(source, target); err == nil {
		t.Fatal("File() overwrote an existing target, want error")
	}

	// Both files must be untouched.
	sourceContent, err := os.ReadFile(source)
	if err != nil {
		t.Fatalf("source was removed: %v", err)
	}
	targetContent, err := os.ReadFile(target)
	if err != nil {
		t.Fatalf("target disappeared: %v", err)
	}
	if string(sourceContent) != "new" {
		t.Errorf("source content = %q, want %q", sourceContent, "new")
	}
	if string(targetContent) != "existing" {
		t.Errorf("target content = %q, want %q", targetContent, "existing")
	}
}

func TestCopyThenRemovePreservesContentAndPermissions(t *testing.T) {
	dir := t.TempDir()
	source := filepath.Join(dir, "source.bin")
	target := filepath.Join(dir, "target.bin")

	payload := []byte("copied payload")
	if err := os.WriteFile(source, payload, 0o640); err != nil {
		t.Fatalf("writing source: %v", err)
	}

	// Exercise the fallback used when rename cannot cross a filesystem.
	if err := copyThenRemove(source, target); err != nil {
		t.Fatalf("copyThenRemove: %v", err)
	}

	if _, err := os.Stat(source); !os.IsNotExist(err) {
		t.Errorf("source still present after copy, stat err = %v", err)
	}

	got, err := os.ReadFile(target)
	if err != nil {
		t.Fatalf("reading target: %v", err)
	}
	if string(got) != string(payload) {
		t.Errorf("content = %q, want %q", got, payload)
	}

	info, err := os.Stat(target)
	if err != nil {
		t.Fatalf("stat target: %v", err)
	}
	if perm := info.Mode().Perm(); perm != 0o640 {
		t.Errorf("permissions = %o, want 640", perm)
	}
}

func TestCopyThenRemoveRefusesToOverwrite(t *testing.T) {
	dir := t.TempDir()
	source := filepath.Join(dir, "source.bin")
	target := filepath.Join(dir, "target.bin")

	if err := os.WriteFile(source, []byte("new"), 0o644); err != nil {
		t.Fatalf("writing source: %v", err)
	}
	if err := os.WriteFile(target, []byte("existing"), 0o644); err != nil {
		t.Fatalf("writing target: %v", err)
	}

	if err := copyThenRemove(source, target); err == nil {
		t.Fatal("copyThenRemove overwrote an existing target, want error")
	}

	content, err := os.ReadFile(target)
	if err != nil {
		t.Fatalf("target disappeared: %v", err)
	}
	if string(content) != "existing" {
		t.Errorf("target content = %q, want %q", content, "existing")
	}
	if _, err := os.Stat(source); err != nil {
		t.Errorf("source should be untouched: %v", err)
	}
}
