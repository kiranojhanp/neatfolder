// Package units parses and formats human-readable byte sizes.
package units

import (
	"fmt"
	"math"
	"regexp"
	"strconv"
	"strings"
)

// sizePattern matches an optional decimal number followed by an optional unit.
var sizePattern = regexp.MustCompile(`(?i)^(\d+(?:\.\d+)?)\s*(B|KB|MB|GB|TB)$|^(\d+(?:\.\d+)?)$`)

var multipliers = map[string]float64{
	"B":  1,
	"KB": 1024,
	"MB": 1024 * 1024,
	"GB": 1024 * 1024 * 1024,
	"TB": 1024 * 1024 * 1024 * 1024,
}

// ParseSize converts a human-readable size such as "1KB", "1.5MB" or "100"
// into a byte count. An empty string or "0" parses as zero. "Infinity"
// parses as math.MaxInt64, which acts as an unbounded upper limit.
func ParseSize(s string) (int64, error) {
	trimmed := strings.TrimSpace(s)
	if trimmed == "" || trimmed == "0" {
		return 0, nil
	}
	if strings.EqualFold(trimmed, "infinity") {
		return math.MaxInt64, nil
	}

	match := sizePattern.FindStringSubmatch(trimmed)
	if match == nil {
		return 0, fmt.Errorf("invalid size %q: use formats like 100, 1KB, 1.5MB, 2GB", s)
	}

	number, unit := match[1], match[2]
	if match[3] != "" {
		number, unit = match[3], "B"
	}

	value, err := strconv.ParseFloat(number, 64)
	if err != nil {
		return 0, fmt.Errorf("invalid size %q: %w", s, err)
	}

	bytes := value * multipliers[strings.ToUpper(unit)]
	if bytes > math.MaxInt64 {
		return math.MaxInt64, nil
	}
	return int64(bytes), nil
}

// FormatSize renders a byte count as a compact human-readable string,
// for example 1536 becomes "1.5 KB".
func FormatSize(bytes int64) string {
	if bytes == 0 {
		return "0 B"
	}

	suffixes := []string{"B", "KB", "MB", "GB", "TB", "PB"}
	value := float64(bytes)
	index := 0
	for value >= 1024 && index < len(suffixes)-1 {
		value /= 1024
		index++
	}

	text := strconv.FormatFloat(value, 'f', 2, 64)
	text = strings.TrimRight(text, "0")
	text = strings.TrimRight(text, ".")

	return text + " " + suffixes[index]
}
