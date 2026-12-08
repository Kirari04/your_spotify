package readstats

import (
	"cmp"
	"context"
	"fmt"
	"iter"
	"maps"
	"slices"
	"strconv"
	"time"
	_ "time/tzdata"

	"github.com/Kirari04/your_spotify/internal/stats"
	"github.com/Kirari04/your_spotify/internal/storage/storedb"
)

type BucketSize string

const (
	Hour  BucketSize = "hour"
	Day   BucketSize = "day"
	Week  BucketSize = "week"
	Month BucketSize = "month"
	Year  BucketSize = "year"
	All   BucketSize = "all"
)

const DefaultSessionGap = 10 * time.Minute

type OverviewOptions struct {
	Size              BucketSize // Defaults to Day.
	InstanceTimezone  *time.Location
	Now               time.Time                    // Defaults to the current time.
	SessionLimit      int                          // Include summaries of the longest sessions when positive.
	Observe           func(storedb.StatsListenRow) // Optional consumer of the same visible rows.
	CountCreditedOnly bool                         // Exclude missing primary artists from the distinct artist count.
}

// TimeBucket uses a civil date and wall-clock hour in the selected timezone.
// Hour is zero for coarser buckets. All uses a single bucket with no date.
type TimeBucket struct {
	Day  stats.Day
	Hour int
	stats.Counts
}

type Overview struct {
	stats.ListeningOverview
	Timeline []TimeBucket
	Timezone string
	Sessions []stats.SessionSummary
}

type bucketKey struct {
	day  stats.Day
	hour int
}

func (size BucketSize) key(local time.Time, weekStartsOn time.Weekday) bucketKey {
	year, month, day := local.Date()
	date := stats.DateDay(year, month, day)
	switch size {
	case Hour:
		return bucketKey{date, local.Hour()}
	case Week:
		return bucketKey{day: date.WeekStart(weekStartsOn)}
	case Month:
		return bucketKey{day: stats.DateDay(year, month, 1)}
	case Year:
		return bucketKey{day: stats.DateDay(year, time.January, 1)}
	case All:
		return bucketKey{}
	default:
		return bucketKey{day: date}
	}
}

// Overview computes the timeline and listening habits in the user's timezone.
// Heap usage scales with distinct catalog IDs and populated calendar buckets.
func (r *Repository) Overview(ctx context.Context, scope Scope, options OverviewOptions) (Overview, error) {
	b, err := scope.bounds()
	if err != nil {
		return Overview{}, err
	}
	switch options.Size {
	case "", Hour, Day, Week, Month, Year, All:
	default:
		return Overview{}, ErrInvalidQuery
	}

	var out Overview
	err = r.readStats(ctx, func(q *storedb.Queries) error {
		settings, err := q.GetUserSettings(ctx, scope.UserID)
		if err != nil {
			return err
		}
		loc, err := ListeningTimezone(settings.Timezone.String, options.InstanceTimezone)
		if err != nil {
			return err
		}

		asOf := options.Now
		if asOf.IsZero() {
			asOf = time.Now()
		}
		if scope.Period.End != nil && scope.Period.End.Before(asOf) {
			asOf = *scope.Period.End
		}

		out.Timezone = loc.String()
		buckets := make(map[bucketKey]stats.Counts)
		var scanErr error
		listens := streamListens(ctx, q, scope.UserID, b, true, options.Observe, &scanErr)
		sessions := stats.NewSessionRanking(DefaultSessionGap, options.SessionLimit)
		missingArtist := false
		out.ListeningOverview = stats.SummarizeListeningSeq(func(yield func(stats.Listen) bool) {
			for listen := range listens {
				if options.CountCreditedOnly && listen.PrimaryArtistID == "" {
					missingArtist = true
				}
				if options.SessionLimit > 0 {
					sessions.Add(listen)
				}
				if options.Size == Hour {
					addBucket(buckets, options.Size.key(listen.PlayedAt.In(loc), 0),
						stats.Counts{Plays: 1, DurationMS: listen.DurationMS})
				}
				if !yield(listen) {
					break
				}
			}
		}, loc, asOf)
		if scanErr != nil {
			return fmt.Errorf("stream overview listens: %w", scanErr)
		}
		if missingArtist {
			out.DistinctArtists--
		}
		out.Sessions = sessions.Finish()
		if options.Size != Hour {
			for _, daily := range out.Days {
				year, month, day := daily.Day.Date()
				localDate := time.Date(year, month, day, 0, 0, 0, 0, time.UTC)
				addBucket(buckets, options.Size.key(localDate, time.Weekday(settings.WeekStartsOn)), daily.Counts)
			}
		}
		for _, key := range slices.SortedFunc(maps.Keys(buckets), func(a, b bucketKey) int {
			return cmp.Or(cmp.Compare(a.day, b.day), cmp.Compare(a.hour, b.hour))
		}) {
			out.Timeline = append(out.Timeline, TimeBucket{Day: key.day, Hour: key.hour, Counts: buckets[key]})
		}
		return nil
	})
	if err != nil {
		return Overview{}, err
	}
	return out, nil
}

// ListeningTimezone resolves an owner preference, falling back to the instance timezone.
func ListeningTimezone(preference string, instance *time.Location) (*time.Location, error) {
	if preference != "" && preference != "Local" {
		if loc, err := time.LoadLocation(preference); err == nil {
			return loc, nil
		}
	}
	if instance != nil {
		return instance, nil
	}
	return time.LoadLocation("Europe/Paris")
}

func addBucket(buckets map[bucketKey]stats.Counts, key bucketKey, amount stats.Counts) {
	prev := buckets[key]
	buckets[key] = stats.Counts{Plays: prev.Plays + amount.Plays, DurationMS: prev.DurationMS + amount.DurationMS}
}

// streamListens uses compact database keys as opaque identity strings for the
// overview. Session ranking only needs timestamps and durations.
func streamListens(ctx context.Context, q *storedb.Queries, userID int64, b bounds, withIdentity bool, observe func(storedb.StatsListenRow), scanErr *error) iter.Seq[stats.Listen] {
	return func(yield func(stats.Listen) bool) {
		keys := make(map[int64]string)
		key := func(id int64) string {
			if value, ok := keys[id]; ok {
				return value
			}
			value := strconv.FormatInt(id, 10)
			keys[id] = value
			return value
		}
		*scanErr = q.StreamVisibleStatsListens(ctx, userID, b.firstMS, b.lastMS, func(row storedb.StatsListenRow) bool {
			if observe != nil {
				observe(row)
			}
			listen := stats.Listen{PlayedAt: time.UnixMilli(row.PlayedAtMS).UTC(), DurationMS: row.DurationMS}
			if withIdentity {
				listen.TrackID = key(row.TrackID)
				if row.AlbumID.Valid {
					listen.AlbumID = key(row.AlbumID.Int64)
				}
				if row.PrimaryArtistID.Valid {
					listen.PrimaryArtistID = key(row.PrimaryArtistID.Int64)
				}
			}
			return yield(listen)
		})
	}
}

type Session struct {
	Listens   []Playback
	ElapsedMS int64
}

// Sessions ranks visible sessions by elapsed time and enriches only their
// winning plays. Memory scales with the largest session and the result size.
func (r *Repository) Sessions(ctx context.Context, scope Scope, maxGap time.Duration, limit int) ([]Session, error) {
	b, err := scope.bounds()
	if err != nil {
		return nil, err
	}
	if maxGap < 0 || limit < 0 {
		return nil, ErrInvalidQuery
	}
	if limit == 0 {
		return nil, nil
	}

	var out []Session
	err = r.readStats(ctx, func(q *storedb.Queries) error {
		var scanErr error
		ranked := stats.LongestSessionsSeq(streamListens(ctx, q, scope.UserID, b, false, nil, &scanErr), maxGap, limit)
		if scanErr != nil {
			return fmt.Errorf("stream session listens: %w", scanErr)
		}
		catalog := newCatalogReader(ctx, q)
		for _, session := range ranked {
			first, last := session.Listens[0], session.Listens[len(session.Listens)-1]
			// A nonnegative gap threshold keeps all plays at the same timestamp
			// in one session, so replay can use inclusive timestamp bounds.
			rows, err := q.ListStatsSessionListens(ctx, storedb.ListStatsSessionListensParams{
				UserID: scope.UserID, FirstMS: first.PlayedAt.UnixMilli(), LastMS: last.PlayedAt.UnixMilli(),
			})
			if err != nil {
				return err
			}
			plays, err := catalog.playbacks(rows)
			if err != nil {
				return err
			}
			out = append(out, Session{Listens: plays, ElapsedMS: session.ElapsedMS})
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}
