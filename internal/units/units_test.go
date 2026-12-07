package units

import (
	"math"
	"testing"
)

func TestParseSize(t *testing.T) {
	tests := []struct {
		name    string
		input   string
		want    int64
		wantErr bool
	}{
		{name: "zero", input: "0", want: 0},
		{name: "empty is zero", input: "", want: 0},
		{name: "infinity", input: "Infinity", want: math.MaxInt64},
		{name: "plain bytes", input: "100", want: 100},
		{name: "explicit bytes unit", input: "512B", want: 512},
		{name: "kilobytes", input: "1KB", want: 1024},
		{name: "lowercase unit", input: "2kb", want: 2048},
		{name: "megabytes", input: "1MB", want: 1024 * 1024},
		{name: "fractional megabytes", input: "1.5MB", want: 1572864},
		{name: "gigabytes", input: "2GB", want: 2 * 1024 * 1024 * 1024},
		{name: "terabytes", input: "1TB", want: 1024 * 1024 * 1024 * 1024},
		{name: "space between value and unit", input: "3 MB", want: 3 * 1024 * 1024},
		{name: "surrounding whitespace", input: " 4KB ", want: 4096},
		{name: "negative rejected", input: "-1MB", wantErr: true},
		{name: "garbage rejected", input: "abc", wantErr: true},
		{name: "unknown unit rejected", input: "1XB", wantErr: true},
		{name: "partial unit rejected", input: "1MBx", wantErr: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := ParseSize(tt.input)
			if tt.wantErr {
				if err == nil {
					t.Fatalf("ParseSize(%q) = %d, want error", tt.input, got)
				}
				return
			}
			if err != nil {
				t.Fatalf("ParseSize(%q) returned unexpected error: %v", tt.input, err)
			}
			if got != tt.want {
				t.Errorf("ParseSize(%q) = %d, want %d", tt.input, got, tt.want)
			}
		})
	}
}

func TestFormatSize(t *testing.T) {
	tests := []struct {
		bytes int64
		want  string
	}{
		{bytes: 0, want: "0 B"},
		{bytes: 1, want: "1 B"},
		{bytes: 1024, want: "1 KB"},
		{bytes: 1536, want: "1.5 KB"},
		{bytes: 1024 * 1024, want: "1 MB"},
		{bytes: 5 * 1024 * 1024 * 1024, want: "5 GB"},
	}

	for _, tt := range tests {
		if got := FormatSize(tt.bytes); got != tt.want {
			t.Errorf("FormatSize(%d) = %q, want %q", tt.bytes, got, tt.want)
		}
	}
}
