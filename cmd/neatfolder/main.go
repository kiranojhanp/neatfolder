// Command neatfolder organizes files into subfolders by type, name, date or
// size, with full undo support.
package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/signal"
	"syscall"
)

func main() {
	os.Exit(Execute())
}

// Execute runs the CLI and returns the process exit code: 0 on success, 2 for
// usage errors, 1 for runtime failures and 130 when interrupted.
func Execute() int {
	application := newApp(os.Stdout, os.Stderr)

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	application.ctx = ctx

	root := application.rootCmd()
	if err := root.Execute(); err != nil {
		theme := application.theme()

		if errors.Is(err, context.Canceled) {
			fmt.Fprintln(os.Stderr, theme.Warning("cancelled"))
			return 130
		}

		var exit *exitError
		if errors.As(err, &exit) {
			fmt.Fprintln(os.Stderr, theme.Error("error: "+exit.message))
			return exit.code
		}

		fmt.Fprintln(os.Stderr, theme.Error("error: "+err.Error()))
		return 1
	}

	return 0
}
