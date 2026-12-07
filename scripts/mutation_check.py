#!/usr/bin/env python3
"""Mutation check: break the implementation, confirm the test fails.

Each case patches one production file with a semantic change, runs a single
test, and records whether the test caught it. The file is restored afterwards.
"""
import subprocess
import sys
import pathlib

ROOT = pathlib.Path(__file__).resolve().parent.parent

CASES = [
    # (label, file, old, new, package, test)
    (
        "categorize: all files -> others",
        "internal/categorize/categorize.go",
        '\tif category, ok := categoryByExtension[ext]; ok {\n\t\treturn category\n\t}\n\treturn Other',
        '\t_ = ext\n\treturn Other',
        "./internal/categorize",
        "TestCategoryIsCaseInsensitive",
    ),
    (
        "theme: Success uses cyan instead of green",
        "internal/ui/ui.go",
        'func (t *Theme) Success(text string) string { return t.paint("32", text) }',
        'func (t *Theme) Success(text string) string { return t.paint("36", text) }',
        "./internal/ui",
        "TestThemeEnabledWrapsTextInExactPalette",
    ),
    (
        "summary: rename the processed label",
        "internal/ui/ui.go",
        'fmt.Fprintf(w, "Files processed: %d\\n", stats.FilesProcessed)',
        'fmt.Fprintf(w, "Files done: %d\\n", stats.FilesProcessed)',
        "./internal/ui",
        "TestWriteSummaryReportsEveryFigure",
    ),
    (
        "version: swap version and commit",
        "cmd/neatfolder/version.go",
        'fmt.Fprintf(a.out, "neatfolder %s (commit: %s, built: %s)\\n", effective, revision, date)',
        'fmt.Fprintf(a.out, "neatfolder %s (commit: %s, built: %s)\\n", revision, effective, date)',
        "./cmd/neatfolder",
        "TestVersionCommand",
    ),
    (
        "stats: off-by-one file count",
        "cmd/neatfolder/database.go",
        'theme.Bold(strconv.Itoa(stats.TotalFilesProcessed))',
        'theme.Bold(strconv.Itoa(stats.TotalFilesProcessed + 1))',
        "./cmd/neatfolder",
        "TestStatsShowsTotals",
    ),
    (
        "export: drop every record",
        "internal/store/store.go",
        '\tdocument := struct {',
        '\trows = nil\n\tdocument := struct {',
        "./cmd/neatfolder",
        "TestExportWritesFile",
    ),
    (
        "store.Get: swap before and after",
        "internal/store/store.go",
        '\treturn row.toRecord(), nil\n}\n\n// Undo restores',
        '\trecord := row.toRecord()\n\trecord.Before, record.After = record.After, record.Before\n\treturn record, nil\n}\n\n// Undo restores',
        "./internal/store",
        "TestGetReturnsBeforeAndAfterStructures",
    ),
    (
        "plan: month without zero padding",
        "internal/plan/plan.go",
        'return fmt.Sprintf("documents/%d/%02d", mtime.Year(), int(mtime.Month()))',
        'return fmt.Sprintf("documents/%d/%d", mtime.Year(), int(mtime.Month()))',
        "./internal/organize",
        "TestRunDateMethodCreatesNestedDirectories",
    ),
    (
        "preview json: rename the after key",
        "cmd/neatfolder/organize.go",
        'After       map[string][]string `json:"after"`',
        'After       map[string][]string `json:"afterX"`',
        "./cmd/neatfolder",
        "TestPreviewJSONOutput",
    ),
    (
        "json: report a real run as not applied",
        "cmd/neatfolder/organize.go",
        'Applied:     applied,',
        'Applied:     false,',
        "./cmd/neatfolder",
        "TestJSONModeAppliesWhenConfirmed",
    ),
    (
        "units: ignore the unit multiplier",
        "internal/units/units.go",
        '\tbytes := value * multipliers[strings.ToUpper(unit)]',
        '\tbytes := value * 1',
        "./internal/units",
        "TestParseSize",
    ),
    (
        "tree: forget the indent width when wrapping",
        "internal/tree/tree.go",
        '\troom := width - indentWidth',
        '\troom := width',
        "./internal/tree",
        "TestRenderWrapsLongFileNames",
    ),
    (
        "fsmove: allow overwriting the target",
        "internal/fsmove/fsmove.go",
        '\tif _, err := os.Lstat(target); err == nil {',
        '\tif _, err := os.Lstat(target); false && err == nil {',
        "./internal/fsmove",
        "TestFileRefusesToOverwriteExistingTarget",
    ),
    (
        "organize: stop skipping files already in place",
        "internal/organize/organize.go",
        '\t\tif samePath(target, path) {',
        '\t\tif false && samePath(target, path) {',
        "./internal/organize",
        "TestRunIsIdempotentAcrossInvocations",
    ),
    (
        "ui: render the image keyword with the info palette",
        "internal/ui/ui.go",
        '{[]string{"image", "photo", "picture", "graphic"}, (*Theme).Image},',
        '{[]string{"image", "photo", "picture", "graphic"}, (*Theme).Info},',
        "./internal/ui",
        "TestDirColorClassifiesByKeyword",
    ),
    (
        "ui: leave image files uncoloured",
        "internal/ui/ui.go",
        '\tcase "image":\n\t\treturn t.Image(name)',
        '\tcase "image":\n\t\treturn name',
        "./internal/ui",
        "TestFileColorUsesExtension",
    ),
]

def run(cmd):
    return subprocess.run(cmd, cwd=ROOT, capture_output=True, text=True)


def main():
    failures = 0
    print(f"{'mutation':<48} {'test':<48} result")
    print("-" * 120)

    for label, rel, old, new, pkg, test in CASES:
        path = ROOT / rel
        original = path.read_text()

        if old not in original:
            print(f"{label:<48} {test:<48} SKIP (pattern not found)")
            failures += 1
            continue

        try:
            path.write_text(original.replace(old, new, 1))
            result = run(["go", "test", "-count=1", "-run", f"^{test}$", pkg])
            caught = result.returncode != 0
            print(f"{label:<48} {test:<48} {'CAUGHT' if caught else 'MISSED (test is fake)'}")
            if not caught:
                failures += 1
                print(result.stdout[-500:])
        finally:
            path.write_text(original)

    print("-" * 120)
    if failures:
        print(f"RESULT: {failures} mutation(s) survived -> tests are not airtight")
        return 1
    print(f"RESULT: all {len(CASES)} mutations were caught")
    return 0


if __name__ == "__main__":
    sys.exit(main())
