# NeatFolder

A fast CLI that sorts a messy directory into tidy subfolders by file type,
name, date or size — with a preview, a confirmation prompt, and full undo.

```console
$ neatfolder ~/Downloads --dry-run
📋 Previewing organization...

Before:
└── Downloads
    ├── invoice.pdf
    ├── holiday.png
    └── song.mp3

After (dry run):
└── Downloads
    ├── documents
    │   └── invoice.pdf
    ├── images
    │   └── holiday.png
    └── audio
        └── song.mp3

Organization Summary:
Files processed: 3
Total data moved: 4.2 MB
Time taken: 0.01 seconds
Directories created: 3
```

## Install

```bash
brew install kiranojhanp/tap/neatfolder
```

The formula builds from source, so no prebuilt binary or notarisation is
involved. You can also install with Go:

```bash
go install github.com/kiranojhanp/neatfolder/cmd/neatfolder@latest
```

### Upgrading from the npm package

Version 0.0.1-beta was published to npm. If you installed that, remove it first
or its binary will shadow the Homebrew one:

```bash
# run under the Node version that installed it
npm uninstall -g neatfolder
brew install kiranojhanp/tap/neatfolder
```

If you use asdf, `asdf reshim` should drop the stale shim. If it persists with
no backing binary, delete `~/.asdf/shims/neatfolder` and run `hash -r`.

Or build from source:

```bash
git clone https://github.com/kiranojhanp/neatfolder
cd neatfolder
make build          # produces bin/neatfolder
make install        # installs into $GOBIN with version metadata
```

Prebuilt archives for macOS, Linux and Windows are attached to each release.
The binary is self-contained (no runtime, no CGO) and is about 8.5 MB stripped.

## Usage

```
neatfolder [directory] [flags]
```

With no directory, the current directory is used. NeatFolder always shows a
preview first. Files are moved only after you confirm, or when you pass `--yes`.

```bash
neatfolder ~/Downloads                # preview, then confirm
neatfolder ~/Downloads --yes          # organize without prompting
neatfolder . --dry-run                # preview only, never move anything
neatfolder ~/Documents -m name        # group by first letter
neatfolder ~/Pictures -m date -d 2    # group into documents/<year>/<month>
neatfolder . --method size --min-size 1KB --max-size 100MB
```

### Grouping methods

| Method      | Target folder examples                                   |
| ----------- | -------------------------------------------------------- |
| `extension` | `images/`, `documents/`, `audio/`, `code/`, `others/`     |
| `name`      | `r/` for `Report.pdf`, `2/` for `2024.csv`                |
| `date`      | `documents/2026/12/report.pdf` (modification time)        |
| `size`      | `small/`, `medium/`, `large/`                             |

### Flags

| Flag                  | Default    | Meaning                                            |
| --------------------- | ---------- | -------------------------------------------------- |
| `-m, --method`        | `extension`| `extension`, `name`, `date` or `size`               |
| `-r, --recursive`     | `true`     | Include files in subdirectories                     |
| `-d, --max-depth`     | `5`        | Directory levels to scan; `0` means unlimited       |
| `--min-size`          | `0`        | Skip smaller files (`1KB`, `1.5MB`, `2GB`)           |
| `--max-size`          | `Infinity` | Skip larger files                                   |
| `--ignore-dotfiles`   | `true`     | Skip hidden files and directories                   |
| `--include-dotfiles`  | `false`    | Include hidden files (overrides the above)          |
| `--dry-run`           | `false`    | Preview only                                        |
| `-y, --yes`           | `false`    | Skip the confirmation prompt                        |
| `--no-dry-run`        | `false`    | Deprecated alias for `--yes`                        |
| `-v, --verbose`       | `true`     | Print the summary                                   |
| `-q, --quiet`         | `false`    | Suppress the preview, summary and spinner           |
| `--output`            | `text`     | `text`, `plan` or `json`                            |
| `--no-color`          | `false`    | Disable colour (also honours `NO_COLOR`)            |
| `--db`                | user config| History database location                           |
| `--config`            | user config| Explicit config file                                |

## Checking what it will do

`--output plan` prints one line per decision. It is the lowest-noise way to
review a run, and the line format is stable enough to diff:

```console
$ neatfolder ~/Downloads --recursive --dry-run --output plan
PLAN /Users/you/Downloads
  move   invoice.pdf -> documents/invoice.pdf
  rename dup.txt -> documents/dup (1).txt
  move   photo.png -> images/photo.png
  skip   /Users/you/Downloads/.DS_Store (dotfile)
5 files: 4 to move, 1 skipped, 0 errors
```

`move` goes where you expect. `rename` means two files shared a name and the
second was given a numeric suffix instead of overwriting the first. `skip`
always carries a reason.

The plan you approve is the plan that executes. The apply phase does not
re-scan, so files that appear while the confirmation prompt is open are left
alone rather than moved as a surprise.

To verify mechanically, ask for JSON, apply, then compare:

```bash
neatfolder ~/Downloads --dry-run --output json > plan.json
neatfolder ~/Downloads --yes --quiet
jq -r '.mappings[] | "\(.source)\t\(.target)"' plan.json |
  while IFS=$'\t' read -r src dst; do
    if [ -e "$dst" ] && { [ ! -e "$src" ] || [ "$src" = "$dst" ]; }; then
      continue
    fi
    echo "MISMATCH: $src"
  done
```

A real run reports `"applied": true`, the moves that actually happened, and the
operation id for `undo`.

## History, undo and redo

Every applied run is recorded in SQLite. The database lives in your user config
directory (`~/Library/Application Support/neatfolder/` on macOS,
`~/.config/neatfolder/` on Linux) and can be overridden with `--db`.

```bash
neatfolder history                  # recent operations
neatfolder stats                    # totals, last run, undo/redo availability
neatfolder structure 3              # before/after tree of operation 3
neatfolder undo                     # restore the most recent operation
neatfolder undo 3                   # restore a specific operation
neatfolder redo                     # re-apply the most recently undone operation
neatfolder export backup.json       # write the whole history as JSON
neatfolder clear                    # delete history (asks first)
```

Databases created by the previous TypeScript version use the same schema and
remain readable.

## Safety

- **Preview first.** Nothing moves without confirmation or `--yes`. In a
  non-interactive session without `--yes`, NeatFolder refuses to move files and
  exits with a usage error.
- **Never overwrites.** If two files share a name, the second becomes
  `name (1).ext`. Original contents are always preserved.
- **Re-running is safe.** Files already in their target folder are skipped, so a
  second run reports zero moves instead of erroring.
- **Hidden files are ignored by default**, so running in a repository does not
  drag `.git` into `others/`. Use `--include-dotfiles` to opt in.
- **Undo is real.** Moves are recorded individually, so `undo` puts every file
  back where it came from.

## Configuration

Flags, environment variables and a config file layer in the usual order:
flags win, then `NEATFOLDER_*` environment variables, then the config file, then
defaults.

```yaml
# ~/.config/neatfolder/config.yaml
method: date
max-depth: 3
ignore-dotfiles: true
output: text
```

```bash
NEATFOLDER_METHOD=size neatfolder ~/Downloads --yes
```

See [config.example.yaml](config.example.yaml) for every key.

## JSON output

`--output json` makes every command scriptable. `jq` is a natural companion.

```bash
neatfolder . --dry-run --output json | jq '.after'
neatfolder history --output json | jq '.[0]'
neatfolder stats --output json
```

Progress and diagnostics always go to stderr; data goes to stdout.

## Exit codes

| Code | Meaning                                              |
| ---- | ---------------------------------------------------- |
| 0    | Success                                              |
| 1    | Runtime failure, or a run where some files could not be moved |
| 2    | Usage error (bad flag, bad method, refused prompt)    |
| 130  | Interrupted (Ctrl-C)                                  |

## Shell completion

```bash
neatfolder completion zsh > "${fpath[1]}/_neatfolder"
neatfolder completion bash > /etc/bash_completion.d/neatfolder
```

`bash`, `zsh`, `fish` and `powershell` are supported.

## Development

```bash
make build        # bin/neatfolder with version metadata
make test         # go test -race ./...
make vet
make fmt-check
make cross        # static binaries for darwin/linux/windows
make mutation     # break the code 15 ways and verify the suite catches each
```

`make mutation` is how the tests are kept honest: it patches production code
with deliberate defects (wrong colour, off-by-one counts, disabled overwrite
guard, dropped records, and so on) and fails if any test still passes. Every
mutation is restored afterwards, so the working tree is untouched.

Package layout:

```
cmd/neatfolder/     Cobra commands: organize, undo/redo, history, stats, …
internal/plan/      grouping rules (extension, name, date, size)
internal/categorize extension → category table
internal/organize   scan, plan, collision-safe apply
internal/fsmove     rename with cross-filesystem fallback
internal/store      SQLite history, undo, redo, stats, export
internal/tree       preview tree renderer
internal/ui         colours, summary, spinner
internal/units      size parsing and formatting
```

The test suite is written test-first and drives real files in temporary
directories; there are no filesystem mocks.

## Differences from 0.0.1-beta (TypeScript)

This is a ground-up rewrite in Go. Behaviour is preserved where it was
well-defined, and the following deliberate changes were made:

- Hidden files are skipped by default (`--include-dotfiles` opts back in).
- Name collisions receive a numeric suffix instead of overwriting the existing
  file.
- Files already in their destination are skipped, making repeated runs safe.
- `--max-depth` is enforced (it was parsed but ignored before).
- History persists by default (it was in-memory unless `--database-path` was
  given).
- Database operations are subcommands (`undo`, `redo`, `history`, `stats`,
  `structure`, `export`, `clear`) rather than flags.
- `--no-dry-run` remains as a deprecated alias for `--yes`.
- File moves use `rename(2)` with a copy fallback instead of shelling out to
  `mv`, `mkdir` and `stat`, so the tool works on Windows and does not depend on
  BSD-only flags.
- Tree indentation now aligns consistently.

## License

MIT
