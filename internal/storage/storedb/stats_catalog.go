package storedb

import (
	"context"
	"encoding/json"
	"fmt"
)

// StatsSpotifyIDs resolves visible ranking candidates to their stable
// catalog IDs before ties are broken. The caller has already scoped the
// candidate keys to the read's owner and period.
func (q *Queries) StatsSpotifyIDs(ctx context.Context, kind string, keys []int64) (map[int64]string, error) {
	var selection string
	switch kind {
	case "song":
		selection = "tracks"
	case "artist":
		selection = "artists"
	default:
		return nil, fmt.Errorf("unknown stats catalog kind %q", kind)
	}
	keysJSON, err := json.Marshal(keys)
	if err != nil {
		return nil, err
	}
	rows, err := q.db.QueryContext(ctx, `
SELECT item.id, item.spotify_id
FROM json_each(?) AS picked
CROSS JOIN `+selection+` AS item ON item.id = picked.value`, string(keysJSON))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make(map[int64]string, len(keys))
	for rows.Next() {
		var key int64
		var id string
		if err := rows.Scan(&key, &id); err != nil {
			return nil, err
		}
		out[key] = id
	}
	return out, rows.Err()
}
