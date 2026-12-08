package readstats

import (
	"context"
	"fmt"

	"github.com/Kirari04/your_spotify/internal/storage/storedb"
)

type CatalogArtist struct {
	ID           string
	Name         string
	MetadataJSON string
}

// CatalogItem describes the current catalog. For a song, Album is its
// canonical release. Artists are the ordered catalog credits.
type CatalogItem struct {
	Kind         ItemKind
	ID           string
	Name         string
	CoverURL     string
	MetadataJSON string
	Album        *CatalogItem
	Artists      []CatalogArtist
	DurationMS   int64 // Catalog duration for songs.
}

type catalogKey struct {
	kind ItemKind
	id   int64
}

type catalogReader struct {
	ctx   context.Context
	q     *storedb.Queries
	items map[catalogKey]CatalogItem
}

func newCatalogReader(ctx context.Context, q *storedb.Queries) *catalogReader {
	return &catalogReader{ctx: ctx, q: q, items: make(map[catalogKey]CatalogItem)}
}

func (c *catalogReader) item(kind ItemKind, id int64) (CatalogItem, error) {
	key := catalogKey{kind, id}
	if item, ok := c.items[key]; ok {
		return item, nil
	}
	item, err := c.load(key)
	if err != nil {
		return CatalogItem{}, fmt.Errorf("load stats %s catalog: %w", kind, err)
	}
	c.items[key] = item
	return item, nil
}

func (c *catalogReader) load(key catalogKey) (CatalogItem, error) {
	out := CatalogItem{Kind: key.kind}
	var artists []storedb.Artist
	switch key.kind {
	case Song:
		track, err := c.q.GetTrack(c.ctx, key.id)
		if err != nil {
			return CatalogItem{}, err
		}
		out.ID, out.Name, out.MetadataJSON = track.SpotifyID, track.Name, track.MetadataJSON
		out.DurationMS = track.DurationMS
		if track.AlbumID.Valid {
			album, err := c.item(Album, track.AlbumID.Int64)
			if err != nil {
				return CatalogItem{}, err
			}
			out.Album, out.CoverURL = &album, album.CoverURL
		}
		artists, err = c.q.ListTrackArtists(c.ctx, key.id)
		if err != nil {
			return CatalogItem{}, err
		}
	case Album:
		album, err := c.q.GetStatsAlbumByID(c.ctx, key.id)
		if err != nil {
			return CatalogItem{}, err
		}
		out.ID, out.Name, out.MetadataJSON = album.SpotifyID, album.Name, album.MetadataJSON
		out.CoverURL = album.CoverURL
		artists, err = c.q.ListAlbumArtists(c.ctx, key.id)
		if err != nil {
			return CatalogItem{}, err
		}
	case Artist:
		artist, err := c.q.GetStatsArtistByID(c.ctx, key.id)
		if err != nil {
			return CatalogItem{}, err
		}
		out.ID, out.Name, out.MetadataJSON = artist.SpotifyID, artist.Name, artist.MetadataJSON
	}
	for _, artist := range artists {
		out.Artists = append(out.Artists, CatalogArtist{artist.SpotifyID, artist.Name, artist.MetadataJSON})
	}
	return out, nil
}

// catalogID resolves a requested Spotify ID for the associated stats queries.
func catalogID(ctx context.Context, q *storedb.Queries, kind ItemKind, id string) (int64, error) {
	switch kind {
	case Song:
		row, err := q.GetTrackBySpotifyID(ctx, id)
		if row.MergedInto.Valid {
			return row.MergedInto.Int64, err
		}
		return row.ID, err
	case Album:
		row, err := q.GetAlbumBySpotifyID(ctx, id)
		return row.ID, err
	case Artist:
		row, err := q.GetArtistBySpotifyID(ctx, id)
		return row.ID, err
	default:
		return 0, ErrInvalidQuery
	}
}

// SnapshotCatalog caches hydration for IDs already selected from an authorized
// listening query in q. It must not be used to hydrate request-supplied IDs.
type SnapshotCatalog struct {
	reader *catalogReader
	ids    map[ItemKind]map[string]int64
}

func NewSnapshotCatalog(ctx context.Context, q *storedb.Queries) *SnapshotCatalog {
	return &SnapshotCatalog{reader: newCatalogReader(ctx, q), ids: make(map[ItemKind]map[string]int64)}
}

func (c *SnapshotCatalog) ItemBySpotifyID(kind ItemKind, id string) (CatalogItem, error) {
	ids := c.ids[kind]
	if ids == nil {
		ids = make(map[string]int64)
		c.ids[kind] = ids
	}
	key, ok := ids[id]
	if !ok {
		var err error
		key, err = catalogID(c.reader.ctx, c.reader.q, kind, id)
		if err != nil {
			return CatalogItem{}, err
		}
		ids[id] = key
	}
	return c.reader.item(kind, key)
}

func (c *SnapshotCatalog) ItemByKey(kind ItemKind, id int64) (CatalogItem, error) {
	return c.reader.item(kind, id)
}
