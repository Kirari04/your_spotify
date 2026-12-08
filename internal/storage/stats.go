package storage

import (
	"context"
	"database/sql"

	"github.com/Kirari04/your_spotify/internal/storage/storedb"
)

// ReadStats runs fn against a single read-only snapshot. Consume all cursors
// inside fn and pass ctx with a deadline for expensive dashboard reads.
func (s *Store) ReadStats(ctx context.Context, fn func(*storedb.Queries) error) error {
	tx, err := s.readers.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return err
	}
	defer tx.Rollback()

	if err := fn(storedb.New(tx)); err != nil {
		return err
	}
	return tx.Commit()
}
