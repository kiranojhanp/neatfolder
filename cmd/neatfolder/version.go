package main

import (
	"fmt"
	"runtime"
	"runtime/debug"

	"github.com/spf13/cobra"
)

// Set at build time with -ldflags. "go install module@version" does not apply
// ldflags, so the build info embedded by the Go toolchain is used as a fallback.
var (
	version = "dev"
	commit  = "unknown"
	date    = "unknown"
)

// pickVersion prefers the linker-injected value and falls back to the module
// version embedded in the binary.
func pickVersion(ldflagsVersion, buildVersion string) string {
	if ldflagsVersion != "" && ldflagsVersion != "dev" {
		return ldflagsVersion
	}
	if buildVersion != "" && buildVersion != "(devel)" {
		return buildVersion
	}
	return ldflagsVersion
}

func effectiveVersion() string {
	buildVersion := ""
	if info, ok := debug.ReadBuildInfo(); ok {
		buildVersion = info.Main.Version
	}
	return pickVersion(version, buildVersion)
}

func effectiveCommit() string {
	if commit != "" && commit != "unknown" {
		return commit
	}
	if info, ok := debug.ReadBuildInfo(); ok {
		for _, setting := range info.Settings {
			if setting.Key == "vcs.revision" && len(setting.Value) >= 7 {
				return setting.Value[:7]
			}
		}
	}
	return commit
}

func (a *app) versionCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "version",
		Short: "Print version information",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			effective := effectiveVersion()
			revision := effectiveCommit()

			if a.wantJSON() {
				return a.writeJSON(map[string]string{
					"version": effective,
					"commit":  revision,
					"built":   date,
					"go":      runtime.Version(),
				})
			}
			fmt.Fprintf(a.out, "neatfolder %s (commit: %s, built: %s)\n", effective, revision, date)
			fmt.Fprintf(a.out, "go: %s\n", runtime.Version())
			return nil
		},
	}
}

func (a *app) completionCmd(root *cobra.Command) *cobra.Command {
	return &cobra.Command{
		Use:       "completion [bash|zsh|fish|powershell]",
		Short:     "Generate a shell completion script",
		Args:      cobra.ExactValidArgs(1),
		ValidArgs: []string{"bash", "zsh", "fish", "powershell"},
		RunE: func(cmd *cobra.Command, args []string) error {
			switch args[0] {
			case "bash":
				return root.GenBashCompletionV2(a.out, true)
			case "zsh":
				return root.GenZshCompletion(a.out)
			case "fish":
				return root.GenFishCompletion(a.out, true)
			case "powershell":
				return root.GenPowerShellCompletionWithDesc(a.out)
			default:
				return usageErrorf("unsupported shell %q", args[0])
			}
		},
	}
}
