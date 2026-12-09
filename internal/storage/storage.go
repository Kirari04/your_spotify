// Package storage owns the SQLite connections and the application's write transactions.
package storage

import (
	"context"
	"database/sql"
	"embed"
	"errors"
	"fmt"
	"io/fs"
	"net/url"
	"os"
	"path/filepath"
	"sync/atomic"

	"github.com/Kirari04/your_spotify/internal/storage/storedb"
	"github.com/pressly/goose/v3"
	"modernc.org/sqlite"
	sqlite3 "modernc.org/sqlite/lib"
)

//go:generate go run github.com/sqlc-dev/sqlc/cmd/sqlc@v1.31.1 generate -f ../../sqlc.yaml

//go:embed migrations/*.sql
var migrations embed.FS

const (
	readerConnections = 4
	busyTimeoutMS     = "5000"
	walSizeLimitBytes = 16 * 1024 * 1024
	sqliteDriver      = "sqlite"
)

type Store struct {
	path       string
	writer     *sql.DB
	readers    *sql.DB
	busyWrites atomic.Uint64
}

// Open creates or opens a database on a local filesystem and applies pending migrations
// before opening the read pool. The directory containing path must already exist.
func Open(ctx context.Context, path string) (*Store, error) {
	if path == "" || path == ":memory:" {
		return nil, errors.New("storage requires a local database path")
	}
	path, err := filepath.Abs(path)
	if err != nil {
		return nil, err
	}
	if err := createPrivateFile(path); err != nil {
		return nil, fmt.Errorf("create database file: %w", err)
	}
	path, err = filepath.EvalSymlinks(path)
	if err != nil {
		return nil, fmt.Errorf("resolve database path: %w", err)
	}

	writeOptions := url.Values{
		"mode": {"rw"},
		"_pragma": {
			"busy_timeout(" + busyTimeoutMS + ")", "foreign_keys(ON)", "synchronous(FULL)",
			fmt.Sprintf("journal_size_limit(%d)", walSizeLimitBytes),
		},
		"_txlock": {"immediate"},
	}
	writer, err := openPool(path, writeOptions, 1)
	if err != nil {
		return nil, err
	}
	if err := initialize(ctx, path, writer); err != nil {
		writer.Close()
		return nil, fmt.Errorf("initialize SQLite storage: %w", err)
	}

	readers, err := openReadPool(path, readerConnections)
	if err != nil {
		writer.Close()
		return nil, err
	}
	if err := readers.PingContext(ctx); err != nil {
		readers.Close()
		writer.Close()
		return nil, fmt.Errorf("open SQLite reader: %w", err)
	}

	return &Store{path: path, writer: writer, readers: readers}, nil
}

func createPrivateFile(path string) error {
	file, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_RDWR, 0o600)
	if errors.Is(err, fs.ErrExist) {
		return nil
	}
	if err != nil {
		return err
	}
	return file.Close()
}

func databaseURI(path string, options url.Values) string {
	return (&url.URL{Scheme: "file", Path: filepath.ToSlash(path), RawQuery: options.Encode()}).String()
}

func openPool(path string, options url.Values, connections int) (*sql.DB, error) {
	db, err := sql.Open(sqliteDriver, databaseURI(path, options))
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(connections)
	db.SetMaxIdleConns(connections)
	return db, nil
}

func openReadPool(path string, connections int) (*sql.DB, error) {
	options := url.Values{
		"mode":    {"ro"},
		"_pragma": {"busy_timeout(" + busyTimeoutMS + ")", "foreign_keys(ON)", "query_only(ON)"},
	}
	return openPool(path, options, connections)
}

func migrate(ctx context.Context, db *sql.DB) error {
	var mode string
	if err := db.QueryRowContext(ctx, "PRAGMA journal_mode = WAL").Scan(&mode); err != nil {
		return err
	}
	if mode != "wal" {
		return fmt.Errorf("SQLite selected %q journal mode instead of WAL", mode)
	}
	schema, err := fs.Sub(migrations, "migrations")
	if err != nil {
		return err
	}
	provider, err := goose.NewProvider(goose.DialectSQLite3, db, schema)
	if err != nil {
		return err
	}
	current, supported, err := provider.GetVersions(ctx)
	if err != nil {
		return err
	}
	if current > supported {
		return fmt.Errorf("database schema version %d is newer than this binary supports (%d)", current, supported)
	}
	_, err = provider.Up(ctx)
	return err
}

func (s *Store) Close() error {
	return errors.Join(s.readers.Close(), s.writer.Close())
}

// Read returns typed queries backed by the read-only pool. Callers give expensive
// queries a context deadline.
func (s *Store) Read() *storedb.Queries {
	return storedb.New(s.readers)
}

// Tx combines typed SQL with operations that maintain multi-table invariants.
type Tx struct {
	*storedb.Queries
}

// Write runs fn in a short transaction. Use the supplied Tx helpers for all
// database work inside fn so reads see the batch's writes and mutations maintain
// their invariants. A nested Store write waits for this transaction's connection.
// Return mutation errors to roll back the batch and keep external I/O outside fn.
func (s *Store) Write(ctx context.Context, fn func(*Tx) error) (err error) {
	defer func() {
		var sqliteErr *sqlite.Error
		if errors.As(err, &sqliteErr) && sqliteErr.Code()&0xff == sqlite3.SQLITE_BUSY {
			s.busyWrites.Add(1)
		}
	}()
	tx, err := s.writer.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()

	if err := fn(&Tx{Queries: storedb.New(tx)}); err != nil {
		return err
	}
	return tx.Commit()
}

// WriterStats exposes the single connection's queue count and wait duration.
func (s *Store) WriterStats() sql.DBStats {
	return s.writer.Stats()
}

// BusyWrites counts write transactions that returned a SQLite BUSY result.
func (s *Store) BusyWrites() uint64 {
	return s.busyWrites.Load()
}

type WALCheckpoint struct {
	Busy               bool
	LogFrames          int
	CheckpointedFrames int
}

// Checkpoint copies as many WAL frames as current readers allow. The writer
// trims the retained WAL file to its size limit when it next resets the log.
func (s *Store) Checkpoint(ctx context.Context) (WALCheckpoint, error) {
	var result WALCheckpoint
	err := s.writer.QueryRowContext(ctx, "PRAGMA wal_checkpoint(PASSIVE)").
		Scan(&result.Busy, &result.LogFrames, &result.CheckpointedFrames)
	return result, err
}

// Size returns the bytes the database file and its write-ahead log use on disk.
func (s *Store) Size() (int64, error) {
	info, err := os.Stat(s.path)
	if err != nil {
		return 0, err
	}
	wal, err := s.WALSize()
	return info.Size() + wal, err
}

func (s *Store) WALSize() (int64, error) {
	info, err := os.Stat(s.path + "-wal")
	if errors.Is(err, fs.ErrNotExist) {
		return 0, nil
	}
	if err != nil {
		return 0, err
	}
	return info.Size(), nil
}
