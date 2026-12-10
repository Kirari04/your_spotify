package readstats

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"time"

	"github.com/Kirari04/your_spotify/internal/albumtracks"
	"github.com/Kirari04/your_spotify/internal/stats"
	"github.com/Kirari04/your_spotify/internal/storage/storedb"
)

type DetailQuery struct {
	Scope
	Kind             ItemKind
	SpotifyID        string
	GroupLimit       int // Defaults to 10.
	IncludeDays      bool
	IncludeRank      bool
	IncludeRecent    bool
	SummaryOnly      bool // Skip playback, TopAlbums and Elsewhere.
	RequireHistory   bool // Hide items without qualifying plays in the user's full history.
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
	Rank          *DetailRank
}

type detailSelection struct {
	userID int64
	bounds
	kind   ItemKind
	itemID int64
}

func (query DetailQuery) validate() (bounds, error) {
	if !query.Kind.valid() || query.SpotifyID == "" || query.GroupLimit < 0 {
		return bounds{}, ErrInvalidQuery
	}
	return query.Scope.bounds()
}

func (query DetailQuery) selection(ctx context.Context, q *storedb.Queries, b bounds) (detailSelection, error) {
	id, err := catalogID(ctx, q, query.Kind, query.SpotifyID)
	return detailSelection{userID: query.UserID, bounds: b, kind: query.Kind, itemID: id}, err
}

func (d detailSelection) scope() storedb.StatsDetailScope {
	return storedb.StatsDetailScope{
		UserID: d.userID, ItemID: d.itemID, Kind: string(d.kind), FirstMS: d.firstMS, LastMS: d.lastMS,
	}
}

// Detail includes artist-blacklisted plays and excludes removed plays. Artist
// details match each listen's ordered credits, including features, and its
// recorded primary artist when the credits leave it out. An existing
// catalog item without matching plays has a nil Dates field. A missing catalog
// item returns sql.ErrNoRows, as does an item without qualifying history when
// RequireHistory is enabled.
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
	err = r.readStats(ctx, func(q *storedb.Queries) error {
		d, err := query.selection(ctx, q, b)
		if err != nil {
			return err
		}
		counts, err := q.GetStatsDetailCounts(ctx, d.scope())
		if err != nil {
			return err
		}
		if query.RequireHistory && counts.Plays == 0 {
			if query.Period == (Period{}) {
				return sql.ErrNoRows
			}
			exists, err := d.hasHistory(ctx, q)
			if err != nil {
				return err
			}
			if !exists {
				return sql.ErrNoRows
			}
		}

		catalog := newCatalogReader(ctx, q)
		out.Item, err = catalog.item(query.Kind, d.itemID)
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
			if !query.SummaryOnly {
				if err := d.loadPlayback(catalog, &out, counts, query.IncludeRecent); err != nil {
					return err
				}
			}
			if query.IncludeRank {
				out.Rank, err = d.rank(ctx, q)
				if err != nil {
					return err
				}
			}
			if query.Kind != Song {
				out.TopSongs, err = d.groups(catalog, Song, limit)
				if err != nil {
					return err
				}
			}
			if !query.SummaryOnly && query.Kind != Album {
				out.TopAlbums, err = d.groups(catalog, Album, limit)
				if err != nil {
					return err
				}
			}
		}

		if !query.SummaryOnly && query.Kind == Album {
			out.Elsewhere, err = d.elsewhere(catalog)
		}
		return err
	})
	if err != nil {
		return Detail{}, fmt.Errorf("read %s detail: %w", query.Kind, err)
	}
	return out, nil
}

func (d detailSelection) hasHistory(ctx context.Context, q *storedb.Queries) (bool, error) {
	allTime := d.scope()
	allBounds, _ := (Period{}).bounds()
	allTime.FirstMS, allTime.LastMS = allBounds.firstMS, allBounds.lastMS
	return q.HasStatsDetailListens(ctx, allTime)
}

func (d detailSelection) days(ctx context.Context, q *storedb.Queries, instanceTimezone *time.Location) ([]stats.DailyListening, error) {
	settings, err := q.GetUserSettings(ctx, d.userID)
	if err != nil {
		return nil, err
	}
	loc, err := ListeningTimezone(settings.Timezone.String, instanceTimezone)
	if err != nil {
		return nil, err
	}
	totals := make(map[stats.Day]stats.Counts)
	err = q.StreamStatsDetailListens(ctx, d.scope(), func(playedAtMS, durationMS int64) {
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
	rows, err := c.q.ListStatsDetailGroups(c.ctx, d.scope(), string(kind), int64(limit))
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

func (d detailSelection) loadPlayback(c *catalogReader, out *Detail, counts storedb.StatsDetailCounts, recent bool) error {
	args := d.scope()
	args.FirstMS, args.LastMS = counts.FirstPlayedAtMS, counts.FirstPlayedAtMS
	first, err := c.q.ListStatsDetailPlayback(c.ctx, args, true, 1)
	if err != nil {
		return err
	}
	args.FirstMS, args.LastMS = counts.LastPlayedAtMS, counts.LastPlayedAtMS
	limit := int64(1)
	if d.kind == Song || recent {
		args = d.scope()
		limit = 11
	}
	newest, err := c.q.ListStatsDetailPlayback(c.ctx, args, false, limit)
	if err != nil {
		return err
	}
	if len(first) == 0 || len(newest) == 0 {
		return fmt.Errorf("stats detail has %d plays but no playback bounds", counts.Plays)
	}

	plays, err := c.playbacks(append(first, newest...))
	if err != nil {
		return err
	}
	out.First, out.Last = &plays[0], &plays[1]
	if d.kind == Song || recent {
		out.Recent = plays[1:]
	}
	return nil
}

func (c *catalogReader) playbacks(rows []storedb.StatsPlaybackRow) ([]Playback, error) {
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

func (c *catalogReader) playback(row storedb.StatsPlaybackRow, artists []PlaybackArtist) (Playback, error) {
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
	recordings := []int64{}
	tracklist, err := c.q.GetAlbumTracklist(c.ctx, d.itemID)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return nil, err
	}
	if err == nil {
		entries, err := albumtracks.Parse(tracklist.EntriesJSON)
		if err != nil {
			return nil, err
		}
		matches, err := albumtracks.Resolve(c.ctx, c.q, entries)
		if err != nil {
			return nil, err
		}
		recordings = slices.AppendSeq(recordings, maps.Values(matches))
	}
	payload, err := json.Marshal(recordings)
	if err != nil {
		return nil, err
	}
	rows, err := c.q.ListStatsAlbumElsewhere(c.ctx, storedb.ListStatsAlbumElsewhereParams{
		UserID: d.userID, FirstMS: d.firstMS, LastMS: d.lastMS, TargetAlbumID: sql.NullInt64{Int64: d.itemID, Valid: true},
		TracklistRecordings: string(payload),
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
	Name      string
	Position  int64
	Plays     int64
}

type DetailRank struct {
	Position   int64
	Population int64
	Neighbors  []RankNeighbor
}

// DetailRank compares plays in the same non-removed population. Artists rank
// by every listen that credits them or records them as primary artist, as
// their detail counts do. An item without a rank returns nil.
func (r *Repository) DetailRank(ctx context.Context, query DetailQuery) (*DetailRank, error) {
	b, err := query.validate()
	if err != nil {
		return nil, err
	}
	var out *DetailRank
	err = r.readStats(ctx, func(q *storedb.Queries) error {
		d, err := query.selection(ctx, q, b)
		if err != nil {
			return err
		}
		out, err = d.rank(ctx, q)
		return err
	})
	if err != nil {
		return nil, fmt.Errorf("read %s detail rank: %w", query.Kind, err)
	}
	return out, nil
}

func (d detailSelection) rank(ctx context.Context, q *storedb.Queries) (*DetailRank, error) {
	rows, err := q.ListStatsDetailRank(ctx, storedb.ListStatsDetailRankParams{
		UserID: d.userID, FirstMS: d.firstMS, LastMS: d.lastMS, Kind: string(d.kind), ItemID: d.itemID,
	})
	if err != nil || len(rows) == 0 {
		return nil, err
	}
	out := &DetailRank{Position: rows[0].TargetPosition, Population: rows[0].Population}
	for _, row := range rows {
		out.Neighbors = append(out.Neighbors, RankNeighbor{
			SpotifyID: row.SpotifyID, Name: row.Name, Position: row.Position, Plays: row.Plays,
		})
	}
	return out, nil
}

// ItemHistory returns recorded playback in descending date and ID order.
func (r *Repository) ItemHistory(ctx context.Context, query DetailQuery, limit int, before *storedb.StatsPlaybackPosition) ([]Playback, error) {
	b, err := query.validate()
	if err != nil {
		return nil, err
	}
	var plays []Playback
	err = r.readStats(ctx, func(q *storedb.Queries) error {
		d, err := query.selection(ctx, q, b)
		if err != nil {
			return err
		}
		rows, err := q.PageStatsDetailPlayback(ctx, d.scope(), int64(limit), before)
		if err != nil {
			return err
		}
		plays, err = newCatalogReader(ctx, q).playbacks(rows)
		return err
	})
	return plays, err
}
