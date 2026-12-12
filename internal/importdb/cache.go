package importdb

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"

	"github.com/Kirari04/your_spotify/internal/historyimport"
	"github.com/Kirari04/your_spotify/internal/spotify"
	"github.com/Kirari04/your_spotify/internal/storage"
	"github.com/Kirari04/your_spotify/internal/storage/storedb"
)

// Keep the full and shortened searches separate across pauses. Spotify
// track IDs are alphanumeric, so these keys cannot collide with ID lookups.
func resolutionID(key historyimport.Lookup) string {
	if key.ID != "" {
		return key.ID
	}
	if key.Fallback {
		return "search:fallback"
	}
	return "search:full"
}

func (s *Store) LoadResolution(ctx context.Context, job historyimport.Job, key historyimport.Lookup) (result historyimport.Resolution, found bool, err error) {
	err = s.db.Read().WithHistoryImportSnapshot(ctx, func(queries *storedb.Queries) error {
		row, err := historyJob(ctx, queries, job)
		if err != nil {
			return err
		}
		cached, err := queries.GetHistoryImportResolution(ctx, storedb.GetHistoryImportResolutionParams{
			JobID: row.ID, TrackID: resolutionID(key), Title: key.Title, Artist: key.Artist,
		})
		if errors.Is(err, sql.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
		result.Prepared, found = cached.Prepared, true
		if key.ID == "" {
			return decodeSaved(cached.TrackJSON, &result)
		}
		return decodeSaved(cached.TrackJSON, &result.Track)
	})
	return result, found, err
}

func (s *Store) SaveResolution(ctx context.Context, job historyimport.Job, key historyimport.Lookup, resolution historyimport.Resolution) error {
	// Extended planning reads track fields directly from this JSON.
	var data any = resolution.Track
	if key.ID == "" {
		data = resolution
	}
	payload, err := json.Marshal(data)
	if err != nil {
		return err
	}
	return s.db.Write(ctx, func(tx *storage.Tx) error {
		row, err := historyJob(ctx, tx.Queries, job)
		if err != nil {
			return err
		}
		return tx.PutHistoryImportResolution(ctx, storedb.PutHistoryImportResolutionParams{
			JobID: row.ID, TrackID: resolutionID(key), Title: key.Title, Artist: key.Artist,
			TrackJSON: string(payload), Prepared: resolution.Prepared,
		})
	})
}

// StagedCatalog is the resolver's reusable Spotify response and completed artist
// enrichments. Store intermediate results here before issuing another request.
type StagedCatalog struct {
	Track       spotify.Track
	ISRC        string // spotify.Track omits ISRC facts in its JSON representation
	ISRCChecked bool   `json:",omitempty"`
	Artists     []spotify.Artist
}

// StageCatalog replaces the staged response for track.ID. Pass the accumulated
// artist enrichments so they stay available after any later pause.
func (s *Store) StageCatalog(ctx context.Context, job historyimport.Job, track spotify.Track, artists []spotify.Artist) error {
	payload, err := json.Marshal(StagedCatalog{Track: track, ISRC: track.ISRC, ISRCChecked: track.ISRCChecked, Artists: artists})
	if err != nil {
		return err
	}
	return s.db.Write(ctx, func(tx *storage.Tx) error {
		row, err := historyJob(ctx, tx.Queries, job)
		if err != nil {
			return err
		}
		return tx.PutHistoryImportStagedCatalog(ctx, storedb.PutHistoryImportStagedCatalogParams{
			JobID: row.ID, TrackID: track.ID, Payload: string(payload),
		})
	})
}

func (s *Store) LoadStagedCatalog(ctx context.Context, job historyimport.Job, trackID string) (result *StagedCatalog, err error) {
	err = s.db.Read().WithHistoryImportSnapshot(ctx, func(queries *storedb.Queries) error {
		row, err := historyJob(ctx, queries, job)
		if err != nil {
			return err
		}
		result, err = loadCatalog(ctx, queries, row.ID, trackID)
		return err
	})
	return result, err
}

func loadCatalog(ctx context.Context, queries *storedb.Queries, jobID int64, trackID string) (*StagedCatalog, error) {
	payload, err := queries.GetHistoryImportStagedCatalog(ctx, storedb.GetHistoryImportStagedCatalogParams{
		JobID: jobID, TrackID: trackID,
	})
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var catalog StagedCatalog
	if err := decodeSaved(payload, &catalog); err != nil {
		return nil, err
	}
	catalog.Track.ISRC = catalog.ISRC
	catalog.Track.ISRCChecked = catalog.ISRCChecked
	return &catalog, nil
}
