package main

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/spf13/cobra"

	"github.com/kiranojhanp/neatfolder/internal/organize"
	"github.com/kiranojhanp/neatfolder/internal/store"
	"github.com/kiranojhanp/neatfolder/internal/tree"
	"github.com/kiranojhanp/neatfolder/internal/ui"
	"github.com/kiranojhanp/neatfolder/internal/units"
)

// maxTreeLines bounds a preview tree so a directory with thousands of files
// does not flood the terminal.
const maxTreeLines = 40

// runOrganize previews the operation, then applies it after confirmation.
func (a *app) runOrganize(_ *cobra.Command, args []string) error {
	directory := "."
	if len(args) == 1 {
		directory = args[0]
	}

	method, err := validMethod(a.v.GetString("method"))
	if err != nil {
		return usageErrorf("%v", err)
	}

	minSize, err := units.ParseSize(a.v.GetString("min-size"))
	if err != nil {
		return usageErrorf("--min-size: %v", err)
	}
	maxSize, err := units.ParseSize(a.v.GetString("max-size"))
	if err != nil {
		return usageErrorf("--max-size: %v", err)
	}
	if minSize > maxSize {
		return usageErrorf("--min-size (%d bytes) cannot be greater than --max-size (%d bytes)", minSize, maxSize)
	}

	maxDepth := a.v.GetInt("max-depth")
	if maxDepth < 0 {
		return usageErrorf("--max-depth must be zero or greater")
	}

	quiet := a.v.GetBool("quiet")
	jsonMode := a.wantJSON()
	planMode := a.v.GetString("output") == "plan"
	// The plan is self-contained, so the summary would only repeat it.
	verbose := a.v.GetBool("verbose") && !quiet && !planMode

	opts := organize.Options{
		Method:         method,
		Recursive:      a.v.GetBool("recursive"),
		MaxDepth:       maxDepth,
		MinSize:        minSize,
		MaxSize:        maxSize,
		IgnoreDotfiles: a.v.GetBool("ignore-dotfiles") && !a.v.GetBool("include-dotfiles"),
		DryRun:         true,
	}

	preview, err := organize.Run(a.ctx, directory, opts)
	if err != nil {
		return err
	}

	theme := a.theme()
	empty := len(preview.Mappings) == 0 && len(preview.Stats.Skipped) == 0

	// Human-readable preview. JSON writes nothing here so stdout stays a single
	// clean document.
	if !quiet {
		switch {
		case planMode:
			a.writePlan(theme, preview, "PLAN")
		case jsonMode:
			// no human output
		case empty:
			fmt.Fprintln(a.out, "📋 Previewing organization...")
			fmt.Fprintln(a.out)
			fmt.Fprintf(a.out, "%s\n", theme.Warning(fmt.Sprintf("⚠️  No files found to organize in %s", directory)))
			return nil
		default:
			fmt.Fprintln(a.out, "📋 Previewing organization...")
			fmt.Fprintln(a.out)
			a.printPreview(theme, preview, a.v.GetBool("dry-run"))
		}
	}

	if a.v.GetBool("dry-run") {
		if jsonMode {
			return a.writeJSON(resultView(preview, false, 0))
		}
		a.reportErrors(theme, preview.Stats.Errors, verbose, jsonMode)
		ui.WriteSummary(a.out, preview.Stats, preview.Duration, verbose)
		return nil
	}

	proceed, err := a.requireConfirmation("Do you want to proceed with moving the files as shown above?")
	if err != nil {
		return err
	}
	if !proceed {
		if jsonMode {
			return a.writeJSON(resultView(preview, false, 0))
		}
		if !quiet {
			fmt.Fprintf(a.out, "%s\n", theme.Error("❌ Operation cancelled. No files were moved."))
		}
		return nil
	}

	opts.DryRun = false
	progress := ui.NewProgress(a.errOut, verbose && a.interactive)
	progress.Start(fmt.Sprintf("🚀 Organizing %d files", len(preview.Mappings)))
	// Apply the exact plan the user approved rather than scanning again, so a
	// file that appears while the prompt is open is not swept up as a surprise.
	result, err := organize.Apply(a.ctx, preview, opts)
	progress.Stop()

	// Record whatever actually moved, even when the run was interrupted, so a
	// partial operation can still be undone. Diagnostics go to stderr so they
	// never corrupt JSON on stdout.
	var operationID int64
	if len(result.Applied) > 0 {
		operationID = a.recordOperation(theme, result)
	}

	if err != nil {
		if errors.Is(err, context.Canceled) {
			fmt.Fprintf(a.errOut, "%s\n", theme.Warning(fmt.Sprintf(
				"⚠️  Interrupted after moving %d of %d files. Run 'neatfolder undo' to restore them.",
				len(result.Applied), len(result.Mappings),
			)))
		}
		if jsonMode && len(result.Applied) > 0 {
			if writeErr := a.writeJSON(resultView(result, true, operationID)); writeErr != nil {
				return writeErr
			}
		}
		return err
	}

	if jsonMode {
		if writeErr := a.writeJSON(resultView(result, true, operationID)); writeErr != nil {
			return writeErr
		}
	} else {
		a.reportErrors(theme, result.Stats.Errors, verbose, jsonMode)
		ui.WriteSummary(a.out, result.Stats, result.Duration, verbose)
		fmt.Fprintf(a.out, "%s\n", theme.Success(fmt.Sprintf(
			"✅ Organization complete: %s files processed.",
			theme.Bold(strconv.Itoa(result.Stats.FilesProcessed)),
		)))
	}

	// A run where some files could not be moved is not a success for a script.
	if len(result.Stats.Errors) > 0 {
		return &exitError{
			code:    1,
			message: fmt.Sprintf("%d file(s) could not be moved", len(result.Stats.Errors)),
		}
	}
	return nil
}

// reportErrors writes diagnostics to stderr whenever the summary will not show
// them, so --quiet and --output plan never hide a failure.
func (a *app) reportErrors(theme *ui.Theme, problems []string, verbose, jsonMode bool) {
	if len(problems) == 0 || jsonMode || verbose {
		return
	}
	fmt.Fprintf(a.errOut, "%s\n", theme.Error(fmt.Sprintf("❌ %d problem(s):", len(problems))))
	for _, problem := range problems {
		fmt.Fprintf(a.errOut, "   %s\n", problem)
	}
}

// recordOperation writes the run to the history database and returns the
// operation id (0 if it could not be stored). A failure here is reported but
// does not undo the file moves, which already succeeded.
func (a *app) recordOperation(theme *ui.Theme, result organize.Result) int64 {
	database, err := a.openStore()
	if err != nil {
		fmt.Fprintf(a.errOut, "%s\n", theme.Warning(fmt.Sprintf("⚠️  History not recorded: %v", err)))
		return 0
	}
	defer database.Close()

	id, err := database.Log(store.RecordFromResult(result))
	if err != nil {
		fmt.Fprintf(a.errOut, "%s\n", theme.Warning(fmt.Sprintf("⚠️  History not recorded: %v", err)))
		return 0
	}

	if !a.wantJSON() {
		fmt.Fprintf(a.out, "%s\n", theme.Info(fmt.Sprintf(
			"📝 Operation logged with ID: %s", theme.Bold(strconv.FormatInt(id, 10)),
		)))
	}
	return id
}

func (a *app) printPreview(theme *ui.Theme, result organize.Result, dryRun bool) {
	fmt.Fprintln(a.out, theme.Bold(theme.Info("Before:")))
	a.writeTree(theme, result.Before)

	fmt.Fprintln(a.out)
	label := "After:"
	if dryRun {
		label = "After (dry run):"
	}
	fmt.Fprintln(a.out, theme.Bold(theme.Warning(label)))
	a.writeTree(theme, result.After)
	fmt.Fprintln(a.out)
}

func (a *app) writeTree(theme *ui.Theme, structure map[string][]string) {
	rendered := strings.TrimSuffix(tree.Render(structure, tree.Options{
		Width: a.width(),
		Colorize: func(name string, isDir bool) string {
			if isDir {
				return theme.Dir(name)
			}
			return theme.File(name)
		},
	}), "\n")

	if rendered == "" {
		return
	}

	lines := strings.Split(rendered, "\n")
	if len(lines) > maxTreeLines {
		hidden := len(lines) - maxTreeLines
		lines = append(lines[:maxTreeLines], theme.Dim(fmt.Sprintf("… and %d more entries", hidden)))
	}
	for _, line := range lines {
		fmt.Fprintln(a.out, line)
	}
}

// writePlan prints one line per decision: move, rename (a collision was
// resolved) or skip. It is the precise, diffable alternative to the tree view.
func (a *app) writePlan(theme *ui.Theme, result organize.Result, header string) {
	fmt.Fprintf(a.out, "%s %s\n", header, theme.Dim(result.Root))

	moves := 0
	for _, mapping := range result.Mappings {
		source := filepath.Base(mapping.SourcePath)
		target := filepath.Base(mapping.TargetPath)
		relative, err := filepath.Rel(result.Root, mapping.TargetPath)
		if err != nil {
			relative = mapping.TargetPath
		}

		tag := "move"
		if source != target {
			tag = "rename"
		}
		fmt.Fprintf(a.out, "  %-6s %s -> %s\n", tag, source, filepath.ToSlash(relative))
		moves++
	}

	for _, skipped := range result.Stats.Skipped {
		fmt.Fprintf(a.out, "  %-6s %s\n", "skip", skipped)
	}
	for _, failed := range result.Stats.Errors {
		fmt.Fprintf(a.out, "  %-6s %s\n", "error", failed)
	}

	fmt.Fprintf(a.out, "%d files: %d to move, %d skipped, %d errors\n",
		moves+len(result.Stats.Skipped)+len(result.Stats.Errors),
		moves, len(result.Stats.Skipped), len(result.Stats.Errors))
}

type previewStatsView struct {
	FilesProcessed int      `json:"filesProcessed"`
	BytesMoved     int64    `json:"bytesMoved"`
	DurationSecs   float64  `json:"durationSeconds"`
	Errors         []string `json:"errors"`
	Skipped        []string `json:"skipped"`
	Created        []string `json:"created"`
}

type previewJSON struct {
	Applied     bool                `json:"applied"`
	OperationID int64               `json:"operationId,omitempty"`
	Before      map[string][]string `json:"before"`
	After       map[string][]string `json:"after"`
	Mappings    []mappingJSON       `json:"mappings"`
	Stats       previewStatsView    `json:"stats"`
}

type mappingJSON struct {
	Source string `json:"source"`
	Target string `json:"target"`
	Size   int64  `json:"size"`
}

// resultView describes a run. applied selects the moves that really happened;
// otherwise the planned moves are reported.
func resultView(result organize.Result, applied bool, operationID int64) previewJSON {
	mappings := result.Mappings
	if applied {
		mappings = result.Applied
	}

	views := make([]mappingJSON, 0, len(mappings))
	for _, mapping := range mappings {
		views = append(views, mappingJSON{
			Source: mapping.SourcePath,
			Target: mapping.TargetPath,
			Size:   mapping.Size,
		})
	}

	errorsList := result.Stats.Errors
	if errorsList == nil {
		errorsList = []string{}
	}
	skipped := result.Stats.Skipped
	if skipped == nil {
		skipped = []string{}
	}
	created := result.Stats.Created
	if created == nil {
		created = []string{}
	}

	return previewJSON{
		Applied:     applied,
		OperationID: operationID,
		Before:      result.Before,
		After:       organize.StructureAfter(result.Root, mappings),
		Mappings:    views,
		Stats: previewStatsView{
			FilesProcessed: result.Stats.FilesProcessed,
			BytesMoved:     result.Stats.BytesMoved,
			DurationSecs:   result.Duration.Seconds(),
			Errors:         errorsList,
			Skipped:        skipped,
			Created:        created,
		},
	}
}
