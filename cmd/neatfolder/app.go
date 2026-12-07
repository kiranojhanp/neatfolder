package main

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/spf13/cobra"
	"github.com/spf13/viper"

	"github.com/kiranojhanp/neatfolder/internal/plan"
	"github.com/kiranojhanp/neatfolder/internal/store"
	"github.com/kiranojhanp/neatfolder/internal/ui"
)

// exitError carries a specific process exit code.
type exitError struct {
	code    int
	message string
}

func (e *exitError) Error() string { return e.message }

// asExitError reports whether err is (or wraps) an exitError.
func asExitError(err error, target **exitError) bool { return errors.As(err, target) }

func usageErrorf(format string, args ...any) error {
	return &exitError{code: 2, message: fmt.Sprintf(format, args...)}
}

// app holds everything a command needs. Commands never touch os.Stdout
// directly so tests can capture output.
type app struct {
	out    io.Writer
	errOut io.Writer
	stdin  io.Reader

	interactive bool
	noColor     bool

	v   *viper.Viper
	ctx context.Context
}

func newApp(out, errOut io.Writer) *app {
	return &app{
		out:         out,
		errOut:      errOut,
		stdin:       os.Stdin,
		interactive: isInteractive(os.Stdin, os.Stdout),
		v:           viper.New(),
		ctx:         context.Background(),
	}
}

func isTerminalFile(file *os.File) bool {
	info, err := file.Stat()
	if err != nil {
		return false
	}
	return info.Mode()&os.ModeCharDevice != 0
}

func isInteractive(stdin io.Reader, stdout io.Writer) bool {
	in, inOK := stdin.(*os.File)
	out, outOK := stdout.(*os.File)
	return inOK && outOK && isTerminalFile(in) && isTerminalFile(out)
}

func (a *app) theme() *ui.Theme {
	return ui.NewTheme(a.noColor || ui.ColorDisabled())
}

func (a *app) rootCmd() *cobra.Command {
	root := &cobra.Command{
		Use:   "neatfolder [directory]",
		Short: "Organize files into folders by type, name, date or size",
		Long: `NeatFolder sorts the files in a directory into subfolders.

It previews every change first. Files are only moved when you confirm at the
prompt or pass --yes, and every operation is recorded so it can be undone.`,
		Example: `  neatfolder ~/Downloads                  # preview, then confirm
  neatfolder ~/Downloads --yes            # organize without prompting
  neatfolder . --dry-run                  # preview only
  neatfolder . --method date --max-depth 2
  neatfolder history                      # recent operations
  neatfolder undo                         # restore the last operation`,
		Args: func(cmd *cobra.Command, args []string) error {
			if len(args) > 1 {
				return usageErrorf("expected at most one directory, got %d", len(args))
			}
			return nil
		},
		SilenceUsage:      true,
		SilenceErrors:     true,
		PersistentPreRunE: a.initConfig,
		RunE:              a.runOrganize,
	}

	root.SetFlagErrorFunc(func(cmd *cobra.Command, err error) error {
		return &exitError{code: 2, message: err.Error()}
	})

	flags := root.Flags()
	flags.StringP("method", "m", "extension", "grouping method: extension|name|date|size")
	flags.BoolP("recursive", "r", true, "include files in subdirectories")
	flags.IntP("max-depth", "d", 5, "maximum directory depth to scan (0 for unlimited)")
	flags.String("min-size", "0", "skip files smaller than this (e.g. 1KB, 1MB)")
	flags.String("max-size", "Infinity", "skip files larger than this (e.g. 100MB, 1GB)")
	flags.Bool("ignore-dotfiles", true, "skip files and directories starting with a dot")
	flags.Bool("include-dotfiles", false, "include hidden files (overrides --ignore-dotfiles)")
	flags.Bool("dry-run", false, "preview changes without moving files")
	flags.BoolP("yes", "y", false, "skip the confirmation prompt")
	flags.Bool("no-dry-run", false, "deprecated alias for --yes")
	flags.BoolP("verbose", "v", true, "show the summary after the run")
	flags.BoolP("quiet", "q", false, "suppress the summary and progress output")

	persistent := root.PersistentFlags()
	persistent.String("db", "", "history database path (default: user config directory)")
	persistent.String("config", "", "config file (default: <config-dir>/neatfolder/config.yaml)")
	persistent.String("output", "text", "output format: text|plan|json")
	persistent.Bool("no-color", false, "disable colour output")

	root.AddCommand(
		a.undoCmd(),
		a.redoCmd(),
		a.historyCmd(),
		a.statsCmd(),
		a.structureCmd(),
		a.exportCmd(),
		a.clearCmd(),
		a.versionCmd(),
		a.completionCmd(root),
	)

	return root
}

// initConfig layers defaults, config file, environment and flags.
func (a *app) initConfig(cmd *cobra.Command, _ []string) error {
	v := a.v

	v.SetEnvPrefix("NEATFOLDER")
	v.SetEnvKeyReplacer(strings.NewReplacer("-", "_"))
	v.AutomaticEnv()

	if configFile, _ := cmd.Flags().GetString("config"); configFile != "" {
		v.SetConfigFile(configFile)
	} else {
		if dir, err := os.UserConfigDir(); err == nil {
			v.AddConfigPath(filepath.Join(dir, "neatfolder"))
		}
		v.AddConfigPath(".")
		v.SetConfigName("config")
		v.SetConfigType("yaml")
	}

	if err := v.ReadInConfig(); err != nil {
		var notFound viper.ConfigFileNotFoundError
		if !errors.As(err, &notFound) {
			return fmt.Errorf("reading config: %w", err)
		}
	}

	// Binding every flag means config files and NEATFOLDER_* variables work for
	// the whole command tree.
	if err := v.BindPFlags(cmd.Flags()); err != nil {
		return fmt.Errorf("binding flags: %w", err)
	}

	switch format := v.GetString("output"); format {
	case "text", "plan", "json":
	default:
		return usageErrorf("invalid --output %q: use text, plan or json", format)
	}

	a.noColor = v.GetBool("no-color") || ui.ColorDisabled()
	return nil
}

func (a *app) openStore() (*store.Store, error) {
	path := a.v.GetString("db")
	if path == "" {
		path = defaultDBPath()
	}
	database, err := store.Open(path)
	if err != nil {
		return nil, fmt.Errorf("opening history database: %w", err)
	}
	return database, nil
}

func defaultDBPath() string {
	if dir, err := os.UserConfigDir(); err == nil {
		return filepath.Join(dir, "neatfolder", "history.db")
	}
	return filepath.Join(os.TempDir(), "neatfolder", "history.db")
}

func (a *app) writeJSON(value any) error {
	encoder := json.NewEncoder(a.out)
	encoder.SetIndent("", "  ")
	return encoder.Encode(value)
}

func (a *app) wantJSON() bool { return a.v.GetString("output") == "json" }

func (a *app) confirm(question string) (bool, error) {
	fmt.Fprintf(a.out, "%s (y/N): ", question)

	reader := bufio.NewReader(a.stdin)
	line, err := reader.ReadString('\n')
	if err != nil && line == "" {
		if errors.Is(err, io.EOF) {
			return false, nil
		}
		return false, err
	}

	answer := strings.ToLower(strings.TrimSpace(line))
	return answer == "y" || answer == "yes", nil
}

// requireConfirmation returns nil when the user agreed or passed --yes.
func (a *app) requireConfirmation(question string) (bool, error) {
	if a.v.GetBool("yes") || a.v.GetBool("no-dry-run") {
		return true, nil
	}
	if !a.interactive {
		return false, usageErrorf("refusing to continue in a non-interactive session; pass --yes to confirm")
	}
	return a.confirm(question)
}

func (a *app) width() int {
	if columns, err := strconv.Atoi(os.Getenv("COLUMNS")); err == nil && columns > 20 {
		return columns
	}
	return 100
}

func validMethod(value string) (plan.Method, error) {
	return plan.ParseMethod(value)
}
