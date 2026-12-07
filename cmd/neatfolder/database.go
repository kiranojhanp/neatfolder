package main

import (
	"fmt"
	"sort"
	"strconv"
	"time"

	"github.com/spf13/cobra"

	"github.com/kiranojhanp/neatfolder/internal/store"
	"github.com/kiranojhanp/neatfolder/internal/ui"
	"github.com/kiranojhanp/neatfolder/internal/units"
)

// parseOptionalID accepts an optional positive integer positional argument.
func parseOptionalID(args []string, label string) (int64, error) {
	if len(args) == 0 {
		return 0, nil
	}
	id, err := strconv.ParseInt(args[0], 10, 64)
	if err != nil || id <= 0 {
		return 0, usageErrorf("invalid %s %q: expected a positive integer", label, args[0])
	}
	return id, nil
}

func (a *app) undoCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "undo [operation-id]",
		Short: "Undo the last organization, or a specific operation",
		Args:  cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			id, err := parseOptionalID(args, "operation id")
			if err != nil {
				return err
			}

			database, err := a.openStore()
			if err != nil {
				return err
			}
			defer database.Close()

			outcome, err := database.Undo(id)
			if err != nil {
				return err
			}

			partial := !outcome.Undone && outcome.FilesRestored > 0
			theme := a.theme()

			if a.wantJSON() {
				if err := a.writeJSON(undoJSON{
					Undone:          outcome.Undone,
					Attempted:       outcome.Attempted,
					FilesRestored:   outcome.FilesRestored,
					AlreadyRestored: outcome.AlreadyRestored,
					Failed:          outcome.Failed,
					OperationID:     outcome.OperationID,
					Reason:          outcome.Reason,
				}); err != nil {
					return err
				}
				if partial {
					return &exitError{code: 1, message: "undo incomplete"}
				}
				return nil
			}

			if partial {
				fmt.Fprintf(a.out, "%s\n", theme.Error("❌ Undo incomplete: "+outcome.Reason))
				for _, failure := range outcome.Failed {
					fmt.Fprintf(a.out, "   %s\n", failure)
				}
				fmt.Fprintln(a.out, "   The operation is still recorded: fix the problem, then run undo again.")
				return &exitError{code: 1, message: "undo incomplete"}
			}
			if !outcome.Undone {
				fmt.Fprintf(a.out, "%s\n", theme.Warning("⚠️  "+outcome.Reason))
				return nil
			}
			summary := fmt.Sprintf("✅ Undo completed: %s files restored",
				theme.Bold(strconv.Itoa(outcome.FilesRestored)))
			if outcome.AlreadyRestored > 0 {
				summary += fmt.Sprintf(" (%d already in place)", outcome.AlreadyRestored)
			}
			fmt.Fprintf(a.out, "%s\n", theme.Success(summary))
			fmt.Fprintf(a.out, "%s\n", theme.Info(fmt.Sprintf(
				"📝 Undo logged with ID: %s", theme.Bold(strconv.FormatInt(outcome.OperationID, 10)),
			)))
			return nil
		},
	}
}

func (a *app) redoCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "redo [undo-id]",
		Short: "Redo an operation that was previously undone",
		Args:  cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			id, err := parseOptionalID(args, "undo id")
			if err != nil {
				return err
			}

			database, err := a.openStore()
			if err != nil {
				return err
			}
			defer database.Close()

			outcome, err := database.Redo(id)
			if err != nil {
				return err
			}

			partial := !outcome.Redone && outcome.FilesMoved > 0
			theme := a.theme()

			if a.wantJSON() {
				if err := a.writeJSON(redoJSON{
					Redone:       outcome.Redone,
					Attempted:    outcome.Attempted,
					FilesMoved:   outcome.FilesMoved,
					AlreadyMoved: outcome.AlreadyMoved,
					Failed:       outcome.Failed,
					OperationID:  outcome.OperationID,
					Reason:       outcome.Reason,
				}); err != nil {
					return err
				}
				if partial {
					return &exitError{code: 1, message: "redo incomplete"}
				}
				return nil
			}

			if partial {
				fmt.Fprintf(a.out, "%s\n", theme.Error("❌ Redo incomplete: "+outcome.Reason))
				for _, failure := range outcome.Failed {
					fmt.Fprintf(a.out, "   %s\n", failure)
				}
				fmt.Fprintln(a.out, "   The undo is still recorded: fix the problem, then run redo again.")
				return &exitError{code: 1, message: "redo incomplete"}
			}
			if !outcome.Redone {
				fmt.Fprintf(a.out, "%s\n", theme.Warning("⚠️  "+outcome.Reason))
				return nil
			}
			summary := fmt.Sprintf("✅ Redo completed: %s files moved",
				theme.Bold(strconv.Itoa(outcome.FilesMoved)))
			if outcome.AlreadyMoved > 0 {
				summary += fmt.Sprintf(" (%d already in place)", outcome.AlreadyMoved)
			}
			fmt.Fprintf(a.out, "%s\n", theme.Success(summary))
			fmt.Fprintf(a.out, "%s\n", theme.Info(fmt.Sprintf(
				"📝 Redo logged with ID: %s", theme.Bold(strconv.FormatInt(outcome.OperationID, 10)),
			)))
			return nil
		},
	}
}

func (a *app) historyCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "history",
		Short: "Show past organization operations",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			database, err := a.openStore()
			if err != nil {
				return err
			}
			defer database.Close()

			records, err := database.History(a.v.GetInt("limit"), a.v.GetString("directory"))
			if err != nil {
				return err
			}

			if a.wantJSON() {
				views := make([]historyJSON, 0, len(records))
				for _, record := range records {
					views = append(views, historyView(record))
				}
				return a.writeJSON(views)
			}

			theme := a.theme()
			if len(records) == 0 {
				fmt.Fprintf(a.out, "%s\n", theme.Warning("⚠️  No operations found in history"))
				return nil
			}

			fmt.Fprintln(a.out, theme.Bold(theme.Info("📋 Organization History:")))
			fmt.Fprintln(a.out)

			for i, record := range records {
				label := theme.Success("ORGANIZE")
				icon := "📁"
				if record.IsReversed {
					label = theme.Warning("UNDO")
					icon = "↶"
				}

				stamp := record.Timestamp.Local().Format(time.DateTime)
				fmt.Fprintf(a.out, "%s [%d] %s - %s\n", icon, record.ID, label, stamp)
				fmt.Fprintf(a.out, "   Directory: %s\n", record.Directory)
				fmt.Fprintf(a.out, "   Method: %s\n", record.Method)
				fmt.Fprintf(a.out, "   Files: %d, Size: %s\n", record.FilesProcessed, units.FormatSize(record.BytesMoved))
				fmt.Fprintf(a.out, "   Duration: %.2fs\n", record.Duration)
				if record.OriginalOperationID != nil {
					fmt.Fprintf(a.out, "   Original operation: %d\n", *record.OriginalOperationID)
				}
				if i < len(records)-1 {
					fmt.Fprintln(a.out)
				}
			}
			return nil
		},
	}

	cmd.Flags().Int("limit", 10, "maximum number of records to show")
	cmd.Flags().String("directory", "", "only show operations for this directory")
	return cmd
}

func (a *app) statsCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "stats",
		Short: "Show database statistics",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			database, err := a.openStore()
			if err != nil {
				return err
			}
			defer database.Close()

			stats, err := database.Stats()
			if err != nil {
				return err
			}

			if a.wantJSON() {
				view := statsJSON{
					TotalOperations:     stats.TotalOperations,
					TotalFilesProcessed: stats.TotalFilesProcessed,
					TotalBytesProcessed: stats.TotalBytesProcessed,
					AvailableUndos:      stats.AvailableUndos,
					AvailableRedos:      stats.AvailableRedos,
				}
				if stats.LastOperation != nil {
					view.LastOperation = stats.LastOperation.Format(time.RFC3339)
				}
				return a.writeJSON(view)
			}

			theme := a.theme()
			fmt.Fprintln(a.out, theme.Bold(theme.Info("📊 NeatFolder Database Statistics:")))
			fmt.Fprintln(a.out)
			fmt.Fprintf(a.out, "Total operations: %s\n", theme.Bold(strconv.Itoa(stats.TotalOperations)))
			fmt.Fprintf(a.out, "Total files processed: %s\n", theme.Bold(strconv.Itoa(stats.TotalFilesProcessed)))
			fmt.Fprintf(a.out, "Total data processed: %s\n", theme.Bold(units.FormatSize(stats.TotalBytesProcessed)))

			last := "Never"
			if stats.LastOperation != nil {
				last = stats.LastOperation.Local().Format(time.DateTime)
			}
			fmt.Fprintf(a.out, "Last operation: %s\n", theme.Bold(last))
			fmt.Fprintf(a.out, "Available undos: %s\n", theme.Bold(strconv.Itoa(stats.AvailableUndos)))
			fmt.Fprintf(a.out, "Available redos: %s\n", theme.Bold(strconv.Itoa(stats.AvailableRedos)))
			fmt.Fprintln(a.out)
			fmt.Fprintf(a.out, "%s\n", theme.Dim("Database location: "+database.Path()))
			return nil
		},
	}
}

func (a *app) structureCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "structure <operation-id>",
		Short: "Show the before and after folder structure of an operation",
		Args: func(cmd *cobra.Command, args []string) error {
			if len(args) != 1 {
				return usageErrorf("structure requires exactly one operation id")
			}
			return nil
		},
		RunE: func(cmd *cobra.Command, args []string) error {
			id, err := parseOptionalID(args, "operation id")
			if err != nil {
				return err
			}

			database, err := a.openStore()
			if err != nil {
				return err
			}
			defer database.Close()

			record, err := database.Get(id)
			if err != nil {
				return err
			}

			if a.wantJSON() {
				return a.writeJSON(structureJSON{
					ID:     record.ID,
					Before: record.Before,
					After:  record.After,
				})
			}

			theme := a.theme()
			fmt.Fprintln(a.out, theme.Bold(theme.Info(fmt.Sprintf("📊 Structure Comparison for Operation %d:", id))))
			fmt.Fprintln(a.out)
			fmt.Fprintln(a.out, theme.Bold(theme.Warning("BEFORE:")))
			a.displayStructure(theme, record.Before)
			fmt.Fprintln(a.out)
			fmt.Fprintln(a.out, theme.Bold(theme.Success("AFTER:")))
			a.displayStructure(theme, record.After)
			return nil
		},
	}
}

func (a *app) displayStructure(theme *ui.Theme, structure map[string][]string) {
	directories := make([]string, 0, len(structure))
	for directory := range structure {
		directories = append(directories, directory)
	}
	sort.Strings(directories)

	if len(directories) == 0 {
		fmt.Fprintln(a.out, theme.Dim("  (empty)"))
		return
	}

	for i, directory := range directories {
		lastDirectory := i == len(directories)-1
		connector := "├── "
		childPrefix := "│   "
		if lastDirectory {
			connector = "└── "
			childPrefix = "    "
		}
		fmt.Fprintf(a.out, "%s%s/\n", connector, theme.Dir(directory))

		files := append([]string(nil), structure[directory]...)
		sort.Strings(files)
		for j, file := range files {
			fileConnector := "├── "
			if j == len(files)-1 {
				fileConnector = "└── "
			}
			fmt.Fprintf(a.out, "%s%s%s\n", childPrefix, fileConnector, theme.File(file))
		}
	}
}

func (a *app) exportCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "export <file>",
		Short: "Export the operation history to a JSON file",
		Args: func(cmd *cobra.Command, args []string) error {
			if len(args) != 1 {
				return usageErrorf("export requires exactly one output file")
			}
			return nil
		},
		RunE: func(cmd *cobra.Command, args []string) error {
			database, err := a.openStore()
			if err != nil {
				return err
			}
			defer database.Close()

			if err := database.Export(args[0]); err != nil {
				return err
			}
			theme := a.theme()
			fmt.Fprintf(a.out, "%s\n", theme.Success("📤 History exported to "+args[0]))
			return nil
		},
	}
}

func (a *app) clearCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "clear",
		Short: "Delete all history records",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			theme := a.theme()

			proceed, err := a.requireConfirmation("Clear all history? This cannot be undone")
			if err != nil {
				return err
			}
			if !proceed {
				fmt.Fprintln(a.out, theme.Warning("⚠️  Cancelled. History was not cleared."))
				return nil
			}

			database, err := a.openStore()
			if err != nil {
				return err
			}
			defer database.Close()

			if err := database.Clear(); err != nil {
				return err
			}
			fmt.Fprintln(a.out, theme.Success("✅ History cleared successfully"))
			return nil
		},
	}
}

type undoJSON struct {
	Undone          bool     `json:"undone"`
	Attempted       int      `json:"attempted"`
	FilesRestored   int      `json:"filesRestored"`
	AlreadyRestored int      `json:"alreadyRestored,omitempty"`
	Failed          []string `json:"failed,omitempty"`
	OperationID     int64    `json:"operationId,omitempty"`
	Reason          string   `json:"reason,omitempty"`
}

type redoJSON struct {
	Redone       bool     `json:"redone"`
	Attempted    int      `json:"attempted"`
	FilesMoved   int      `json:"filesMoved"`
	AlreadyMoved int      `json:"alreadyMoved,omitempty"`
	Failed       []string `json:"failed,omitempty"`
	OperationID  int64    `json:"operationId,omitempty"`
	Reason       string   `json:"reason,omitempty"`
}

type historyJSON struct {
	ID                  int64   `json:"id"`
	Timestamp           string  `json:"timestamp"`
	Directory           string  `json:"directory"`
	Method              string  `json:"method"`
	FilesProcessed      int     `json:"filesProcessed"`
	BytesMoved          int64   `json:"bytesMoved"`
	DurationSeconds     float64 `json:"durationSeconds"`
	IsReversed          bool    `json:"isReversed"`
	OriginalOperationID *int64  `json:"originalOperationId,omitempty"`
}

func historyView(record store.Record) historyJSON {
	return historyJSON{
		ID:                  record.ID,
		Timestamp:           record.Timestamp.UTC().Format(time.RFC3339),
		Directory:           record.Directory,
		Method:              record.Method,
		FilesProcessed:      record.FilesProcessed,
		BytesMoved:          record.BytesMoved,
		DurationSeconds:     record.Duration,
		IsReversed:          record.IsReversed,
		OriginalOperationID: record.OriginalOperationID,
	}
}

type statsJSON struct {
	TotalOperations     int    `json:"totalOperations"`
	TotalFilesProcessed int    `json:"totalFilesProcessed"`
	TotalBytesProcessed int64  `json:"totalBytesProcessed"`
	LastOperation       string `json:"lastOperation,omitempty"`
	AvailableUndos      int    `json:"availableUndos"`
	AvailableRedos      int    `json:"availableRedos"`
}

type structureJSON struct {
	ID     int64               `json:"id"`
	Before map[string][]string `json:"before"`
	After  map[string][]string `json:"after"`
}
