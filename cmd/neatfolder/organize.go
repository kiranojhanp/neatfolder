package main

import (
	"context"
	"errors"
	"fmt"
	"strconv"

	"github.com/spf13/cobra"

	"github.com/kiranojhanp/neatfolder/internal/organize"
	"github.com/kiranojhanp/neatfolder/internal/store"
	"github.com/kiranojhanp/neatfolder/internal/tree"
	"github.com/kiranojhanp/neatfolder/internal/ui"
	"github.com/kiranojhanp/neatfolder/internal/units"
)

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

	verbose := a.v.GetBool("verbose") && !a.v.GetBool("quiet")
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

	if a.wantJSON() {
		return a.writeJSON(previewView(preview))
	}

	fmt.Fprintln(a.out, "📋 Previewing organization...")
	fmt.Fprintln(a.out)

	if len(preview.Mappings) == 0 && len(preview.Stats.Skipped) == 0 {
		fmt.Fprintf(a.out, "%s\n", theme.Warning(fmt.Sprintf("⚠️  No files found to organize in %s", directory)))
		return nil
	}

	a.printPreview(theme, preview)

	if a.v.GetBool("dry-run") {
		ui.WriteSummary(a.out, preview.Stats, preview.Duration, verbose)
		return nil
	}

	proceed, err := a.requireConfirmation("Do you want to proceed with moving the files as shown above?")
	if err != nil {
		return err
	}
	if !proceed {
		fmt.Fprintf(a.out, "%s\n", theme.Error("❌ Operation cancelled. No files were moved."))
		return nil
	}

	opts.DryRun = false
	progress := ui.NewProgress(a.errOut, verbose && a.interactive)
	progress.Start(fmt.Sprintf("🚀 Organizing %d files", len(preview.Mappings)))
	result, err := organize.Run(a.ctx, directory, opts)
	progress.Stop()

	// Record whatever actually moved, even when the run was interrupted, so a
	// partial operation can still be undone.
	if len(result.Applied) > 0 {
		a.recordOperation(theme, result)
	}

	if err != nil {
		if errors.Is(err, context.Canceled) {
			fmt.Fprintf(a.out, "%s\n", theme.Warning(fmt.Sprintf(
				"⚠️  Interrupted after moving %d of %d files. Run 'neatfolder undo' to restore them.",
				len(result.Applied), len(result.Mappings),
			)))
		}
		return err
	}

	ui.WriteSummary(a.out, result.Stats, result.Duration, verbose)
	fmt.Fprintf(a.out, "%s\n", theme.Success(fmt.Sprintf(
		"✅ Organization complete: %s files processed.",
		theme.Bold(strconv.Itoa(result.Stats.FilesProcessed)),
	)))
	return nil
}

// recordOperation writes the run to the history database. A failure here is
// reported but does not undo the file moves, which already succeeded.
func (a *app) recordOperation(theme *ui.Theme, result organize.Result) {
	database, err := a.openStore()
	if err != nil {
		fmt.Fprintf(a.errOut, "%s\n", theme.Warning(fmt.Sprintf("⚠️  History not recorded: %v", err)))
		return
	}
	defer database.Close()

	id, err := database.Log(store.RecordFromResult(result))
	if err != nil {
		fmt.Fprintf(a.errOut, "%s\n", theme.Warning(fmt.Sprintf("⚠️  History not recorded: %v", err)))
		return
	}
	fmt.Fprintf(a.out, "%s\n", theme.Info(fmt.Sprintf(
		"📝 Operation logged with ID: %s", theme.Bold(strconv.FormatInt(id, 10)),
	)))
}

func (a *app) printPreview(theme *ui.Theme, result organize.Result) {
	fmt.Fprintln(a.out, theme.Bold(theme.Info("Before:")))
	a.writeTree(theme, result.Before)

	fmt.Fprintln(a.out)
	fmt.Fprintln(a.out, theme.Bold(theme.Warning("After (dry run):")))
	a.writeTree(theme, result.After)
	fmt.Fprintln(a.out)
}

func (a *app) writeTree(theme *ui.Theme, structure map[string][]string) {
	fmt.Fprint(a.out, tree.Render(structure, tree.Options{
		Width: a.width(),
		Colorize: func(name string, isDir bool) string {
			if isDir {
				return theme.Dir(name)
			}
			return theme.File(name)
		},
	}))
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
	Before   map[string][]string `json:"before"`
	After    map[string][]string `json:"after"`
	Mappings []mappingJSON       `json:"mappings"`
	Stats    previewStatsView    `json:"stats"`
}

type mappingJSON struct {
	Source string `json:"source"`
	Target string `json:"target"`
	Size   int64  `json:"size"`
}

func previewView(result organize.Result) previewJSON {
	mappings := make([]mappingJSON, 0, len(result.Mappings))
	for _, mapping := range result.Mappings {
		mappings = append(mappings, mappingJSON{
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
		Before:   result.Before,
		After:    result.After,
		Mappings: mappings,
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
