// Package ui renders coloured terminal output, the organization summary and
// the progress indicator.
package ui

import (
	"fmt"
	"io"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/fatih/color"

	"github.com/kiranojhanp/neatfolder/internal/organize"
	"github.com/kiranojhanp/neatfolder/internal/units"
)

// ColorDisabled reports whether colour output should be suppressed. It honours
// NO_COLOR, TERM=dumb and whether stdout is a terminal.
func ColorDisabled() bool { return color.NoColor }

// Theme renders text with ANSI colours. A disabled theme returns plain text so
// output stays clean when piped or when NO_COLOR is set.
type Theme struct {
	disabled bool
}

// NewTheme returns a theme. Pass true to disable all colour.
func NewTheme(disabled bool) *Theme { return &Theme{disabled: disabled} }

func (t *Theme) paint(code, text string) string {
	if t.disabled {
		return text
	}
	return "\x1b[" + code + "m" + text + "\x1b[0m"
}

func rgb(r, g, b int) string {
	return "38;2;" + strconv.Itoa(r) + ";" + strconv.Itoa(g) + ";" + strconv.Itoa(b)
}

// Status colours.
func (t *Theme) Success(text string) string { return t.paint("32", text) }
func (t *Theme) Warning(text string) string { return t.paint("33", text) }
func (t *Theme) Error(text string) string   { return t.paint("31", text) }
func (t *Theme) Info(text string) string    { return t.paint("36", text) }
func (t *Theme) Dim(text string) string     { return t.paint("90", text) }
func (t *Theme) Bold(text string) string    { return t.paint("1", text) }

// File type colours, matching the palette of the original TypeScript version.
func (t *Theme) Code(text string) string     { return t.paint(rgb(255, 165, 0), text) }
func (t *Theme) Document(text string) string { return t.paint(rgb(65, 105, 225), text) }
func (t *Theme) Image(text string) string    { return t.paint(rgb(218, 112, 214), text) }
func (t *Theme) Video(text string) string    { return t.paint(rgb(0, 206, 209), text) }
func (t *Theme) Audio(text string) string    { return t.paint(rgb(50, 205, 50), text) }
func (t *Theme) Archive(text string) string  { return t.paint(rgb(220, 20, 60), text) }

// dirKeywords maps a directory name fragment to a file-type palette.
var dirKeywords = []struct {
	fragments []string
	paint     func(*Theme, string) string
}{
	{[]string{"code", "script", "src", "source"}, (*Theme).Code},
	{[]string{"doc", "text", "document", "paper"}, (*Theme).Document},
	{[]string{"image", "photo", "picture", "graphic"}, (*Theme).Image},
	{[]string{"video", "movie", "film", "clip"}, (*Theme).Video},
	{[]string{"audio", "music", "sound", "mp3"}, (*Theme).Audio},
	{[]string{"archive", "zip", "compressed", "backup"}, (*Theme).Archive},
}

// Dir colours a directory name by the kind of content its name suggests.
func (t *Theme) Dir(name string) string {
	lower := strings.ToLower(name)
	for _, entry := range dirKeywords {
		for _, fragment := range entry.fragments {
			if strings.Contains(lower, fragment) {
				return entry.paint(t, name)
			}
		}
	}
	return t.Info(name)
}

// colourExtensions is wider than the grouping table: it exists so the preview
// tree can colour files the organizer will not regroup (for example Go files
// that belong in "others").
var colourExtensions = map[string]string{
	"js": "code", "ts": "code", "jsx": "code", "tsx": "code", "py": "code",
	"go": "code", "rs": "code", "java": "code", "c": "code", "cpp": "code",
	"rb": "code", "swift": "code", "kt": "code", "cs": "code", "php": "code",
	"html": "code", "css": "code",

	"txt": "document", "md": "document", "pdf": "document", "doc": "document",
	"docx": "document", "rtf": "document", "odt": "document", "xlsx": "document",
	"xls": "document", "csv": "document", "ppt": "document", "pptx": "document",

	"jpg": "image", "jpeg": "image", "png": "image", "gif": "image",
	"bmp": "image", "svg": "image", "webp": "image", "ico": "image",
	"tiff": "image", "raw": "image",

	"mp4": "video", "avi": "video", "mov": "video", "mkv": "video",
	"webm": "video", "flv": "video", "wmv": "video", "m4v": "video",
	"mpg": "video", "mpeg": "video", "3gp": "video",

	"mp3": "audio", "wav": "audio", "flac": "audio", "aac": "audio",
	"ogg": "audio", "m4a": "audio", "wma": "audio", "opus": "audio",
	"alac": "audio", "aiff": "audio",

	"zip": "archive", "tar": "archive", "gz": "archive", "rar": "archive",
	"7z": "archive", "bz2": "archive", "xz": "archive", "iso": "archive",
	"tgz": "archive", "tbz2": "archive",
}

// File colours a file name by its extension. Unknown extensions are returned
// unchanged.
func (t *Theme) File(name string) string {
	ext := strings.ToLower(strings.TrimPrefix(filepath.Ext(name), "."))
	switch colourExtensions[ext] {
	case "code":
		return t.Code(name)
	case "document":
		return t.Document(name)
	case "image":
		return t.Image(name)
	case "video":
		return t.Video(name)
	case "audio":
		return t.Audio(name)
	case "archive":
		return t.Archive(name)
	default:
		return name
	}
}

// WriteSummary prints the statistics of a run. It writes nothing unless
// verbose is set.
func WriteSummary(w io.Writer, stats organize.Stats, duration time.Duration, verbose bool) {
	if !verbose {
		return
	}

	fmt.Fprintln(w, "\nOrganization Summary:")
	fmt.Fprintf(w, "Files processed: %d\n", stats.FilesProcessed)
	fmt.Fprintf(w, "Total data moved: %s\n", units.FormatSize(stats.BytesMoved))
	fmt.Fprintf(w, "Time taken: %.2f seconds\n", duration.Seconds())
	fmt.Fprintf(w, "Directories created: %d\n", len(stats.Created))

	if len(stats.Errors) > 0 {
		fmt.Fprintln(w, "\nErrors encountered:")
		for _, message := range stats.Errors {
			fmt.Fprintf(w, "- %s\n", message)
		}
	}
	if len(stats.Skipped) > 0 {
		fmt.Fprintln(w, "\nSkipped files:")
		for _, message := range stats.Skipped {
			fmt.Fprintf(w, "- %s\n", message)
		}
	}
}

// --- progress ---------------------------------------------------------------

var spinnerFrames = []string{"⠋", "⠙", "⠹", "⠸", "⠼", "⠴", "⠦", "⠧", "⠇", "⠏"}

// Progress is an animated single-line spinner. When disabled it writes
// nothing, which keeps output scriptable.
type Progress struct {
	out     io.Writer
	enabled bool

	mu     sync.Mutex
	active bool
	frame  int
	stop   chan struct{}
	done   chan struct{}
}

// NewProgress creates a progress indicator writing to out.
func NewProgress(out io.Writer, enabled bool) *Progress {
	return &Progress{out: out, enabled: enabled}
}

// Start begins animating with the given message.
func (p *Progress) Start(message string) {
	if !p.enabled {
		return
	}

	p.mu.Lock()
	if p.active {
		p.mu.Unlock()
		return
	}
	p.active = true
	p.frame = 0
	p.stop = make(chan struct{})
	p.done = make(chan struct{})
	p.mu.Unlock()

	fmt.Fprintf(p.out, "\r%s...", message)

	go func(stop, done chan struct{}, message string) {
		ticker := time.NewTicker(80 * time.Millisecond)
		defer ticker.Stop()
		defer close(done)

		for {
			select {
			case <-stop:
				return
			case <-ticker.C:
				p.mu.Lock()
				frame := spinnerFrames[p.frame%len(spinnerFrames)]
				p.frame++
				p.mu.Unlock()
				fmt.Fprintf(p.out, "\r%s %s...", frame, message)
			}
		}
	}(p.stop, p.done, message)
}

// Stop halts the animation and terminates the line.
func (p *Progress) Stop() {
	if !p.enabled {
		return
	}

	p.mu.Lock()
	if !p.active {
		p.mu.Unlock()
		return
	}
	p.active = false
	stop, done := p.stop, p.done
	p.mu.Unlock()

	close(stop)
	<-done
	fmt.Fprintln(p.out, "")
}
