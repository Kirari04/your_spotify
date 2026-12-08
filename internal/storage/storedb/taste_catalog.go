package storedb

import (
	"context"
	"encoding/json"
)

type TasteTrack struct {
	ID         string
	DurationMS int64
	Metadata   string
}

// TasteMetadata reads only the catalog rows referenced by the owner's period.
func (q *Queries) TasteMetadata(ctx context.Context, trackIDs, albumIDs []int64) (map[int64]TasteTrack, map[int64]string, error) {
	tracksJSON, err := json.Marshal(trackIDs)
	if err != nil {
		return nil, nil, err
	}
	albumsJSON, err := json.Marshal(albumIDs)
	if err != nil {
		return nil, nil, err
	}
	rows, err := q.db.QueryContext(ctx, `
SELECT 0, t.id, t.spotify_id, t.duration_ms, t.metadata_json
FROM json_each(?) AS picked CROSS JOIN tracks AS t ON t.id = picked.value
UNION ALL
SELECT 1, a.id, '', 0, a.metadata_json
FROM json_each(?) AS picked CROSS JOIN albums AS a ON a.id = picked.value`, string(tracksJSON), string(albumsJSON))
	if err != nil {
		return nil, nil, err
	}
	defer rows.Close()
	tracks := make(map[int64]TasteTrack, len(trackIDs))
	albums := make(map[int64]string, len(albumIDs))
	var kind, key int64
	var row TasteTrack
	for rows.Next() {
		if err := rows.Scan(&kind, &key, &row.ID, &row.DurationMS, &row.Metadata); err != nil {
			return nil, nil, err
		}
		if kind == 0 {
			tracks[key] = row
		} else {
			albums[key] = row.Metadata
		}
	}
	return tracks, albums, rows.Err()
}
