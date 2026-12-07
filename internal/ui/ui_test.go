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
	if !strings.Contains(rendered, "done") || !strings.Contains(rendered, "bad") {
		t.Errorf("disabled theme dropped text: %q", rendered)
	}
}

func TestThemeEnabledWrapsTextInEscapeCodes(t *testing.T) {
	theme := NewTheme(false)

	if got := theme.Success("done"); !strings.Contains(got, "\x1b[") {
		t.Errorf("Success(%q) = %q, want ANSI codes", "done", got)
	}
	if got := theme.Bold("strong"); !strings.Contains(got, "\x1b[1m") {
		t.Errorf("Bold(%q) = %q, want a bold escape", "strong", got)
	}
}

func TestDirColorClassifiesByKeyword(t *testing.T) {
	theme := NewTheme(false)

	if got, want := theme.Dir("images"), theme.Image("images"); got != want {
		t.Errorf("Dir(images) = %q, want the image palette %q", got, want)
	}
	if got, want := theme.Dir("src-backup"), theme.Code("src-backup"); got != want {
		t.Errorf("Dir(src-backup) = %q, want the code palette %q", got, want)
	}
	if got, want := theme.Dir("untitled"), theme.Info("untitled"); got != want {
		t.Errorf("Dir(untitled) = %q, want the info palette %q", got, want)
	}
}

func TestFileColorUsesExtension(t *testing.T) {
	theme := NewTheme(false)

	if got, want := theme.File("holiday.png"), theme.Image("holiday.png"); got != want {
		t.Errorf("File(holiday.png) = %q, want image palette %q", got, want)
	}
	if got, want := theme.File("main.go"), theme.Code("main.go"); got != want {
		t.Errorf("File(main.go) = %q, want code palette %q", got, want)
	}
	if got := theme.File("mystery.zzz"); got != "mystery.zzz" {
		t.Errorf("File(mystery.zzz) = %q, want uncoloured text", got)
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
	out := buf.String()

	for _, want := range []string{"12", "1.5 KB", "1.50 seconds", "2"} {
		if !strings.Contains(out, want) {
			t.Errorf("summary %q does not mention %q", out, want)
		}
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
	out := buf.String()

	if !strings.Contains(out, "cannot move a") {
		t.Errorf("summary missing error detail: %q", out)
	}
	if !strings.Contains(out, "b (dotfile)") {
		t.Errorf("summary missing skip detail: %q", out)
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
	if !strings.Contains(out, "working") {
		t.Errorf("progress output %q does not mention the message", out)
	}
	if !strings.HasSuffix(out, "\n") {
		t.Errorf("progress output %q should end with a newline", out)
	}
}
