// Package organize scans a directory, decides where each file belongs, and
// moves files there. It never overwrites: name clashes are resolved by adding
// a numeric suffix.
package organize

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/kiranojhanp/neatfolder/internal/fsmove"
	"github.com/kiranojhanp/neatfolder/internal/plan"
)

// Options configures a scan or an organise run.
type Options struct {
	// Method selects how files are grouped.
	Method plan.Method
	// Recursive includes files in subdirectories.
	Recursive bool
	// MaxDepth limits how many directory levels below the root are scanned.
	// Zero or negative means unlimited.
	MaxDepth int
	// MinSize and MaxSize bound the files considered, in bytes. Zero means no
	// bound.
	MinSize int64
	MaxSize int64
	// IgnoreDotfiles skips files and directories whose name starts with a dot.
	IgnoreDotfiles bool
	// DryRun plans moves without touching the filesystem.
	DryRun bool
}

// Stats accumulates the outcome of a run.
type Stats struct {
	FilesProcessed int
	BytesMoved     int64
	Errors         []string
	Skipped        []string
	Created        []string
}

// Mapping is a single planned file move. The JSON field names match the
// columns written by earlier versions of NeatFolder so databases stay readable.
type Mapping struct {
	SourcePath string    `json:"sourcePath"`
	TargetPath string    `json:"targetPath"`
	Size       int64     `json:"size"`
	Modified   time.Time `json:"modifiedTime"`
}

// Result describes what an organise run did or would do.
type Result struct {
	Root     string
	Method   plan.Method
	Duration time.Duration
	// Mappings is everything the run planned to move.
	Mappings []Mapping
	// Applied is the subset that actually moved. On success it equals
	// Mappings; after an interruption it is the honest record of progress.
	Applied []Mapping
	Before  map[string][]string
	After   map[string][]string
	Stats   Stats
}

// Scan returns the absolute paths of files under root that match opts.
func Scan(root string, opts Options) ([]string, error) {
	info, err := os.Stat(root)
	if err != nil {
		return nil, fmt.Errorf("cannot access %s: %w", root, err)
	}
	if !info.IsDir() {
		return nil, fmt.Errorf("%s is not a directory", root)
	}

	var files []string
	err = filepath.WalkDir(root, func(path string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if path == root {
			return nil
		}

		rel, err := filepath.Rel(root, path)
		if err != nil {
			return err
		}
		depth := strings.Count(filepath.ToSlash(rel), "/")

		if entry.IsDir() {
			if !opts.Recursive {
				return filepath.SkipDir
			}
			if opts.IgnoreDotfiles && strings.HasPrefix(entry.Name(), ".") {
				return filepath.SkipDir
			}
			// A directory at this depth can only contain files deeper than the
			// allowed maximum, so there is no reason to descend.
			if opts.MaxDepth > 0 && depth >= opts.MaxDepth {
				return filepath.SkipDir
			}
			return nil
		}

		// Dotfiles are returned so the planner can report them as skipped
		// instead of dropping them silently. Dot directories are not walked.
		if opts.MaxDepth > 0 && depth > opts.MaxDepth {
			return nil
		}
		files = append(files, path)
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("scanning %s: %w", root, err)
	}

	sort.Strings(files)
	return files, nil
}

// Run scans root, plans moves and, unless DryRun is set, performs them.
func Run(ctx context.Context, root string, opts Options) (Result, error) {
	absRoot, err := filepath.Abs(root)
	if err != nil {
		return Result{}, fmt.Errorf("resolving %s: %w", root, err)
	}
	started := time.Now()
	if err := ctx.Err(); err != nil {
		return Result{}, err
	}

	files, err := Scan(absRoot, opts)
	if err != nil {
		return Result{}, err
	}

	result := Result{
		Root:   absRoot,
		Method: opts.Method,
		Before: map[string][]string{},
		After:  map[string][]string{},
	}

	for _, file := range files {
		key := relativeKey(absRoot, filepath.Dir(file))
		result.Before[key] = append(result.Before[key], filepath.Base(file))
	}
	sortStructure(result.Before)

	result.Mappings = planMoves(absRoot, files, opts, &result.Stats)

	if err := ctx.Err(); err != nil {
		return result, err
	}
	apply(ctx, result.Mappings, opts, &result.Stats, &result.Applied)

	// Describe only what was actually done. A dry run applies everything
	// virtually, so this still previews the full plan.
	result.After = StructureAfter(absRoot, result.Applied)
	result.Duration = time.Since(started)

	if err := ctx.Err(); err != nil {
		return result, err
	}
	return result, nil
}

// Apply executes a plan that was produced by an earlier Run, for example after
// the user reviewed a dry run. It moves exactly the planned files: anything
// that appeared in the directory after planning is deliberately left alone, so
// what the user approved is what runs.
func Apply(ctx context.Context, planned Result, opts Options) (Result, error) {
	started := time.Now()

	result := Result{
		Root:     planned.Root,
		Method:   planned.Method,
		Mappings: planned.Mappings,
		Before:   planned.Before,
		After:    map[string][]string{},
	}
	if err := ctx.Err(); err != nil {
		return result, err
	}

	apply(ctx, result.Mappings, opts, &result.Stats, &result.Applied)
	result.After = StructureAfter(result.Root, result.Applied)
	result.Duration = time.Since(started)

	if err := ctx.Err(); err != nil {
		return result, err
	}
	return result, nil
}

// planMoves builds the list of moves, applying filters and resolving clashes.
func planMoves(root string, files []string, opts Options, stats *Stats) []Mapping {
	mappings := make([]Mapping, 0, len(files))
	reserved := map[string]struct{}{}

	for _, path := range files {
		info, err := os.Lstat(path)
		if err != nil {
			stats.Errors = append(stats.Errors, fmt.Sprintf("cannot stat %s: %v", path, err))
			continue
		}
		if !info.Mode().IsRegular() && info.Mode()&os.ModeSymlink == 0 {
			continue
		}

		size := info.Size()
		name := filepath.Base(path)

		if opts.MinSize > 0 && size < opts.MinSize {
			stats.Skipped = append(stats.Skipped, fmt.Sprintf("%s (smaller than %d bytes)", path, opts.MinSize))
			continue
		}
		if opts.MaxSize > 0 && size > opts.MaxSize {
			stats.Skipped = append(stats.Skipped, fmt.Sprintf("%s (larger than %d bytes)", path, opts.MaxSize))
			continue
		}
		if opts.IgnoreDotfiles && strings.HasPrefix(name, ".") {
			stats.Skipped = append(stats.Skipped, fmt.Sprintf("%s (dotfile)", path))
			continue
		}

		targetDir := plan.TargetDir(opts.Method, name, size, info.ModTime())
		target := filepath.Join(root, targetDir, name)

		if samePath(target, path) {
			stats.Skipped = append(stats.Skipped, fmt.Sprintf("%s (already in place)", path))
			continue
		}

		if pathTaken(target, reserved) {
			unique, err := uniquePath(target, reserved)
			if err != nil {
				stats.Errors = append(stats.Errors, err.Error())
				continue
			}
			target = unique
		}
		reserved[reservationKey(target)] = struct{}{}

		mappings = append(mappings, Mapping{
			SourcePath: path,
			TargetPath: target,
			Size:       size,
			Modified:   info.ModTime(),
		})
	}

	return mappings
}

// reservationKey normalises a path for collision tracking. macOS and Windows
// filesystems are case-insensitive but case-preserving, so "README.md" and
// "Readme.md" are the same file even though the strings differ. Reserving by a
// lower-cased key keeps two planned moves from racing for one name.
func reservationKey(path string) string {
	return strings.ToLower(filepath.Clean(path))
}

func pathTaken(path string, reserved map[string]struct{}) bool {
	if _, ok := reserved[reservationKey(path)]; ok {
		return true
	}
	_, err := os.Lstat(path)
	return err == nil
}

// uniquePath returns a non-existing variant of path, for example
// "report (1).pdf" when "report.pdf" is taken.
func uniquePath(path string, reserved map[string]struct{}) (string, error) {
	dir := filepath.Dir(path)
	ext := filepath.Ext(path)
	stem := strings.TrimSuffix(filepath.Base(path), ext)

	for i := 1; i <= 10_000; i++ {
		candidate := filepath.Join(dir, fmt.Sprintf("%s (%d)%s", stem, i, ext))
		if !pathTaken(candidate, reserved) {
			return candidate, nil
		}
	}
	return "", fmt.Errorf("cannot find a free name for %s", path)
}

func apply(ctx context.Context, mappings []Mapping, opts Options, stats *Stats, applied *[]Mapping) {
	created := map[string]struct{}{}
	for _, m := range mappings {
		if ctx.Err() != nil {
			return
		}

		if opts.DryRun {
			stats.FilesProcessed++
			stats.BytesMoved += m.Size
			*applied = append(*applied, m)
			continue
		}

		dir := filepath.Dir(m.TargetPath)
		if _, err := os.Stat(dir); errors.Is(err, fs.ErrNotExist) {
			if err := os.MkdirAll(dir, 0o755); err != nil {
				stats.Errors = append(stats.Errors, fmt.Sprintf("cannot create %s: %v", dir, err))
				continue
			}
			if _, seen := created[dir]; !seen {
				created[dir] = struct{}{}
				stats.Created = append(stats.Created, dir)
			}
		}

		if err := fsmove.File(m.SourcePath, m.TargetPath); err != nil {
			stats.Errors = append(stats.Errors, describeMoveFailure(m.SourcePath, err))
			continue
		}

		stats.FilesProcessed++
		stats.BytesMoved += m.Size
		*applied = append(*applied, m)
	}
}

// describeMoveFailure turns a move error into something actionable. Moving a
// file out of a directory needs write permission on that directory, which is
// the usual cause of a permission error here.
func describeMoveFailure(source string, err error) string {
	if errors.Is(err, fs.ErrPermission) {
		return fmt.Sprintf(
			"cannot move %s: %v (the source directory is read-only; run `chmod u+w` on it and retry)",
			source, err,
		)
	}
	return fmt.Sprintf("cannot move %s: %v", source, err)
}

// StructureAfter builds the display structure for a set of completed moves.
// It is exported so history records can describe exactly what happened.
func StructureAfter(root string, mappings []Mapping) map[string][]string {
	structure := map[string][]string{}
	for _, m := range mappings {
		key := relativeKey(root, filepath.Dir(m.TargetPath))
		structure[key] = append(structure[key], filepath.Base(m.TargetPath))
	}
	sortStructure(structure)
	return structure
}

func samePath(a, b string) bool {
	absA, errA := filepath.Abs(a)
	absB, errB := filepath.Abs(b)
	if errA != nil || errB != nil {
		return filepath.Clean(a) == filepath.Clean(b)
	}
	return filepath.Clean(absA) == filepath.Clean(absB)
}

// relativeKey converts an absolute directory into a display key of the form
// "<root-name>/<relative-path>" so before and after trees line up.
func relativeKey(root, dir string) string {
	base := filepath.Base(root)
	rel, err := filepath.Rel(root, dir)
	if err != nil || rel == "." || rel == "" {
		return base
	}
	return base + "/" + filepath.ToSlash(rel)
}

func sortStructure(structure map[string][]string) {
	for key := range structure {
		sort.Strings(structure[key])
	}
}
