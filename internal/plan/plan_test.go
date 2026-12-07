package plan

import (
	"strings"
	"testing"
	"time"
)

func TestParseMethod(t *testing.T) {
	for _, valid := range []string{"extension", "name", "date", "size"} {
		got, err := ParseMethod(valid)
		if err != nil {
			t.Fatalf("ParseMethod(%q) returned error: %v", valid, err)
		}
		if string(got) != valid {
			t.Errorf("ParseMethod(%q) = %q, want %q", valid, got, valid)
		}
	}

	for _, invalid := range []string{"", "Extension", "colour", "ext"} {
		if _, err := ParseMethod(invalid); err == nil {
			t.Errorf("ParseMethod(%q) = nil error, want error", invalid)
		}
	}
}

func TestTargetDir(t *testing.T) {
	modified := time.Date(2024, time.March, 9, 15, 4, 5, 0, time.UTC)

	tests := []struct {
		name     string
		method   Method
		filename string
		size     int64
		mtime    time.Time
		want     string
	}{
		{
			name: "extension groups by category", method: MethodExtension,
			filename: "holiday.png", size: 10, mtime: modified, want: "images",
		},
		{
			name: "extension falls back to others", method: MethodExtension,
			filename: "unknown.xyz", size: 10, mtime: modified, want: "others",
		},
		{
			name: "name uses lowercase first letter", method: MethodName,
			filename: "Report.pdf", size: 10, mtime: modified, want: "r",
		},
		{
			name: "name uses digit", method: MethodName,
			filename: "2024-budget.xlsx", size: 10, mtime: modified, want: "2",
		},
		{
			name: "date nests under documents/year/month", method: MethodDate,
			filename: "a.txt", size: 10, mtime: modified, want: "documents/2024/03",
		},
		{
			name: "size small", method: MethodSize,
			filename: "a.txt", size: 1024, mtime: modified, want: "small",
		},
		{
			name: "size medium", method: MethodSize,
			filename: "a.txt", size: 5 * 1024 * 1024, mtime: modified, want: "medium",
		},
		{
			name: "size large", method: MethodSize,
			filename: "a.txt", size: 500 * 1024 * 1024, mtime: modified, want: "large",
		},
		{
			name: "size boundary at 1MiB is medium", method: MethodSize,
			filename: "a.txt", size: 1024 * 1024, mtime: modified, want: "medium",
		},
		{
			name: "size boundary at 100MiB is large", method: MethodSize,
			filename: "a.txt", size: 100 * 1024 * 1024, mtime: modified, want: "large",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := TargetDir(tt.method, tt.filename, tt.size, tt.mtime); got != tt.want {
				t.Errorf("TargetDir(%q, %q) = %q, want %q",
					tt.method, tt.filename, got, tt.want)
			}
		})
	}
}

func TestTargetDirNeverReturnsTraversal(t *testing.T) {
	// Grouping directories are joined onto the root path, so they must never
	// contain a separator or a parent reference.
	filenames := []string{"../../etc/passwd", "..", "a/b/c.txt", "\\..\\..\\x"}

	for _, filename := range filenames {
		for _, method := range []Method{MethodName, MethodExtension} {
			got := TargetDir(method, filename, 1, time.Now())
			if strings.ContainsAny(got, `/\`) || got == ".." {
				t.Errorf("TargetDir(%q, %q) = %q, want a single safe path segment",
					method, filename, got)
			}
		}
	}
}
