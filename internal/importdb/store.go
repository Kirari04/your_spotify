// Package importdb persists Spotify history imports in the application's SQLite store.
package importdb

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"strconv"
	"sync/atomic"

	"github.com/Kirari04/your_spotify/internal/historyimport"
	"github.com/Kirari04/your_spotify/internal/storage"
	"github.com/Kirari04/your_spotify/internal/storage/storedb"
)

type Store struct {
	db        *storage.Store
	processed atomic.Uint64
}

func New(db *storage.Store) *Store {
	return &Store{db: db}
}

// ProcessedRows reports input rows advanced by committed batches since this
// store started. It includes rows handled without recording a listen.
func (s *Store) ProcessedRows() uint64 {
	return s.processed.Load()
}

var (
	_ historyimport.Sink            = (*Store)(nil)
	_ historyimport.Planner         = (*Store)(nil)
	_ historyimport.ResolutionCache = (*Store)(nil)

	ErrCheckpointConflict = errors.New("history import checkpoint changed")
)

const pageSize = 256

// GetJob gets a history job for the given Spotify account ID.
func (s *Store) GetJob(ctx context.Context, userID string, id int64) (storedb.ImportJob, error) {
	return ownedJob(ctx, s.db.Read(), userID, id)
}

// ListJobs returns up to limit jobs in descending ID order. Use zero beforeID
// for the first page and the last returned ID for the next page.
func (s *Store) ListJobs(ctx context.Context, userID string, beforeID int64, limit int) (jobs []storedb.ImportJob, err error) {
	if beforeID < 0 || limit < 0 {
		return nil, fmt.Errorf("%w: invalid import job page", historyimport.ErrInvalidImport)
	}
	if beforeID == 0 {
		beforeID = math.MaxInt64
	}
	if limit == 0 {
		limit = 50
	}
	err = s.db.Read().WithHistoryImportSnapshot(ctx, func(queries *storedb.Queries) error {
		user, err := queries.GetUserBySpotifyID(ctx, userID)
		if err != nil {
			return err
		}
		jobs, err = queries.ListOwnedHistoryImportJobs(ctx, storedb.ListOwnedHistoryImportJobsParams{
			UserID: user.ID, BeforeID: beforeID, PageSize: int64(min(limit, 100)),
		})
		return err
	})
	return jobs, err
}

func ownedJob(ctx context.Context, queries *storedb.Queries, userID string, id int64) (storedb.ImportJob, error) {
	return queries.GetOwnedHistoryImportJob(ctx, storedb.GetOwnedHistoryImportJobParams{
		JobID: id, OwnerSpotifyID: userID,
	})
}

func historyJob(ctx context.Context, queries *storedb.Queries, job historyimport.Job) (storedb.ImportJob, error) {
	id, err := strconv.ParseInt(job.ID, 10, 64)
	if err != nil || id <= 0 {
		return storedb.ImportJob{}, sql.ErrNoRows
	}
	row, err := ownedJob(ctx, queries, job.UserID, id)
	if err == nil && row.Kind != string(job.Format) {
		return storedb.ImportJob{}, sql.ErrNoRows
	}
	if err != nil {
		return storedb.ImportJob{}, err
	}
	if job.Claim != "" || historyimport.ManagedUploadName(row.UploadPath.String) {
		var metadata struct {
			Claim string `json:"claim,omitempty"`
		}
		if row.Status != "progress" || job.Claim == "" ||
			json.Unmarshal([]byte(row.MetadataJSON), &metadata) != nil || metadata.Claim != job.Claim {
			return storedb.ImportJob{}, historyimport.ErrClaimLost
		}
	}
	return row, err
}

// Job converts a stored job to the history engine identifier. userID is the
// owner's Spotify account ID. The store verifies that ownership on each call.
func Job(row storedb.ImportJob, userID string) historyimport.Job {
	return historyimport.Job{ID: strconv.FormatInt(row.ID, 10), UserID: userID, Format: historyimport.Format(row.Kind)}
}

func nullableID(id int64) sql.NullInt64 {
	return sql.NullInt64{Int64: id, Valid: id != 0}
}

func nullableText(s string) sql.NullString {
	return sql.NullString{String: s, Valid: s != ""}
}

func decodeSaved[T any](payload string, value *T) error {
	if err := json.Unmarshal([]byte(payload), value); err != nil {
		return fmt.Errorf("%w: invalid retained import data: %v", historyimport.ErrInvalidImport, err)
	}
	return nil
}
