package categorize

import "testing"

func TestCategory(t *testing.T) {
	tests := []struct {
		filename string
		want     string
	}{
		{"photo.jpg", "images"},
		{"photo.JPEG", "images"},
		{"icon.svg", "images"},
		{"report.pdf", "documents"},
		{"notes.md", "documents"},
		{"sheet.xlsx", "documents"},
		{"song.mp3", "audio"},
		{"clip.MP4", "video"},
		{"bundle.zip", "archives"},
		{"archive.tar.gz", "archives"},
		{"main.go", "others"},
		{"script.ts", "code"},
		{"index.html", "code"},
		{"setup.exe", "executables"},
		{"font.woff2", "fonts"},
		{"README", "others"},
		{"noextension", "others"},
		{"", "others"},
		{"weird.ext", "others"},
	}

	for _, tt := range tests {
		t.Run(tt.filename, func(t *testing.T) {
			if got := Category(tt.filename); got != tt.want {
				t.Errorf("Category(%q) = %q, want %q", tt.filename, got, tt.want)
			}
		})
	}
}

func TestCategoryIsCaseInsensitive(t *testing.T) {
	// Assert concrete categories, not one call against another: comparing
	// Category(a) to Category(b) would pass even if both returned "".
	tests := []struct {
		filename string
		want     string
	}{
		{"A.PNG", "images"},
		{"b.MP3", "audio"},
		{"C.Zip", "archives"},
		{"Report.PDF", "documents"},
		{"Main.GO", "others"}, // .go is coloured as code but grouped as others
	}

	for _, tt := range tests {
		if got := Category(tt.filename); got != tt.want {
			t.Errorf("Category(%q) = %q, want %q", tt.filename, got, tt.want)
		}
	}
}
