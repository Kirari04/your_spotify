package readstats

import (
	"context"
	"database/sql"
	"fmt"
	"maps"
	"math"
	"slices"
	"time"

	"github.com/Kirari04/your_spotify/internal/stats"
	"github.com/Kirari04/your_spotify/internal/storage/storedb"
)

type DetailQuery struct {
	Scope
	Kind             ItemKind
	SpotifyID        string
	GroupLimit       int // Defaults to 10.
	IncludeDays      bool
	InstanceTimezone *time.Location
}

// Playback holds recorded attributes beside the canonical song's catalog.
type Playback struct {
	ID                int64
	Track             CatalogItem
	OriginalTrackID   string
	Album             *CatalogItem
	PrimaryArtistID   string
	Artists           []PlaybackArtist
	PlayedAt          time.Time
	DurationMS        int64
	ArtistBlacklisted bool
}

type PlaybackArtist struct {
	ID   string
	Name string
}

type Elsewhere struct {
	Track         CatalogItem
	Album         CatalogItem
	OnlyElsewhere bool
	stats.Counts
}

type Detail struct {
	Item CatalogItem
	stats.Counts
	DistinctSongs int64
	PrimaryPlays  int64 // Artist details only.
	FeaturedPlays int64 // Artist details only.
	Dates         *DateRange
	Days          []stats.DailyListening
	First         *Playback
	Last          *Playback
	Recent        []Playback // Up to 11 song plays, newest first.
	TopSongs      []RankedItem
	TopAlbums     []RankedItem
	Elsewhere     []Elsewhere
}

type detailSelection struct {
	userID int64
	bounds
	kind       string
	itemID     int64
	firstTrack int64
	lastTrack  int64
}

func (query DetailQuery) validate() (bounds, error) {
	if !query.Kind.valid() || query.SpotifyID == "" || query.GroupLimit < 0 {
		return bounds{}, ErrInvalidQuery
	}
	return query.Scope.bounds()
}

func (query DetailQuery) selection(ctx context.Context, q *storedb.Queries, b bounds) (detailSelection, error) {
	id, err := catalogID(ctx, q, query.Kind, query.SpotifyID)
	d := detailSelection{
		userID: query.UserID, bounds: b, kind: string(query.Kind), itemID: id,
		firstTrack: math.MinInt64, lastTrack: math.MaxInt64,
	}
	if query.Kind == Song {
		d.firstTrack, d.lastTrack = id, id
	}
	return d, err
}

// Detail includes artist-blacklisted plays and excludes removed plays. Artist
// details match each listen's ordered credits, including features. An existing
// catalog item without matching plays has a nil Dates field. A missing catalog
// item returns sql.ErrNoRows.
func (r *Repository) Detail(ctx context.Context, query DetailQuery) (Detail, error) {
	b, err := query.validate()
	if err != nil {
		return Detail{}, err
	}
	limit := query.GroupLimit
	if limit == 0 {
		limit = 10
	}

	var out Detail
	err = r.store.ReadStats(ctx, func(q *storedb.Queries) error {
		d, err := query.selection(ctx, q, b)
		if err != nil {
			return err
		}
		catalog := newCatalogReader(ctx, q)
		out.Item, err = catalog.item(query.Kind, d.itemID)
		if err != nil {
			return err
		}
		counts, err := q.GetStatsDetailCounts(ctx, storedb.GetStatsDetailCountsParams{
			UserID: d.userID, Kind: d.kind, ItemID: d.itemID,
			FirstMS: d.firstMS, LastMS: d.lastMS, FirstTrackID: d.firstTrack, LastTrackID: d.lastTrack,
		})
		if err != nil {
			return err
		}
		out.Counts = stats.Counts{Plays: counts.Plays, DurationMS: counts.DurationMS}
		out.DistinctSongs = counts.DistinctSongs
		out.Dates = timestamps(counts.Plays, counts.FirstPlayedAtMS, counts.LastPlayedAtMS)
		if query.Kind == Artist {
			out.PrimaryPlays, out.FeaturedPlays = counts.PrimaryPlays, counts.Plays-counts.PrimaryPlays
		}
		if counts.Plays != 0 {
			if query.IncludeDays {
				out.Days, err = d.days(ctx, q, query.InstanceTimezone)
				if err != nil {
					return err
				}
			}
			if err := d.loadPlayback(catalog, &out, counts); err != nil {
				return err
			}
			if query.Kind != Song {
				out.TopSongs, err = d.groups(catalog, Song, limit)
				if err != nil {
					return err
				}
			}
			if query.Kind != Album {
				out.TopAlbums, err = d.groups(catalog, Album, limit)
				if err != nil {
					return err
				}
			}
		}

		if query.Kind == Album {
			out.Elsewhere, err = d.elsewhere(catalog)
		}
		return err
	})
	if err != nil {
		return Detail{}, fmt.Errorf("read %s detail: %w", query.Kind, err)
	}
	return out, nil
}

func (d detailSelection) days(ctx context.Context, q *storedb.Queries, instanceTimezone *time.Location) ([]stats.DailyListening, error) {
	settings, err := q.GetUserSettings(ctx, d.userID)
	if err != nil {
		return nil, err
	}
	loc, err := listeningTimezone(settings.Timezone.String, instanceTimezone)
	if err != nil {
		return nil, err
	}
	totals := make(map[stats.Day]stats.Counts)
	args := storedb.GetStatsDetailCountsParams{
		UserID: d.userID, Kind: d.kind, ItemID: d.itemID, FirstMS: d.firstMS, LastMS: d.lastMS,
		FirstTrackID: d.firstTrack, LastTrackID: d.lastTrack,
	}
	err = q.StreamStatsDetailListens(ctx, args, func(playedAtMS, durationMS int64) {
		day := stats.LocalDay(time.UnixMilli(playedAtMS), loc)
		counts := totals[day]
		counts.Plays++
		counts.DurationMS += durationMS
		totals[day] = counts
	})
	if err != nil {
		return nil, err
	}
	days := make([]stats.DailyListening, 0, len(totals))
	for _, day := range slices.Sorted(maps.Keys(totals)) {
		days = append(days, stats.DailyListening{Day: day, Counts: totals[day]})
	}
	return days, nil
}

func (d detailSelection) groups(c *catalogReader, kind ItemKind, limit int) ([]RankedItem, error) {
	rows, err := c.q.ListStatsDetailGroups(c.ctx, storedb.ListStatsDetailGroupsParams{
		UserID: d.userID, Kind: d.kind, ItemID: d.itemID, GroupKind: string(kind), PageSize: int64(limit),
		FirstMS: d.firstMS, LastMS: d.lastMS, FirstTrackID: d.firstTrack, LastTrackID: d.lastTrack,
	})
	if err != nil {
		return nil, err
	}
	items := make([]RankedItem, 0, len(rows))
	for _, row := range rows {
		item, err := c.ranked(kind, row.ItemID, row.Plays, row.DurationMS, row.DistinctSongs)
		if err != nil {
			return nil, err
		}
		items = append(items, item)
	}
	return items, nil
}

func (d detailSelection) loadPlayback(c *catalogReader, out *Detail, counts storedb.GetStatsDetailCountsRow) error {
	args := storedb.ListStatsDetailListensParams{
		UserID: d.userID, Kind: d.kind, ItemID: d.itemID, FirstTrackID: d.firstTrack, LastTrackID: d.lastTrack,
		FirstMS: counts.FirstPlayedAtMS, LastMS: counts.FirstPlayedAtMS, OldestTie: true,
	}
	first, err := c.q.ListStatsDetailListens(c.ctx, args)
	if err != nil {
		return err
	}
	args.FirstMS, args.LastMS, args.OldestTie = counts.LastPlayedAtMS, counts.LastPlayedAtMS, false
	var newest []storedb.ListStatsDetailListensRow
	if d.kind == string(Song) {
		rows, err := c.q.ListStatsRecentSongListens(c.ctx, storedb.ListStatsRecentSongListensParams{
			UserID: d.userID, TrackID: d.itemID, FirstMS: d.firstMS, LastMS: d.lastMS,
		})
		if err != nil {
			return err
		}
		for _, row := range rows {
			newest = append(newest, storedb.ListStatsDetailListensRow(row))
		}
	} else {
		newest, err = c.q.ListStatsDetailListens(c.ctx, args)
		if err != nil {
			return err
		}
	}
	if len(first) == 0 || len(newest) == 0 {
		return fmt.Errorf("stats detail has %d plays but no playback bounds", counts.Plays)
	}

	plays, err := c.playbacks(append(first, newest...))
	if err != nil {
		return err
	}
	out.First, out.Last = &plays[0], &plays[1]
	if d.kind == string(Song) {
		out.Recent = plays[1:]
	}
	return nil
}

func (c *catalogReader) playbacks(rows []storedb.ListStatsDetailListensRow) ([]Playback, error) {
	out := make([]Playback, 0, len(rows))
	for batch := range slices.Chunk(rows, 500) {
		ids := make([]int64, 0, len(batch))
		for _, row := range batch {
			ids = append(ids, row.ID)
		}
		credits, err := c.q.ListListenArtists(c.ctx, ids)
		if err != nil {
			return nil, err
		}
		byListen := make(map[int64][]PlaybackArtist, len(batch))
		for _, credit := range credits {
			byListen[credit.ListenID] = append(byListen[credit.ListenID], PlaybackArtist{credit.SpotifyID, credit.Name})
		}
		for _, row := range batch {
			play, err := c.playback(row, byListen[row.ID])
			if err != nil {
				return nil, err
			}
			out = append(out, play)
		}
	}
	return out, nil
}

func (c *catalogReader) playback(row storedb.ListStatsDetailListensRow, artists []PlaybackArtist) (Playback, error) {
	out := Playback{
		ID: row.ID, PlayedAt: time.UnixMilli(row.PlayedAtMS).UTC(), DurationMS: row.DurationMS,
		ArtistBlacklisted: row.ArtistBlacklisted, Artists: artists,
	}
	var err error
	out.Track, err = c.item(Song, row.TrackID)
	if err != nil {
		return Playback{}, err
	}
	out.OriginalTrackID = out.Track.ID
	if row.OriginalTrackID != row.TrackID {
		original, err := c.q.GetTrack(c.ctx, row.OriginalTrackID)
		if err != nil {
			return Playback{}, err
		}
		out.OriginalTrackID = original.SpotifyID
	}
	if row.AlbumID.Valid {
		album, err := c.item(Album, row.AlbumID.Int64)
		if err != nil {
			return Playback{}, err
		}
		out.Album = &album
	}
	if row.PrimaryArtistID.Valid {
		artist, err := c.item(Artist, row.PrimaryArtistID.Int64)
		if err != nil {
			return Playback{}, err
		}
		out.PrimaryArtistID = artist.ID
	}
	return out, nil
}

func (d detailSelection) elsewhere(c *catalogReader) ([]Elsewhere, error) {
	rows, err := c.q.ListStatsAlbumElsewhere(c.ctx, storedb.ListStatsAlbumElsewhereParams{
		UserID: d.userID, FirstMS: d.firstMS, LastMS: d.lastMS, TargetAlbumID: sql.NullInt64{Int64: d.itemID, Valid: true},
	})
	if err != nil {
		return nil, err
	}
	out := make([]Elsewhere, 0, len(rows))
	for _, row := range rows {
		track, err := c.item(Song, row.TrackID)
		if err != nil {
			return nil, err
		}
		album, err := c.item(Album, row.AlbumID)
		if err != nil {
			return nil, err
		}
		out = append(out, Elsewhere{
			Track: track, Album: album, OnlyElsewhere: row.OnlyElsewhere,
			Counts: stats.Counts{Plays: row.Plays, DurationMS: row.DurationMS},
		})
	}
	return out, nil
}

type RankNeighbor struct {
	SpotifyID string
	Position  int64
	Plays     int64
}

type DetailRank struct {
	Position   int64
	Population int64
	Neighbors  []RankNeighbor
}

// DetailRank compares plays in the same non-removed population. Artists rank
// by primary credits only. An item without a rank returns nil.
func (r *Repository) DetailRank(ctx context.Context, query DetailQuery) (*DetailRank, error) {
	b, err := query.validate()
	if err != nil {
		return nil, err
	}
	var out *DetailRank
	err = r.store.ReadStats(ctx, func(q *storedb.Queries) error {
		d, err := query.selection(ctx, q, b)
		if err != nil {
			return err
		}
		rows, err := q.ListStatsDetailRank(ctx, storedb.ListStatsDetailRankParams{
			UserID: d.userID, FirstMS: d.firstMS, LastMS: d.lastMS, Kind: d.kind, ItemID: d.itemID,
		})
		if err != nil || len(rows) == 0 {
			return err
		}
		out = &DetailRank{Position: rows[0].TargetPosition, Population: rows[0].Population}
		for _, row := range rows {
			out.Neighbors = append(out.Neighbors, RankNeighbor{row.SpotifyID, row.Position, row.Plays})
		}
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("read %s detail rank: %w", query.Kind, err)
	}
	return out, nil
}
