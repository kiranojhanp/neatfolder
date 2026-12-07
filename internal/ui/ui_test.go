package ui

import (
	"bytes"
	"strings"
	"testing"
	"time"

	"github.com/kiranojhanp/neatfolder/internal/organize"
)

func TestThemeDisabledEmitsNoEscapeCodes(t *testing.T) {
	theme := NewTheme(true)

	rendered := theme.Success("done") + theme.Error("bad") + theme.Bold("strong")
	if strings.Contains(rendered, "\x1b[") {
		t.Errorf("disabled theme emitted escape codes: %q", rendered)
	}
	if rendered != "donebadstrong" {
		t.Errorf("disabled theme = %q, want text unchanged", rendered)
	}
}

func TestThemeEnabledWrapsTextInExactPalette(t *testing.T) {
	theme := NewTheme(false)

	tests := []struct {
		name string
		got  string
		want string
	}{
		{"success", theme.Success("done"), "\x1b[32mdone\x1b[0m"},
		{"warning", theme.Warning("warn"), "\x1b[33mwarn\x1b[0m"},
		{"error", theme.Error("bad"), "\x1b[31mbad\x1b[0m"},
		{"info", theme.Info("hi"), "\x1b[36mhi\x1b[0m"},
		{"bold", theme.Bold("strong"), "\x1b[1mstrong\x1b[0m"},
	}

	for _, tt := range tests {
		if tt.got != tt.want {
			t.Errorf("%s = %q, want %q", tt.name, tt.got, tt.want)
		}
	}
}

func TestDirColorClassifiesByKeyword(t *testing.T) {
	theme := NewTheme(false)

	// Assert the literal escape sequence so the test pins both the keyword
	// dispatch and the palette. Comparing Dir(x) to Image(x) would still pass
	// if both were recoloured to the same colour.
	tests := []struct {
		dir  string
		want string
	}{
		{"images", "\x1b[38;2;218;112;214mimages\x1b[0m"},
		{"src-backup", "\x1b[38;2;255;165;0msrc-backup\x1b[0m"}, // code wins over archive
		{"music", "\x1b[38;2;50;205;50mmusic\x1b[0m"},
		{"untitled", "\x1b[36muntitled\x1b[0m"}, // info fallback
	}

	for _, tt := range tests {
		if got := theme.Dir(tt.dir); got != tt.want {
			t.Errorf("Dir(%q) = %q, want %q", tt.dir, got, tt.want)
		}
	}
}

func TestFileColorUsesExtension(t *testing.T) {
	theme := NewTheme(false)

	tests := []struct {
		name string
		want string
	}{
		{"holiday.png", "\x1b[38;2;218;112;214mholiday.png\x1b[0m"},
		{"main.go", "\x1b[38;2;255;165;0mmain.go\x1b[0m"},
		{"mystery.zzz", "mystery.zzz"},
	}

	for _, tt := range tests {
		if got := theme.File(tt.name); got != tt.want {
			t.Errorf("File(%q) = %q, want %q", tt.name, got, tt.want)
		}
	}
}

func TestWriteSummaryReportsEveryFigure(t *testing.T) {
	var buf bytes.Buffer
	stats := organize.Stats{
		FilesProcessed: 12,
		BytesMoved:     1536,
		Created:        []string{"/tmp/images", "/tmp/documents"},
	}

	WriteSummary(&buf, stats, 1500*time.Millisecond, true)

	// Exact output: a "contains" check on "2" would also match "12".
	want := "\nOrganization Summary:\n" +
		"Files processed: 12\n" +
		"Total data moved: 1.5 KB\n" +
		"Time taken: 1.50 seconds\n" +
		"Directories created: 2\n"

	if got := buf.String(); got != want {
		t.Errorf("summary =\n%q\nwant:\n%q", got, want)
	}
}

func TestWriteSummaryIsSilentWhenNotVerbose(t *testing.T) {
	var buf bytes.Buffer
	WriteSummary(&buf, organize.Stats{FilesProcessed: 1}, time.Second, false)
	if buf.Len() != 0 {
		t.Errorf("non-verbose summary wrote %q, want nothing", buf.String())
	}
}

func TestWriteSummaryListsErrorsAndSkips(t *testing.T) {
	var buf bytes.Buffer
	stats := organize.Stats{
		FilesProcessed: 1,
		Errors:         []string{"cannot move a"},
		Skipped:        []string{"b (dotfile)"},
	}

	WriteSummary(&buf, stats, time.Second, true)

	want := "\nOrganization Summary:\n" +
		"Files processed: 1\n" +
		"Total data moved: 0 B\n" +
		"Time taken: 1.00 seconds\n" +
		"Directories created: 0\n" +
		"\nErrors encountered:\n" +
		"- cannot move a\n" +
		"\nSkipped files:\n" +
		"- b (dotfile)\n"

	if got := buf.String(); got != want {
		t.Errorf("summary =\n%q\nwant:\n%q", got, want)
	}
}

func TestProgressDisabledWritesNothing(t *testing.T) {
	var buf bytes.Buffer
	progress := NewProgress(&buf, false)

	progress.Start("working")
	progress.Stop()
	progress.Stop() // idempotent

	if buf.Len() != 0 {
		t.Errorf("disabled progress wrote %q, want nothing", buf.String())
	}
}

func TestProgressEnabledWritesAndEndsCleanly(t *testing.T) {
	var buf bytes.Buffer
	progress := NewProgress(&buf, true)

	progress.Start("working")
	progress.Stop()

	out := buf.String()
	if !strings.HasPrefix(out, "\r") {
		t.Errorf("progress output %q should start by returning to column 0", out)
	}
	if !strings.Contains(out, "working...") {
		t.Errorf("progress output %q does not mention the message", out)
	}
	if !strings.HasSuffix(out, "\n") {
		t.Errorf("progress output %q should end with a newline", out)
	}
}
