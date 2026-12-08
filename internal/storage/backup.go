package storage

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io/fs"
	"net/url"
	"os"
	"path/filepath"

	"modernc.org/sqlite"
)

type backupDriver interface {
	NewBackup(string) (*sqlite.Backup, error)
}

// BackupFile copies a database using a read-only connection. A standalone backup
// command can use it while the service is running.
func BackupFile(ctx context.Context, source, destination string) error {
	if source == "" || source == ":memory:" {
		return errors.New("backup source must be a database path")
	}
	source, err := filepath.Abs(source)
	if err != nil {
		return err
	}
	readers, err := openReadPool(source, 1)
	if err != nil {
		return err
	}
	defer readers.Close()
	return backupTo(ctx, readers, destination)
}

// Backup publishes a consistent SQLite snapshot at a new destination path. The
// destination directory must exist and support hard links and syncing. A
// cancelled or failed copy leaves no destination file. A directory sync failure
// after publication returns an error with the snapshot still present.
// Back up retained uploads separately.
func (s *Store) Backup(ctx context.Context, destination string) error {
	return backupTo(ctx, s.readers, destination)
}

func backupTo(ctx context.Context, readers *sql.DB, destination string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if destination == "" {
		return errors.New("backup destination is required")
	}
	destination, err := filepath.Abs(destination)
	if err != nil {
		return err
	}
	if _, err := os.Lstat(destination); err == nil {
		return &os.PathError{Op: "backup", Path: destination, Err: fs.ErrExist}
	} else if !errors.Is(err, fs.ErrNotExist) {
		return err
	}

	parent, err := os.Open(filepath.Dir(destination))
	if err != nil {
		return err
	}
	defer parent.Close()

	dir, err := os.MkdirTemp(filepath.Dir(destination), ".yourspotify-backup-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir)
	temp := filepath.Join(dir, "snapshot.sqlite")
	if err := createPrivateFile(temp); err != nil {
		return err
	}

	if err := copySnapshot(ctx, readers, temp); err != nil {
		return fmt.Errorf("copy SQLite backup: %w", err)
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	// Publish only after SQLite has finished and closed the destination. Link also
	// protects a destination created by a concurrent backup after the check above.
	if err := os.Link(temp, destination); err != nil {
		return err
	}
	if err := parent.Sync(); err != nil {
		return fmt.Errorf("sync backup directory: %w", err)
	}
	return nil
}

func copySnapshot(ctx context.Context, readers *sql.DB, destination string) error {
	conn, err := readers.Conn(ctx)
	if err != nil {
		return err
	}
	defer conn.Close()
	tx, err := conn.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return err
	}
	defer tx.Rollback()

	// Materialize the read snapshot before stepping the backup. In WAL mode the
	// writer can continue without making SQLite restart the copy between steps.
	var tables int
	if err := tx.QueryRowContext(ctx, "SELECT COUNT(*) FROM sqlite_schema").Scan(&tables); err != nil {
		return err
	}
	return conn.Raw(func(driver any) (err error) {
		source, ok := driver.(backupDriver)
		if !ok {
			return errors.New("SQLite online backup unavailable")
		}
		options := url.Values{"mode": {"rw"}, "_pragma": {"journal_mode(DELETE)", "synchronous(FULL)"}}
		backup, err := source.NewBackup(databaseURI(destination, options))
		if err != nil {
			return err
		}
		defer func() { err = errors.Join(err, backup.Finish()) }()

		for {
			if err := ctx.Err(); err != nil {
				return err
			}
			more, err := backup.Step(128)
			if err != nil || !more {
				return err
			}
		}
	})
}
