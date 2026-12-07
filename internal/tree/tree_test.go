package tree

import "testing"

func TestRenderSimpleTree(t *testing.T) {
	dirs := map[string][]string{
		"images": {"a.png", "b.jpg"},
		"code":   {"x.ts"},
	}

	want := "├── code\n" +
		"│   └── x.ts\n" +
		"└── images\n" +
		"    ├── a.png\n" +
		"    └── b.jpg\n"

	if got := Render(dirs, Options{}); got != want {
		t.Errorf("Render() =\n%s\nwant:\n%s", got, want)
	}
}

func TestRenderNestedDirectories(t *testing.T) {
	dirs := map[string][]string{
		"documents/2024/03": {"report.pdf"},
	}

	want := "└── documents\n" +
		"    └── 2024\n" +
		"        └── 03\n" +
		"            └── report.pdf\n"

	if got := Render(dirs, Options{}); got != want {
		t.Errorf("Render() =\n%s\nwant:\n%s", got, want)
	}
}

func TestRenderEmptyReturnsEmptyString(t *testing.T) {
	if got := Render(map[string][]string{}, Options{}); got != "" {
		t.Errorf("Render(empty) = %q, want empty string", got)
	}
}

func TestRenderIsDeterministic(t *testing.T) {
	first := Render(map[string][]string{
		"zebra": {"b.txt", "a.txt"},
		"alpha": {"c.txt"},
	}, Options{})
	second := Render(map[string][]string{
		"alpha": {"c.txt"},
		"zebra": {"a.txt", "b.txt"},
	}, Options{})

	if first != second {
		t.Errorf("Render is not deterministic:\n%s\n---\n%s", first, second)
	}

	// "alpha" sorts before "zebra", and files sort within a directory.
	want := "├── alpha\n" +
		"│   └── c.txt\n" +
		"└── zebra\n" +
		"    ├── a.txt\n" +
		"    └── b.txt\n"
	if first != want {
		t.Errorf("Render() =\n%s\nwant:\n%s", first, want)
	}
}

func TestRenderWrapsLongFileNames(t *testing.T) {
	// A root-level entry has a 4-column connector, leaving 6 columns at width 10.
	dirs := map[string][]string{"abcdefghijklmn": nil}

	want := "└── abcdef\n" +
		"    ghijkl\n" +
		"    mn\n"

	if got := Render(dirs, Options{Width: 10}); got != want {
		t.Errorf("Render(width=10) =\n%s\nwant:\n%s", got, want)
	}
}

func TestRenderASCII(t *testing.T) {
	dirs := map[string][]string{"images": {"a.png"}}

	want := "└── images\n" +
		"    └── a.png\n"
	if got := Render(dirs, Options{ASCII: true}); got == want {
		t.Fatal("ASCII renderer produced ANSI output")
	}

	wantASCII := "`-- images\n" +
		"    `-- a.png\n"
	if got := Render(dirs, Options{ASCII: true}); got != wantASCII {
		t.Errorf("Render(ASCII) =\n%s\nwant:\n%s", got, wantASCII)
	}
}

func TestRenderAppliesColorizer(t *testing.T) {
	dirs := map[string][]string{"images": {"a.png"}}

	colorize := func(name string, isDir bool) string {
		if isDir {
			return "<d:" + name + ">"
		}
		return "<f:" + name + ">"
	}

	want := "└── <d:images>\n" +
		"    └── <f:a.png>\n"

	if got := Render(dirs, Options{Colorize: colorize}); got != want {
		t.Errorf("Render with Colorize =\n%s\nwant:\n%s", got, want)
	}
}

func TestRenderColorizerDoesNotAffectWrapping(t *testing.T) {
	dirs := map[string][]string{"abcdefghijklmn": nil}

	colorize := func(name string, _ bool) string { return "<<" + name + ">>" }

	// Chunks are still six plain characters wide; escape codes must not count
	// towards the width budget.
	want := "└── <<abcdef>>\n" +
		"    <<ghijkl>>\n" +
		"    <<mn>>\n"

	if got := Render(dirs, Options{Width: 10, Colorize: colorize}); got != want {
		t.Errorf("Render with Colorize and width =\n%s\nwant:\n%s", got, want)
	}
}
