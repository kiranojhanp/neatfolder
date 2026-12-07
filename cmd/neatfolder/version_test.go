package main

import "testing"

func TestPickVersion(t *testing.T) {
	tests := []struct {
		name    string
		ldflags string
		build   string
		want    string
	}{
		{"linker value wins", "1.2.3", "v9.9.9", "1.2.3"},
		{"falls back to build info", "dev", "v0.1.0", "v0.1.0"},
		{"devel build info is ignored", "dev", "(devel)", "dev"},
		{"empty build info", "dev", "", "dev"},
		{"both empty", "", "", ""},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := pickVersion(tt.ldflags, tt.build); got != tt.want {
				t.Errorf("pickVersion(%q, %q) = %q, want %q",
					tt.ldflags, tt.build, got, tt.want)
			}
		})
	}
}
