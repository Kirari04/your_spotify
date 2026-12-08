// Package albumtracks loads release-order tracklists and connects their
// entries to canonical recordings when a matching Spotify ID or ISRC exists.
package albumtracks

import (
	"context"
	"encoding/json"
	"strings"

	"github.com/Kirari04/your_spotify/internal/spotify"
	"github.com/Kirari04/your_spotify/internal/storage/storedb"
)

type Entry struct {
	TrackID      string
	Name         string
	Disc         int64
	Number       int64
	Duration     int64
	ArtistID     string
	ISRC         *string                `json:",omitempty"`
	ISRCLookedUp bool                   `json:",omitempty"`
	Artists      []spotify.ArtistCredit `json:",omitempty"`
}

func Parse(raw string) ([]Entry, error) {
	var entries []Entry
	if err := json.Unmarshal([]byte(raw), &entries); err != nil {
		return nil, err
	}
	for i := range entries {
		if code := entries[i].ISRC; code != nil {
			normalized := spotify.NormalizeISRC(*code)
			entries[i].ISRC = &normalized
		}
	}
	return entries, nil
}

func Resolve(ctx context.Context, q *storedb.Queries, entries []Entry) (map[int]int64, error) {
	data, err := json.Marshal(entries)
	if err != nil {
		return nil, err
	}
	rows, err := q.ResolveAlbumTracklistEntries(ctx, string(data))
	if err != nil {
		return nil, err
	}
	ids := make(map[int]int64, len(rows))
	for _, row := range rows {
		if row.TrackID > 0 {
			ids[int(row.Position)] = row.TrackID
		}
	}
	return ids, nil
}

// SimilarTitle only selects entries worth asking Spotify about. Title
// similarity alone never establishes that two recordings are the same.
func SimilarTitle(name string) string {
	name = strings.Join(strings.Fields(strings.ToLower(name)), " ")
	name, _, _ = strings.Cut(name, " - ")
	for {
		start := strings.IndexAny(name, "([")
		if start < 0 {
			break
		}
		end := strings.IndexAny(name[start+1:], ")]")
		if end < 0 {
			break
		}
		name = name[:start] + name[start+end+2:]
	}
	return strings.Join(strings.Fields(name), " ")
}
