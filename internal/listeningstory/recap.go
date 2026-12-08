package listeningstory

import (
	"context"
	"iter"
	"strconv"
	"time"

	"github.com/Kirari04/your_spotify/internal/stats"
	"github.com/Kirari04/your_spotify/internal/storage/storedb"
)

const (
	recapTop         = 30
	recapRanked      = 500
	recapDroppedFrom = 20
)

type AnnualPeriod struct {
	Start time.Time
	End   time.Time
}

type AnnualWindow struct {
	Year     int
	SoFar    bool
	Current  AnnualPeriod
	Previous AnnualPeriod
}

// RecapWindow uses local calendar years in now's location. The current year
// is compared up to the same local date and time a year earlier, clamped to
// February 28 in a non-leap year.
func RecapWindow(year int, now time.Time) (AnnualWindow, error) {
	if year < 1 || year > 9999 || year > now.Year() {
		return AnnualWindow{}, ErrInvalidQuery
	}
	loc := now.Location()
	january := func(year int) time.Time {
		return recapLocalTime(time.Date(year, time.January, 1, 0, 0, 0, 0, time.UTC), loc)
	}
	out := AnnualWindow{
		Year: year, SoFar: year == now.Year(),
		Current:  AnnualPeriod{january(year), january(year + 1)},
		Previous: AnnualPeriod{january(year - 1), january(year)},
	}
	if out.SoFar {
		out.Current.End = now
		monthEnd := time.Date(year-1, now.Month()+1, 0, 0, 0, 0, 0, time.UTC).Day()
		wall := time.Date(year-1, now.Month(), min(now.Day(), monthEnd),
			now.Hour(), now.Minute(), now.Second(), now.Nanosecond(), time.UTC)
		out.Previous.End = recapLocalTime(wall, loc)
	}
	return out, nil
}

// Interpret the wall clock like JavaScript Date, using the earlier instant
// in a repeated hour and advancing by the gap when the clock skips it.
func recapLocalTime(wall time.Time, loc *time.Location) time.Time {
	_, before := wall.Add(-36 * time.Hour).In(loc).Zone()
	_, after := wall.Add(36 * time.Hour).In(loc).Zone()
	first := wall.Add(-time.Duration(before) * time.Second).In(loc)
	second := wall.Add(-time.Duration(after) * time.Second).In(loc)
	_, firstOffset := first.Zone()
	_, secondOffset := second.Zone()
	if secondOffset == after && (firstOffset != before || second.Before(first)) {
		return second
	}
	return first
}

type RecapItem struct {
	ID string
	stats.Counts
}

type RankMove struct {
	Item   RecapItem
	Rank   int
	Before int // Zero when the item was outside the previous top 500.
}

type DroppedItem struct {
	Item   RecapItem
	Before int
}

type RankChanges struct {
	Current []RankMove
	Dropped []DroppedItem
}

type RecapResult struct {
	Window         AnnualWindow
	Current        stats.ListeningOverview
	Previous       stats.ListeningOverview
	DurationChange *int
	GoldenHour     *int
	Rhythm         ListeningRhythm
	Tracks         RankChanges
	Artists        RankChanges
	Albums         []RecapItem
}

// Recap compares listening overviews and ranked songs and primary artists
// over a pair of years in one read snapshot. The user's preferred metric
// applies to rankings. Current and previous windows use strict bounds like
// the legacy stats queries.
func (r *Repository) Recap(ctx context.Context, opts Options, year int) (RecapResult, error) {
	return r.RecapWithLimit(ctx, opts, year, recapTop)
}

// RecapWithLimit also serves the full change lists, whose dropped ranks
// compare against the larger current ranking.
func (r *Repository) RecapWithLimit(ctx context.Context, opts Options, year, limit int) (RecapResult, error) {
	if limit <= 0 || limit > recapRanked {
		return RecapResult{}, ErrInvalidQuery
	}
	var out RecapResult
	err := r.read(ctx, opts, func(q *storedb.Queries, c calendar) error {
		window, err := RecapWindow(year, c.now)
		if err != nil {
			return err
		}
		out.Window = window
		out.Current, err = recapOverview(ctx, q, opts.UserID, window.Current)
		if err != nil {
			return err
		}
		out.Previous, err = recapOverview(ctx, q, opts.UserID, window.Previous)
		if err != nil {
			return err
		}
		if out.Previous.Plays > 0 {
			change := PercentChange(out.Previous.DurationMS, out.Current.DurationMS)
			out.DurationChange = &change
		}
		if out.Current.DurationMS > 0 {
			hour := goldenHour(out.Current.Heatmap)
			out.GoldenHour = &hour
		}
		out.Rhythm = listeningRhythm(out.Current, out.Previous)
		changes := func(kind string) (RankChanges, error) {
			current, err := recapTopItems(ctx, q, opts.UserID, window.Current, kind, c.metric, int64(limit))
			if err != nil {
				return RankChanges{}, err
			}
			previous, err := recapTopItems(ctx, q, opts.UserID, window.Previous, kind, c.metric, recapRanked)
			if err != nil {
				return RankChanges{}, err
			}
			return rankChangesLimit(current, previous, limit), nil
		}
		out.Tracks, err = changes("song")
		if err != nil {
			return err
		}
		out.Artists, err = changes("artist")
		if err != nil {
			return err
		}
		out.Albums, err = recapTopItems(ctx, q, opts.UserID, window.Current, "album", c.metric, 5)
		return err
	})
	if err != nil {
		return RecapResult{}, err
	}
	return out, nil
}

func (p AnnualPeriod) bounds() (int64, int64) {
	last := p.End.UnixMilli()
	if p.End.Nanosecond()%int(time.Millisecond) == 0 {
		last--
	}
	return p.Start.UnixMilli() + 1, last
}

func recapOverview(ctx context.Context, q *storedb.Queries, userID int64, period AnnualPeriod) (stats.ListeningOverview, error) {
	first, last := period.bounds()
	var scanErr error
	missingArtist := false
	keys := make(map[int64]string)
	key := func(id int64) string {
		if id == 0 {
			return ""
		}
		if value, ok := keys[id]; ok {
			return value
		}
		value := strconv.FormatInt(id, 10)
		keys[id] = value
		return value
	}
	listens := iter.Seq[stats.Listen](func(yield func(stats.Listen) bool) {
		scanErr = q.StreamVisibleStatsListens(ctx, userID, first, last, func(row storedb.StatsListenRow) bool {
			missingArtist = missingArtist || !row.PrimaryArtistID.Valid
			return yield(stats.Listen{
				PlayedAt: time.UnixMilli(row.PlayedAtMS), DurationMS: row.DurationMS,
				TrackID: key(row.TrackID), AlbumID: key(row.AlbumID.Int64), PrimaryArtistID: key(row.PrimaryArtistID.Int64),
			})
		})
	})
	overview := stats.SummarizeListeningSeq(listens, period.Start.Location(), period.End)
	if missingArtist {
		overview.DistinctArtists--
	}
	return overview, scanErr
}

func recapTopItems(ctx context.Context, q *storedb.Queries, userID int64, period AnnualPeriod, kind, metric string, limit int64) ([]RecapItem, error) {
	first, last := period.bounds()
	rows, err := q.ListStatsTopItems(ctx, storedb.ListStatsTopItemsParams{
		UserID: userID, FirstMS: first, LastMS: last, Kind: kind, Metric: metric, PageSize: limit,
	})
	if err != nil {
		return nil, err
	}
	var out []RecapItem
	for _, row := range rows {
		out = append(out, RecapItem{row.SpotifyID, stats.Counts{Plays: row.Plays, DurationMS: row.DurationMS}})
	}
	return out, nil
}

func rankChanges(current, previous []RecapItem) RankChanges {
	return rankChangesLimit(current, previous, recapTop)
}

func rankChangesLimit(current, previous []RecapItem, limit int) RankChanges {
	before := make(map[string]int, len(previous))
	for i, item := range previous[:min(recapRanked, len(previous))] {
		before[item.ID] = i + 1
	}
	now := make(map[string]bool, len(current))
	var out RankChanges
	for i, item := range current[:min(limit, len(current))] {
		out.Current = append(out.Current, RankMove{item, i + 1, before[item.ID]})
		now[item.ID] = true
	}
	for i, item := range previous[:min(recapDroppedFrom, len(previous))] {
		if !now[item.ID] {
			out.Dropped = append(out.Dropped, DroppedItem{item, i + 1})
		}
	}
	return out
}

func goldenHour(heatmap []stats.HeatmapCell) int {
	var hours [24]int64
	for _, cell := range heatmap {
		hours[cell.Hour] += cell.DurationMS
	}
	best := 0
	for hour, duration := range hours {
		if duration > hours[best] {
			best = hour
		}
	}
	return best
}

// PercentChange truncates towards zero, including for decreases.
func PercentChange(old, current int64) int {
	if old == current {
		return 0
	}
	if old == 0 {
		return 100
	}
	return int(float64(current-old) * 100 / float64(old))
}
