package storedb

import (
	"context"
	"fmt"
)

type StatsDetailScope struct {
	UserID, ItemID  int64
	FirstMS, LastMS int64
	Kind            string
}

const songDetailListens = `
FROM listens AS l
WHERE l.user_id = ?1 AND l.track_id = ?2 AND l.played_at_ms BETWEEN ?3 AND ?4
  AND l.removed = FALSE`

const albumDetailListens = `
FROM listens AS l
WHERE l.user_id = ?1 AND l.album_id = ?2 AND l.played_at_ms BETWEEN ?3 AND ?4
  AND l.removed = FALSE`

// A recording can credit the same artist more than once. Keep the first
// matching credit as the representative, without changing recorded positions.
const artistDetailListens = `
FROM listen_artists AS credit
CROSS JOIN listens AS l ON l.id = credit.listen_id
WHERE credit.user_id = ?1 AND credit.artist_id = ?2 AND credit.played_at_ms BETWEEN ?3 AND ?4
  AND l.user_id = ?1 AND l.removed = FALSE
  AND NOT EXISTS (
      SELECT 1 FROM listen_artists AS earlier
      WHERE earlier.listen_id = credit.listen_id AND earlier.position < credit.position
        AND earlier.artist_id = credit.artist_id
  )`

// Reuse the same indexed selection for aggregates, calendar streaming and
// playback. Each kind has its own WHERE clause and all SQL fragments are fixed.
func (s StatsDetailScope) selection() (string, error) {
	switch s.Kind {
	case "song":
		return songDetailListens, nil
	case "album":
		return albumDetailListens, nil
	case "artist":
		return artistDetailListens, nil
	default:
		return "", fmt.Errorf("unknown stats detail kind %q", s.Kind)
	}
}

const statsDetailCounts = `
SELECT COUNT(*), CAST(COALESCE(SUM(l.duration_ms), 0) AS INTEGER),
       COUNT(DISTINCT l.track_id),
       CAST(COALESCE(SUM(l.primary_artist_id = ?2), 0) AS INTEGER),
       CAST(COALESCE(MIN(l.played_at_ms), 0) AS INTEGER),
       CAST(COALESCE(MAX(l.played_at_ms), 0) AS INTEGER)`

type StatsDetailCounts struct {
	Plays, DurationMS               int64
	DistinctSongs, PrimaryPlays     int64
	FirstPlayedAtMS, LastPlayedAtMS int64
}

func (q *Queries) GetStatsDetailCounts(ctx context.Context, args StatsDetailScope) (StatsDetailCounts, error) {
	var out StatsDetailCounts
	selection, err := args.selection()
	if err != nil {
		return out, err
	}
	err = q.db.QueryRowContext(ctx, statsDetailCounts+selection, args.UserID, args.ItemID, args.FirstMS, args.LastMS).
		Scan(&out.Plays, &out.DurationMS, &out.DistinctSongs, &out.PrimaryPlays, &out.FirstPlayedAtMS, &out.LastPlayedAtMS)
	return out, err
}

// HasStatsDetailListens stops at the first qualifying play.
func (q *Queries) HasStatsDetailListens(ctx context.Context, args StatsDetailScope) (bool, error) {
	selection, err := args.selection()
	if err != nil {
		return false, err
	}
	var exists bool
	err = q.db.QueryRowContext(ctx, "SELECT EXISTS (SELECT 1 "+selection+")", args.UserID, args.ItemID, args.FirstMS, args.LastMS).
		Scan(&exists)
	return exists, err
}

const streamStatsDetailListens = `SELECT l.played_at_ms, l.duration_ms`

func (q *Queries) StreamStatsDetailListens(ctx context.Context, args StatsDetailScope, yield func(playedAtMS, durationMS int64)) error {
	selection, err := args.selection()
	if err != nil {
		return err
	}
	return q.streamStatsTimes(ctx, streamStatsDetailListens+selection, yield, args.UserID, args.ItemID, args.FirstMS, args.LastMS)
}

func (q *Queries) StreamStatsComparisonListens(ctx context.Context, userID, firstMS, lastMS int64, yield func(playedAtMS, durationMS int64)) error {
	const query = `
SELECT played_at_ms, duration_ms
FROM listens
WHERE user_id = ? AND played_at_ms BETWEEN ? AND ? AND removed = FALSE`
	return q.streamStatsTimes(ctx, query, yield, userID, firstMS, lastMS)
}

func (q *Queries) streamStatsTimes(ctx context.Context, query string, yield func(playedAtMS, durationMS int64), args ...any) error {
	rows, err := q.db.QueryContext(ctx, query, args...)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var playedAtMS, durationMS int64
		if err := rows.Scan(&playedAtMS, &durationMS); err != nil {
			return err
		}
		yield(playedAtMS, durationMS)
	}
	return rows.Err()
}

const statsDetailPlayback = `
SELECT l.id, l.played_at_ms, l.duration_ms, l.track_id, l.original_track_id, l.album_id, l.primary_artist_id, l.artist_blacklisted`

type StatsPlaybackRow = ListStatsSessionListensRow
type StatsPlaybackPosition struct{ PlayedAtMS, ListenID int64 }

func (s StatsDetailScope) playbackQuery(oldest bool) (string, error) {
	return s.playbackPageQuery(oldest, false)
}

func (s StatsDetailScope) playbackPageQuery(oldest, before bool) (string, error) {
	selection, err := s.selection()
	if err != nil {
		return "", err
	}
	timestamp, id := "l.played_at_ms", "l.id"
	if s.Kind == "artist" {
		timestamp, id = "credit.played_at_ms", "credit.listen_id"
	}
	if before {
		selection += " AND (" + timestamp + ", " + id + ") < (?6, ?7)"
	}
	direction := " DESC"
	if oldest {
		direction = " ASC"
	}
	return statsDetailPlayback + selection + "\nORDER BY " + timestamp + direction + ", " + id + direction + "\nLIMIT ?5", nil
}

func (q *Queries) ListStatsDetailPlayback(ctx context.Context, args StatsDetailScope, oldest bool, limit int64) ([]StatsPlaybackRow, error) {
	return q.listStatsDetailPlayback(ctx, args, oldest, limit, nil)
}

func (q *Queries) PageStatsDetailPlayback(ctx context.Context, args StatsDetailScope, limit int64, before *StatsPlaybackPosition) ([]StatsPlaybackRow, error) {
	return q.listStatsDetailPlayback(ctx, args, false, limit, before)
}

func (q *Queries) listStatsDetailPlayback(ctx context.Context, args StatsDetailScope, oldest bool, limit int64, before *StatsPlaybackPosition) ([]StatsPlaybackRow, error) {
	query, err := args.playbackPageQuery(oldest, before != nil)
	if err != nil {
		return nil, err
	}
	values := []any{args.UserID, args.ItemID, args.FirstMS, args.LastMS, limit}
	if before != nil {
		values[3] = min(args.LastMS, before.PlayedAtMS)
		values = append(values, before.PlayedAtMS, before.ListenID)
	}
	rows, err := q.db.QueryContext(ctx, query, values...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]StatsPlaybackRow, 0)
	for rows.Next() {
		var r StatsPlaybackRow
		if err := rows.Scan(&r.ID, &r.PlayedAtMS, &r.DurationMS, &r.TrackID, &r.OriginalTrackID,
			&r.AlbumID, &r.PrimaryArtistID, &r.ArtistBlacklisted); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

const statsDetailGroupsStart = `
WITH counts AS (
    SELECT CASE ?5 WHEN 'song' THEN l.track_id ELSE l.album_id END AS group_id,
           COUNT(*) AS plays, CAST(SUM(l.duration_ms) AS INTEGER) AS duration_ms,
           COUNT(DISTINCT l.track_id) AS distinct_songs
`

const statsDetailGroupsEnd = `
    GROUP BY group_id
)
SELECT counts.group_id, counts.plays, counts.duration_ms, counts.distinct_songs
FROM counts
LEFT JOIN tracks ON ?5 = 'song' AND tracks.id = counts.group_id
LEFT JOIN albums ON ?5 = 'album' AND albums.id = counts.group_id
WHERE counts.group_id IS NOT NULL
ORDER BY counts.plays DESC, COALESCE(tracks.spotify_id, albums.spotify_id) COLLATE BINARY
LIMIT ?6`

type StatsDetailGroup struct {
	ItemID, Plays, DurationMS, DistinctSongs int64
}

func (q *Queries) ListStatsDetailGroups(ctx context.Context, args StatsDetailScope, groupKind string, limit int64) ([]StatsDetailGroup, error) {
	selection, err := args.selection()
	if err != nil {
		return nil, err
	}
	rows, err := q.db.QueryContext(ctx, statsDetailGroupsStart+selection+statsDetailGroupsEnd,
		args.UserID, args.ItemID, args.FirstMS, args.LastMS, groupKind, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]StatsDetailGroup, 0)
	for rows.Next() {
		var r StatsDetailGroup
		if err := rows.Scan(&r.ItemID, &r.Plays, &r.DurationMS, &r.DistinctSongs); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}
