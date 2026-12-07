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
	pairs := [][2]string{
		{"A.PNG", "a.png"},
		{"b.MP3", "b.mp3"},
		{"C.Zip", "c.zip"},
	}
	for _, p := range pairs {
		if Category(p[0]) != Category(p[1]) {
			t.Errorf("Category(%q)=%q differs from Category(%q)=%q",
				p[0], Category(p[0]), p[1], Category(p[1]))
		}
	}
}
