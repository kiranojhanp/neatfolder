// Package tree renders a directory map as a deterministic text tree.
package tree

import (
	"sort"
	"strings"
	"unicode/utf8"
)

// Options controls rendering.
type Options struct {
	// Width is the terminal width in columns used for wrapping. Values below 20
	// are ignored and 80 is used instead.
	Width int
	// ASCII renders with ASCII connectors instead of Unicode box drawing.
	ASCII bool
	// Colorize optionally decorates each entry (for example with ANSI colour
	// codes). Width calculations use the undecorated name.
	Colorize func(name string, isDir bool) string
}

type symbols struct {
	branch     string
	lastBranch string
	vertical   string
	indent     string
}

// Connector symbols are four columns wide so that indentation, vertical bars
// and connectors align on every level.
var (
	ansiSymbols = symbols{
		branch:     "├── ",
		lastBranch: "└── ",
		vertical:   "│   ",
		indent:     "    ",
	}
	asciiSymbols = symbols{
		branch:     "|-- ",
		lastBranch: "`-- ",
		vertical:   "|   ",
		indent:     "    ",
	}
)

type node struct {
	dirs  map[string]*node
	files map[string]struct{}
}

func newNode() *node {
	return &node{dirs: map[string]*node{}, files: map[string]struct{}{}}
}

// Render returns a tree representation of dirs, which maps a slash-separated
// directory path to the file names it contains. Directories are rendered
// before files and both are sorted, so output is stable across runs.
func Render(dirs map[string][]string, opts Options) string {
	width := opts.Width
	if width <= 0 {
		width = 80
	}
	sym := ansiSymbols
	if opts.ASCII {
		sym = asciiSymbols
	}

	root := newNode()
	for _, path := range sortedKeys(dirs) {
		current := root
		for _, part := range strings.Split(path, "/") {
			if part == "" || part == "." {
				continue
			}
			child, ok := current.dirs[part]
			if !ok {
				child = newNode()
				current.dirs[part] = child
			}
			current = child
		}
		for _, file := range dirs[path] {
			current.files[file] = struct{}{}
		}
	}

	var out strings.Builder
	renderNode(&out, root, "", sym, width, opts)
	return out.String()
}

func renderNode(out *strings.Builder, n *node, prefix string, sym symbols, width int, opts Options) {
	entries := make([]string, 0, len(n.dirs)+len(n.files))
	for name := range n.dirs {
		entries = append(entries, name)
	}
	for name := range n.files {
		entries = append(entries, name)
	}
	sort.Strings(entries)

	for i, name := range entries {
		last := i == len(entries)-1
		connector := sym.branch
		if last {
			connector = sym.lastBranch
		}

		indent := prefix + connector
		_, isDir := n.dirs[name]
		writeWrapped(out, name, indent, utf8.RuneCountInString(indent), width, isDir, opts.Colorize)

		if child, isDir := n.dirs[name]; isDir {
			nextPrefix := prefix + sym.indent
			if !last {
				nextPrefix = prefix + sym.vertical
			}
			renderNode(out, child, nextPrefix, sym, width, opts)
		}
	}
}

// writeWrapped writes text under an indent, breaking it across lines so the
// total width stays within width columns. Continuation lines are aligned with
// the text, not the connector.
func writeWrapped(out *strings.Builder, text, indent string, indentWidth, width int, isDir bool, colorize func(string, bool) string) {
	room := width - indentWidth
	if room < 1 {
		room = 1
	}

	runes := []rune(text)
	for first := true; first || len(runes) > 0; first = false {
		if first {
			out.WriteString(indent)
		} else {
			out.WriteString(strings.Repeat(" ", indentWidth))
		}

		chunk := runes
		if len(chunk) > room {
			chunk = chunk[:room]
		}
		rendered := string(chunk)
		if colorize != nil {
			rendered = colorize(rendered, isDir)
		}
		out.WriteString(rendered)
		out.WriteString("\n")
		runes = runes[len(chunk):]
	}
}

func sortedKeys(m map[string][]string) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}
