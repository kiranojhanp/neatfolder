// Package store persists organization history in SQLite and implements
// undo, redo, statistics and export on top of it.
package store

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"time"

	_ "modernc.org/sqlite"

	"github.com/kiranojhanp/neatfolder/internal/fsmove"
	"github.com/kiranojhanp/neatfolder/internal/organize"
)

// Record is one row of organization history.
type Record struct {
	ID                  int64
	Timestamp           time.Time
	Directory           string
	Method              string
	FilesProcessed      int
	BytesMoved          int64
	Duration            float64
	Before              map[string][]string
	After               map[string][]string
	Mappings            []organize.Mapping
	Errors              []string
	Skipped             []string
	IsReversed          bool
	OriginalOperationID *int64
}

// Stats summarises the whole history.
type Stats struct {
	TotalOperations     int
	TotalFilesProcessed int
	TotalBytesProcessed int64
	LastOperation       *time.Time
	AvailableUndos      int
	AvailableRedos      int
}

// UndoOutcome reports what an undo attempt did. Undone is only true when every
// file was restored; a partial restore is reported through Failed so the caller
// can exit noisily and leave the operation undoable.
type UndoOutcome struct {
	Undone          bool
	Attempted       int
	FilesRestored   int
	AlreadyRestored int
	Failed          []string
	OperationID     int64
	Reason          string
}

// RedoOutcome reports what a redo attempt did.
type RedoOutcome struct {
	Redone       bool
	Attempted    int
	FilesMoved   int
	AlreadyMoved int
	Failed       []string
	OperationID  int64
	Reason       string
}

// Store owns the database connection.
type Store struct {
	db   *sql.DB
	path string
}

const schema = `
CREATE TABLE IF NOT EXISTS organization_history (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	timestamp INTEGER NOT NULL,
	directory TEXT NOT NULL,
	method TEXT NOT NULL,
	filesProcessed INTEGER NOT NULL,
	bytesMoved INTEGER NOT NULL,
	duration REAL NOT NULL,
	beforeStructure TEXT NOT NULL,
	afterStructure TEXT NOT NULL,
	fileMappings TEXT NOT NULL,
	errors TEXT NOT NULL,
	skipped TEXT NOT NULL,
	isReversed BOOLEAN DEFAULT FALSE,
	originalOperationId INTEGER NULL,
	FOREIGN KEY (originalOperationId) REFERENCES organization_history(id)
);

CREATE TABLE IF NOT EXISTS file_operations (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	operationId INTEGER NOT NULL,
	sourcePath TEXT NOT NULL,
	targetPath TEXT NOT NULL,
	size INTEGER NOT NULL,
	modifiedTime INTEGER NOT NULL,
	operation TEXT NOT NULL,
	executedAt INTEGER NOT NULL,
	FOREIGN KEY (operationId) REFERENCES organization_history(id)
);

CREATE INDEX IF NOT EXISTS idx_organization_timestamp ON organization_history(timestamp);
CREATE INDEX IF NOT EXISTS idx_organization_directory ON organization_history(directory);
CREATE INDEX IF NOT EXISTS idx_file_operations_operation_id ON file_operations(operationId);
`

// Open opens (and migrates) a history database. Use ":memory:" for a
// throwaway database.
func Open(path string) (*Store, error) {
	if path == "" {
		path = ":memory:"
	}

	dsn := path
	if path != ":memory:" {
		absolute, err := filepath.Abs(path)
		if err != nil {
			return nil, fmt.Errorf("resolving database path: %w", err)
		}
		if err := os.MkdirAll(filepath.Dir(absolute), 0o755); err != nil {
			return nil, fmt.Errorf("creating database directory: %w", err)
		}
		dsn = absolute
		path = absolute
	}

	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, fmt.Errorf("opening database: %w", err)
	}
	// A single connection keeps ":memory:" consistent and serialises writes.
	db.SetMaxOpenConns(1)

	if err := db.Ping(); err != nil {
		db.Close()
		return nil, fmt.Errorf("connecting to database: %w", err)
	}
	if _, err := db.Exec(schema); err != nil {
		db.Close()
		return nil, fmt.Errorf("migrating database: %w", err)
	}

	return &Store{db: db, path: path}, nil
}

// Path returns the resolved database location.
func (s *Store) Path() string { return s.path }

// Close closes the database.
func (s *Store) Close() error {
	if s.db == nil {
		return nil
	}
	return s.db.Close()
}

// RecordFromResult converts an organizer run into a history record.
// RecordFromResult converts an organizer run into a history record. It records
// only the moves that actually happened, so a run interrupted halfway through
// still leaves an undoable history entry for the files that moved.
func RecordFromResult(result organize.Result) Record {
	applied := result.Applied
	if applied == nil {
		applied = result.Mappings
	}

	return Record{
		Directory:      result.Root,
		Method:         string(result.Method),
		FilesProcessed: result.Stats.FilesProcessed,
		BytesMoved:     result.Stats.BytesMoved,
		Duration:       result.Duration.Seconds(),
		Before:         result.Before,
		After:          organize.StructureAfter(result.Root, applied),
		Mappings:       applied,
		Errors:         result.Stats.Errors,
		Skipped:        result.Stats.Skipped,
	}
}

// Log records an organization operation and its individual file moves.
func (s *Store) Log(record Record) (int64, error) {
	timestamp := record.Timestamp
	if timestamp.IsZero() {
		timestamp = time.Now()
	}
	ms := timestamp.UnixMilli()

	tx, err := s.db.Begin()
	if err != nil {
		return 0, fmt.Errorf("starting transaction: %w", err)
	}
	defer tx.Rollback()

	result, err := tx.Exec(`
		INSERT INTO organization_history (
			timestamp, directory, method, filesProcessed, bytesMoved, duration,
			beforeStructure, afterStructure, fileMappings, errors, skipped,
			isReversed, originalOperationId
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		ms,
		record.Directory,
		record.Method,
		record.FilesProcessed,
		record.BytesMoved,
		record.Duration,
		mustJSON(nonNilStructure(record.Before)),
		mustJSON(nonNilStructure(record.After)),
		mustJSON(nonNilMappings(record.Mappings)),
		mustJSON(nonNilStrings(record.Errors)),
		mustJSON(nonNilStrings(record.Skipped)),
		record.IsReversed,
		record.OriginalOperationID,
	)
	if err != nil {
		return 0, fmt.Errorf("inserting history: %w", err)
	}

	id, err := result.LastInsertId()
	if err != nil {
		return 0, fmt.Errorf("reading history id: %w", err)
	}

	for _, mapping := range record.Mappings {
		if _, err := tx.Exec(`
			INSERT INTO file_operations (
				operationId, sourcePath, targetPath, size, modifiedTime, operation, executedAt
			) VALUES (?, ?, ?, ?, ?, 'move', ?)`,
			id, mapping.SourcePath, mapping.TargetPath, mapping.Size, mapping.Modified.UnixMilli(), ms,
		); err != nil {
			return 0, fmt.Errorf("inserting file operation: %w", err)
		}
	}

	if err := tx.Commit(); err != nil {
		return 0, fmt.Errorf("committing history: %w", err)
	}
	return id, nil
}

// History returns records newest first.
func (s *Store) History(limit int, directory string) ([]Record, error) {
	rows, err := s.rawHistory(limit, directory)
	if err != nil {
		return nil, err
	}
	records := make([]Record, len(rows))
	for i, row := range rows {
		records[i] = row.toRecord()
	}
	return records, nil
}

// Get returns a single record by id.
func (s *Store) Get(id int64) (Record, error) {
	row, err := s.rawByID(id)
	if err != nil {
		return Record{}, fmt.Errorf("operation %d: %w", id, err)
	}
	return row.toRecord(), nil
}

// Undo restores the files of an operation. Pass 0 to target the most recent
// operation that has not been undone yet.
func (s *Store) Undo(id int64) (UndoOutcome, error) {
	var (
		target Record
		err    error
	)
	if id > 0 {
		target, err = s.Get(id)
		if err != nil {
			return UndoOutcome{Reason: "no operation found to undo"}, nil
		}
	} else {
		target, err = s.lastUndoable()
		if err != nil {
			return UndoOutcome{Reason: "no operation found to undo"}, nil
		}
	}

	if target.IsReversed {
		return UndoOutcome{Reason: "operation has already been undone"}, nil
	}
	if undone, err := s.hasUndoFor(target.ID); err != nil {
		return UndoOutcome{}, err
	} else if undone {
		return UndoOutcome{Reason: "operation has already been undone"}, nil
	}

	attempted := 0
	restored := 0
	alreadyRestored := 0
	var failed []string

	for i := len(target.Mappings) - 1; i >= 0; i-- {
		mapping := target.Mappings[i]
		attempted++

		if _, statErr := os.Lstat(mapping.TargetPath); statErr != nil {
			// A previous attempt may have restored this file already. That is
			// success, not failure, which makes retries idempotent.
			if _, sourceErr := os.Lstat(mapping.SourcePath); sourceErr == nil {
				alreadyRestored++
				continue
			}
			failed = append(failed, fmt.Sprintf("%s (no longer at its target)", mapping.TargetPath))
			continue
		}
		if mkErr := os.MkdirAll(filepath.Dir(mapping.SourcePath), 0o755); mkErr != nil {
			failed = append(failed, fmt.Sprintf("%s (cannot create %s: %v)",
				mapping.TargetPath, filepath.Dir(mapping.SourcePath), mkErr))
			continue
		}
		if moveErr := fsmove.File(mapping.TargetPath, mapping.SourcePath); moveErr != nil {
			failed = append(failed, fmt.Sprintf("%s (%v)", mapping.TargetPath, moveErr))
			continue
		}
		restored++
	}

	if len(failed) > 0 {
		// Do not log the undo: the operation must stay undoable so the user can
		// resolve the problem and retry. Files already restored are skipped on
		// the retry, which makes a second attempt safe.
		return UndoOutcome{
			Undone:          false,
			Attempted:       attempted,
			FilesRestored:   restored,
			AlreadyRestored: alreadyRestored,
			Failed:          failed,
			Reason: fmt.Sprintf("restored %d of %d files; %d could not be restored",
				restored, attempted, len(failed)),
		}, nil
	}

	undoID, err := s.logInverse(target, restored, true, target.ID)
	if err != nil {
		return UndoOutcome{}, err
	}

	return UndoOutcome{
		Undone:          true,
		Attempted:       attempted,
		FilesRestored:   restored,
		AlreadyRestored: alreadyRestored,
		OperationID:     undoID,
	}, nil
}

// Redo re-applies an operation that was previously undone. Pass 0 to target
// the most recent undo that has not been redone.
func (s *Store) Redo(undoID int64) (RedoOutcome, error) {
	var (
		undo Record
		err  error
	)
	if undoID > 0 {
		undo, err = s.Get(undoID)
		if err != nil {
			return RedoOutcome{Reason: "no undo operation found to redo"}, nil
		}
	} else {
		undo, err = s.lastRedoable()
		if err != nil {
			return RedoOutcome{Reason: "no undo operation found to redo"}, nil
		}
	}

	if !undo.IsReversed || undo.OriginalOperationID == nil {
		return RedoOutcome{Reason: "no undo operation found to redo"}, nil
	}

	original, err := s.Get(*undo.OriginalOperationID)
	if err != nil {
		return RedoOutcome{Reason: "original operation not found"}, nil
	}

	attempted := 0
	moved := 0
	alreadyMoved := 0
	var failed []string

	for _, mapping := range original.Mappings {
		attempted++

		if _, statErr := os.Lstat(mapping.SourcePath); statErr != nil {
			// A previous attempt may have moved this file already.
			if _, targetErr := os.Lstat(mapping.TargetPath); targetErr == nil {
				alreadyMoved++
				continue
			}
			failed = append(failed, fmt.Sprintf("%s (no longer at its source)", mapping.SourcePath))
			continue
		}
		if mkErr := os.MkdirAll(filepath.Dir(mapping.TargetPath), 0o755); mkErr != nil {
			failed = append(failed, fmt.Sprintf("%s (cannot create %s: %v)",
				mapping.SourcePath, filepath.Dir(mapping.TargetPath), mkErr))
			continue
		}
		if moveErr := fsmove.File(mapping.SourcePath, mapping.TargetPath); moveErr != nil {
			failed = append(failed, fmt.Sprintf("%s (%v)", mapping.SourcePath, moveErr))
			continue
		}
		moved++
	}

	if len(failed) > 0 {
		return RedoOutcome{
			Redone:     false,
			Attempted:  attempted,
			FilesMoved: moved,
			Failed:     failed,
			Reason: fmt.Sprintf("moved %d of %d files; %d could not be moved",
				moved, attempted, len(failed)),
		}, nil
	}

	redoID, err := s.logInverse(original, moved, false, undo.ID)
	if err != nil {
		return RedoOutcome{}, err
	}

	return RedoOutcome{
		Redone:       true,
		Attempted:    attempted,
		FilesMoved:   moved,
		AlreadyMoved: alreadyMoved,
		OperationID:  redoID,
	}, nil
}

// Stats aggregates the history.
func (s *Store) Stats() (Stats, error) {
	var stats Stats

	if err := s.db.QueryRow(`SELECT COUNT(*) FROM organization_history`).
		Scan(&stats.TotalOperations); err != nil {
		return Stats{}, fmt.Errorf("counting operations: %w", err)
	}

	var files, bytes sql.NullInt64
	if err := s.db.QueryRow(`
		SELECT SUM(filesProcessed), SUM(bytesMoved)
		FROM organization_history WHERE isReversed = FALSE`).
		Scan(&files, &bytes); err != nil {
		return Stats{}, fmt.Errorf("summing history: %w", err)
	}
	stats.TotalFilesProcessed = int(files.Int64)
	stats.TotalBytesProcessed = bytes.Int64

	var last sql.NullInt64
	if err := s.db.QueryRow(`SELECT MAX(timestamp) FROM organization_history`).
		Scan(&last); err != nil {
		return Stats{}, fmt.Errorf("reading last operation: %w", err)
	}
	if last.Valid {
		t := time.UnixMilli(last.Int64)
		stats.LastOperation = &t
	}

	if err := s.db.QueryRow(`
		SELECT COUNT(*) FROM organization_history h
		WHERE h.isReversed = FALSE
		  AND NOT EXISTS (
			SELECT 1 FROM organization_history u
			WHERE u.isReversed = TRUE AND u.originalOperationId = h.id
		  )`).Scan(&stats.AvailableUndos); err != nil {
		return Stats{}, fmt.Errorf("counting undoable operations: %w", err)
	}

	if err := s.db.QueryRow(`
		SELECT COUNT(*) FROM organization_history u
		WHERE u.isReversed = TRUE AND u.originalOperationId IS NOT NULL
		  AND NOT EXISTS (
			SELECT 1 FROM organization_history r
			WHERE r.isReversed = FALSE AND r.originalOperationId = u.id
		  )`).Scan(&stats.AvailableRedos); err != nil {
		return Stats{}, fmt.Errorf("counting redoable operations: %w", err)
	}

	return stats, nil
}

// Export writes the history as a JSON document.
func (s *Store) Export(path string) error {
	rows, err := s.rawHistory(1000, "")
	if err != nil {
		return err
	}

	document := struct {
		ExportedAt   string         `json:"exportedAt"`
		TotalRecords int            `json:"totalRecords"`
		History      []exportRecord `json:"history"`
	}{
		ExportedAt:   time.Now().UTC().Format(time.RFC3339),
		TotalRecords: len(rows),
		History:      make([]exportRecord, len(rows)),
	}
	for i, row := range rows {
		document.History[i] = row.toExportRecord()
	}

	data, err := json.MarshalIndent(document, "", "  ")
	if err != nil {
		return fmt.Errorf("encoding history: %w", err)
	}
	if err := os.WriteFile(path, data, 0o644); err != nil {
		return fmt.Errorf("writing %s: %w", path, err)
	}
	return nil
}

// Clear removes every record.
func (s *Store) Clear() error {
	if _, err := s.db.Exec(`DELETE FROM file_operations`); err != nil {
		return fmt.Errorf("clearing file operations: %w", err)
	}
	if _, err := s.db.Exec(`DELETE FROM organization_history`); err != nil {
		return fmt.Errorf("clearing history: %w", err)
	}
	return nil
}

// logInverse writes the record created by an undo (reversed=true) or a redo
// (reversed=false). Undos swap the before/after structures.
func (s *Store) logInverse(source Record, filesProcessed int, reversed bool, originalID int64) (int64, error) {
	before, after := source.Before, source.After
	if reversed {
		before, after = source.After, source.Before
	}

	original := originalID
	return s.Log(Record{
		Directory:           source.Directory,
		Method:              source.Method,
		FilesProcessed:      filesProcessed,
		BytesMoved:          0,
		Duration:            0,
		Before:              before,
		After:               after,
		Mappings:            source.Mappings,
		Errors:              []string{},
		Skipped:             []string{},
		IsReversed:          reversed,
		OriginalOperationID: &original,
	})
}

func (s *Store) lastUndoable() (Record, error) {
	row, err := s.rawQueryOne(`
		SELECT ` + historyColumns + `
		FROM organization_history h
		WHERE h.isReversed = FALSE
		  AND NOT EXISTS (
			SELECT 1 FROM organization_history u
			WHERE u.isReversed = TRUE AND u.originalOperationId = h.id
		  )
		ORDER BY h.timestamp DESC, h.id DESC
		LIMIT 1`)
	if err != nil {
		return Record{}, err
	}
	return row.toRecord(), nil
}

func (s *Store) lastRedoable() (Record, error) {
	row, err := s.rawQueryOne(`
		SELECT ` + historyColumns + `
		FROM organization_history u
		WHERE u.isReversed = TRUE AND u.originalOperationId IS NOT NULL
		  AND NOT EXISTS (
			SELECT 1 FROM organization_history r
			WHERE r.isReversed = FALSE AND r.originalOperationId = u.id
		  )
		ORDER BY u.timestamp DESC, u.id DESC
		LIMIT 1`)
	if err != nil {
		return Record{}, err
	}
	return row.toRecord(), nil
}

func (s *Store) hasUndoFor(id int64) (bool, error) {
	var count int
	err := s.db.QueryRow(
		`SELECT COUNT(*) FROM organization_history WHERE isReversed = TRUE AND originalOperationId = ?`, id,
	).Scan(&count)
	if err != nil {
		return false, fmt.Errorf("checking existing undo: %w", err)
	}
	return count > 0, nil
}

// --- raw row handling -------------------------------------------------------

const historyColumns = `id, timestamp, directory, method, filesProcessed, bytesMoved,
	duration, beforeStructure, afterStructure, fileMappings, errors, skipped,
	isReversed, originalOperationId`

type rawRecord struct {
	id                int64
	timestamp         int64
	directory         string
	method            string
	filesProcessed    int
	bytesMoved        int64
	duration          float64
	beforeStructure   string
	afterStructure    string
	fileMappings      string
	errors            string
	skipped           string
	isReversed        bool
	originalOperation *int64
}

func scanRecord(scanner interface{ Scan(...any) error }) (rawRecord, error) {
	var row rawRecord
	err := scanner.Scan(
		&row.id, &row.timestamp, &row.directory, &row.method, &row.filesProcessed,
		&row.bytesMoved, &row.duration, &row.beforeStructure, &row.afterStructure,
		&row.fileMappings, &row.errors, &row.skipped, &row.isReversed,
		&row.originalOperation,
	)
	return row, err
}

func (r rawRecord) toRecord() Record {
	return Record{
		ID:                  r.id,
		Timestamp:           time.UnixMilli(r.timestamp),
		Directory:           r.directory,
		Method:              r.method,
		FilesProcessed:      r.filesProcessed,
		BytesMoved:          r.bytesMoved,
		Duration:            r.duration,
		Before:              parseStructure(r.beforeStructure),
		After:               parseStructure(r.afterStructure),
		Mappings:            parseMappings(r.fileMappings),
		Errors:              parseStrings(r.errors),
		Skipped:             parseStrings(r.skipped),
		IsReversed:          r.isReversed,
		OriginalOperationID: r.originalOperation,
	}
}

type exportRecord struct {
	ID                  int64   `json:"id"`
	Timestamp           int64   `json:"timestamp"`
	Directory           string  `json:"directory"`
	Method              string  `json:"method"`
	FilesProcessed      int     `json:"filesProcessed"`
	BytesMoved          int64   `json:"bytesMoved"`
	Duration            float64 `json:"duration"`
	BeforeStructure     string  `json:"beforeStructure"`
	AfterStructure      string  `json:"afterStructure"`
	FileMappings        string  `json:"fileMappings"`
	Errors              string  `json:"errors"`
	Skipped             string  `json:"skipped"`
	IsReversed          bool    `json:"isReversed"`
	OriginalOperationID *int64  `json:"originalOperationId"`
}

func (r rawRecord) toExportRecord() exportRecord {
	return exportRecord{
		ID:                  r.id,
		Timestamp:           r.timestamp,
		Directory:           r.directory,
		Method:              r.method,
		FilesProcessed:      r.filesProcessed,
		BytesMoved:          r.bytesMoved,
		Duration:            r.duration,
		BeforeStructure:     r.beforeStructure,
		AfterStructure:      r.afterStructure,
		FileMappings:        r.fileMappings,
		Errors:              r.errors,
		Skipped:             r.skipped,
		IsReversed:          r.isReversed,
		OriginalOperationID: r.originalOperation,
	}
}

func (s *Store) rawHistory(limit int, directory string) ([]rawRecord, error) {
	if limit <= 0 {
		limit = 10
	}

	query := `SELECT ` + historyColumns + ` FROM organization_history WHERE 1=1`
	args := []any{}
	if directory != "" {
		query += ` AND directory = ?`
		args = append(args, directory)
	}
	query += ` ORDER BY timestamp DESC, id DESC LIMIT ?`
	args = append(args, limit)

	rows, err := s.db.Query(query, args...)
	if err != nil {
		return nil, fmt.Errorf("querying history: %w", err)
	}
	defer rows.Close()

	var out []rawRecord
	for rows.Next() {
		row, err := scanRecord(rows)
		if err != nil {
			return nil, fmt.Errorf("reading history row: %w", err)
		}
		out = append(out, row)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterating history: %w", err)
	}
	return out, nil
}

func (s *Store) rawByID(id int64) (rawRecord, error) {
	return s.rawQueryOne(`SELECT `+historyColumns+` FROM organization_history WHERE id = ?`, id)
}

func (s *Store) rawQueryOne(query string, args ...any) (rawRecord, error) {
	row, err := scanRecord(s.db.QueryRow(query, args...))
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return rawRecord{}, fs.ErrNotExist
		}
		return rawRecord{}, err
	}
	return row, nil
}

// --- helpers ---------------------------------------------------------------

func mustJSON(value any) string {
	data, err := json.Marshal(value)
	if err != nil {
		// The values here are always JSON-safe (strings, ints, time.Time).
		return "null"
	}
	return string(data)
}

func nonNilStructure(structure map[string][]string) map[string][]string {
	if structure == nil {
		return map[string][]string{}
	}
	return structure
}

func nonNilMappings(mappings []organize.Mapping) []organize.Mapping {
	if mappings == nil {
		return []organize.Mapping{}
	}
	return mappings
}

func nonNilStrings(values []string) []string {
	if values == nil {
		return []string{}
	}
	return values
}

func parseStructure(raw string) map[string][]string {
	out := map[string][]string{}
	if raw == "" || raw == "null" {
		return out
	}
	if err := json.Unmarshal([]byte(raw), &out); err != nil {
		return map[string][]string{}
	}
	return out
}

func parseMappings(raw string) []organize.Mapping {
	if raw == "" || raw == "null" {
		return nil
	}
	var out []organize.Mapping
	if err := json.Unmarshal([]byte(raw), &out); err != nil {
		return nil
	}
	return out
}

func parseStrings(raw string) []string {
	if raw == "" || raw == "null" {
		return nil
	}
	var out []string
	if err := json.Unmarshal([]byte(raw), &out); err != nil {
		return nil
	}
	return out
}
