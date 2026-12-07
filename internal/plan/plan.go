// Package plan decides which directory a file belongs in.
package plan

import (
	"fmt"
	"path/filepath"
	"strings"
	"time"
	"unicode"

	"github.com/kiranojhanp/neatfolder/internal/categorize"
)

// Method identifies how files are grouped into directories.
type Method string

const (
	// MethodExtension groups files by content category (images, documents, ...).
	MethodExtension Method = "extension"
	// MethodName groups files by the first letter of their name.
	MethodName Method = "name"
	// MethodDate groups files into documents/<year>/<month>.
	MethodDate Method = "date"
	// MethodSize groups files into small/medium/large buckets.
	MethodSize Method = "size"
)

// AllMethods lists the supported grouping methods in presentation order.
var AllMethods = []Method{MethodExtension, MethodName, MethodDate, MethodSize}

// ParseMethod validates a grouping method name.
func ParseMethod(s string) (Method, error) {
	for _, m := range AllMethods {
		if string(m) == s {
			return m, nil
		}
	}
	names := make([]string, len(AllMethods))
	for i, m := range AllMethods {
		names[i] = string(m)
	}
	return "", fmt.Errorf("invalid method %q: valid options are %s", s, strings.Join(names, ", "))
}

const (
	mebibyte     = 1024 * 1024
	hundredMiB   = 100 * mebibyte
	unnamedGroup = "other"
)

// TargetDir returns the directory (relative to the organised root) for a file.
// method selects the grouping strategy; size and mtime are only used by the
// size and date methods respectively.
func TargetDir(method Method, filename string, size int64, mtime time.Time) string {
	base := filepath.Base(filename)

	switch method {
	case MethodName:
		if base == "" || base == "." || base == string(filepath.Separator) {
			return unnamedGroup
		}
		first := strings.ToLower(string([]rune(base)[0]))
		// Only letters and digits make safe, meaningful directory names.
		r := []rune(first)
		if len(r) != 1 || (!unicode.IsLetter(r[0]) && !unicode.IsDigit(r[0])) {
			return unnamedGroup
		}
		return first

	case MethodDate:
		return fmt.Sprintf("documents/%d/%02d", mtime.Year(), int(mtime.Month()))

	case MethodSize:
		switch {
		case size < mebibyte:
			return "small"
		case size < hundredMiB:
			return "medium"
		default:
			return "large"
		}

	case MethodExtension:
		fallthrough
	default:
		return categorize.Category(base)
	}
}
