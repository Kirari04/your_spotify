package storedb

import (
	"context"
	"database/sql"
)

// WithHistoryImportSnapshot keeps paged import reads consistent while releasing
// the read transaction before matching, Spotify requests, or plan publication.
func (q *Queries) WithHistoryImportSnapshot(ctx context.Context, read func(*Queries) error) error {
	switch db := q.db.(type) {
	case *sql.DB:
		tx, err := db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
		if err != nil {
			return err
		}
		defer tx.Rollback()
		return read(q.WithTx(tx))
	default:
		// Queries already bound to a transaction share its snapshot.
		return read(q)
	}
}
