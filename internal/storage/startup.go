package storage

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/url"
	"path/filepath"
	"time"

	"modernc.org/sqlite"
	sqlite3 "modernc.org/sqlite/lib"
)

// Hold a SQLite write lock on a separate, empty file while Goose uses its own
// transactions on the main database. SQLite releases the lock on process exit.
func initialize(ctx context.Context, path string, writer *sql.DB) error {
	lock, err := openFileLock(path + ".startup")
	if err != nil {
		return fmt.Errorf("open startup lock: %w", err)
	}
	defer lock.Close()

	tx, err := beginStartupLock(ctx, lock)
	if err != nil {
		return fmt.Errorf("acquire startup lock: %w", err)
	}
	defer tx.Rollback()

	return migrate(ctx, writer)
}

func openFileLock(path string) (*sql.DB, error) {
	if err := createPrivateFile(path); err != nil {
		return nil, err
	}
	return openPool(path, url.Values{
		"mode": {"rw"}, "_pragma": {"busy_timeout(0)"}, "_txlock": {"immediate"},
	}, 1)
}

// LockApplication gives one server or import command exclusive ownership of
// the app's jobs until release is called. Read-only online backup stays available.
func LockApplication(ctx context.Context, path string) (release func() error, err error) {
	if path == "" || path == ":memory:" {
		return nil, errors.New("application lock requires a local database path")
	}
	path, err = filepath.Abs(path)
	if err != nil {
		return nil, err
	}
	if err := createPrivateFile(path); err != nil {
		return nil, err
	}
	path, err = filepath.EvalSymlinks(path)
	if err != nil {
		return nil, err
	}
	lock, err := openFileLock(path + ".app-lock")
	if err != nil {
		return nil, err
	}
	tx, err := beginStartupLock(ctx, lock)
	if err != nil {
		_ = lock.Close()
		return nil, fmt.Errorf("acquire application lock for %s: %w", path, err)
	}
	return func() error { return errors.Join(tx.Rollback(), lock.Close()) }, nil
}

func beginStartupLock(ctx context.Context, db *sql.DB) (*sql.Tx, error) {
	// Retry outside SQLite so the wait respects cancellation and has a cap.
	waitCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	ticker := time.NewTicker(25 * time.Millisecond)
	defer ticker.Stop()

	for {
		if err := waitCtx.Err(); err != nil {
			return nil, err
		}
		// The transaction must outlive the retry deadline once it is acquired.
		tx, err := db.BeginTx(context.WithoutCancel(ctx), nil)
		if err == nil {
			return tx, nil
		}
		var sqliteErr *sqlite.Error
		if !errors.As(err, &sqliteErr) || sqliteErr.Code()&0xff != sqlite3.SQLITE_BUSY {
			return nil, err
		}
		select {
		case <-waitCtx.Done():
			return nil, waitCtx.Err()
		case <-ticker.C:
		}
	}
}
