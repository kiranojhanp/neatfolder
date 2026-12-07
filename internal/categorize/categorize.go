// Package categorize maps filenames to broad content categories.
package categorize

import (
	"path/filepath"
	"strings"
)

// categoryByExtension maps a lowercase, dot-free file extension to a category.
var categoryByExtension = map[string]string{
	// images
	"jpg": "images", "jpeg": "images", "png": "images", "gif": "images",
	"bmp": "images", "webp": "images", "svg": "images", "ico": "images",
	// documents
	"pdf": "documents", "doc": "documents", "docx": "documents", "txt": "documents",
	"md": "documents", "rtf": "documents", "odt": "documents", "xlsx": "documents",
	"xls": "documents", "csv": "documents",
	// audio
	"mp3": "audio", "wav": "audio", "flac": "audio", "m4a": "audio",
	"aac": "audio", "ogg": "audio", "wma": "audio",
	// video
	"mp4": "video", "avi": "video", "mkv": "video", "mov": "video",
	"wmv": "video", "flv": "video", "webm": "video",
	// archives
	"zip": "archives", "rar": "archives", "7z": "archives", "tar": "archives",
	"gz": "archives", "bz2": "archives",
	// code
	"js": "code", "ts": "code", "py": "code", "java": "code", "cpp": "code",
	"cs": "code", "php": "code", "html": "code", "css": "code",
	"json": "code", "xml": "code",
	// executables
	"exe": "executables", "msi": "executables", "app": "executables",
	"dmg": "executables", "apk": "executables",
	// fonts
	"ttf": "fonts", "otf": "fonts", "woff": "fonts", "woff2": "fonts",
}

// Other is the category used for files with no recognised extension.
const Other = "others"

// Category returns the category for filename based on its extension.
// Matching is case-insensitive. Unrecognised extensions return Other.
func Category(filename string) string {
	ext := strings.ToLower(strings.TrimPrefix(filepath.Ext(filename), "."))
	if ext == "" {
		return Other
	}
	if category, ok := categoryByExtension[ext]; ok {
		return category
	}
	return Other
}
