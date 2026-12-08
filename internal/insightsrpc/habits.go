package insightsrpc

import (
	"cmp"
	"context"
	"iter"
	"maps"
	"math"
	"slices"
	"time"

	v1 "github.com/Kirari04/your_spotify/internal/gen/yourspotify/v1"
	"github.com/Kirari04/your_spotify/internal/readstats"
	"github.com/Kirari04/your_spotify/internal/stats"
	"github.com/Kirari04/your_spotify/internal/storage/storedb"
	"google.golang.org/protobuf/types/known/timestamppb"
)

const sessionPlayLimit = 50

func (svc *Service) GetHabits(ctx context.Context, req *v1.GetHabitsRequest) (*v1.GetHabitsResponse, error) {
	return readInsight(ctx, svc, "habits", func(s snapshot) (*v1.GetHabitsResponse, error) {
		p, err := periodFor(req.GetPeriod())
		if err != nil {
			return nil, err
		}
		step, err := stepFor(req.GetStep(), v1.InsightStep_INSIGHT_STEP_MONTH)
		if err != nil {
			return nil, err
		}
		loc := s.opts.Now.Location()
		limit := limitFor(req.GetLimit())
		options := readstats.OverviewOptions{Size: readstats.Day, Now: s.opts.Now, InstanceTimezone: loc, SessionLimit: min(50, limit)}
		data, err := s.stats.Overview(s.ctx, s.scope(p), options)
		if err != nil {
			return nil, err
		}
		usual := data
		all, err := periodFor(&v1.ListeningPeriod{Start: timestamppb.New(time.Unix(0, 0)), End: timestamppb.New(s.opts.Now)})
		if err != nil {
			return nil, err
		}
		if p.firstMS != all.firstMS || p.lastMS != all.lastMS {
			options.SessionLimit = 0
			usual, err = s.stats.Overview(s.ctx, s.scope(all), options)
			if err != nil {
				return nil, err
			}
		}
		weekStart := (int(s.settings.WeekStartsOn)+6)%7 + 1
		out := &v1.GetHabitsResponse{
			Overview: overview(data.ListeningOverview, data.Timezone), Usual: overview(usual.ListeningOverview, usual.Timezone),
			WeekStartsOn:         uint32(weekStart),
			PlaysPerListenedHour: data.Clump, UsualPlaysPerListenedHour: usual.Clump,
			LongestStreak: formatStreak(data.Streaks.Longest),
		}
		out.Sessions, err = s.sessionPreviews(p, data.Sessions)
		if err != nil {
			return nil, err
		}
		parts := [4]struct {
			total   stats.Counts
			tracks  map[int64]stats.Counts
			artists map[int64]stats.Counts
		}{}
		for i := range parts {
			parts[i].tracks = make(map[int64]stats.Counts)
			parts[i].artists = make(map[int64]stats.Counts)
		}
		type variety struct {
			tracks, artists map[int64]struct{}
			plays           uint64
		}
		buckets := make(map[stats.Day]*variety)
		err = s.q.StreamVisibleStatsListens(s.ctx, s.opts.UserID, p.firstMS, p.lastMS, func(row storedb.StatsListenRow) bool {
			local := time.UnixMilli(row.PlayedAtMS).In(loc)
			part := &parts[dayPart(local.Hour())-1]
			part.total = addPlay(part.total, row.DurationMS)
			addRank(part.tracks, row.TrackID, row.DurationMS)
			addRank(part.artists, row.PrimaryArtistID.Int64, row.DurationMS)

			day := s.stepDay(local, step)
			bucket := buckets[day]
			if bucket == nil {
				bucket = &variety{tracks: make(map[int64]struct{}), artists: make(map[int64]struct{})}
				buckets[day] = bucket
			}
			bucket.plays++
			bucket.tracks[row.TrackID] = struct{}{}
			bucket.artists[row.PrimaryArtistID.Int64] = struct{}{}
			return true
		})
		if err != nil {
			return nil, err
		}
		for i, part := range parts {
			if part.total.Plays == 0 {
				continue
			}
			tracks, err := s.ranksByKey(readstats.Song, part.tracks, limit, s.score)
			if err != nil {
				return nil, err
			}
			artists, err := s.ranksByKey(readstats.Artist, part.artists, limit, s.score)
			if err != nil {
				return nil, err
			}
			out.DayParts = append(out.DayParts, &v1.DayPartRanking{
				Part: v1.DayPart(i + 1), Total: total(part.total), Tracks: tracks, Artists: artists,
			})
		}
		for _, day := range slices.Sorted(maps.Keys(buckets)) {
			bucket := buckets[day]
			out.Variety = append(out.Variety, &v1.VarietyStep{
				Date: day.String(), Listens: bucket.plays, DistinctTracks: uint64(len(bucket.tracks)), DistinctArtists: uint64(len(bucket.artists)),
			})
		}
		hookStep, err := s.hookStep(p, step)
		if err != nil {
			return nil, err
		}
		hooks, err := s.story.HookSummary(s.ctx, s.opts, timeOrZero(p.Start), timeOrZero(p.End), hookStep)
		if err != nil {
			return nil, err
		}
		out.Hooks = hookSummary(hooks)
		var scanErr error
		listens := iter.Seq[stats.Listen](func(yield func(stats.Listen) bool) {
			scanErr = s.q.StreamStoryListens(s.ctx, s.opts.UserID, math.MinInt64, p.lastMS, func(row storedb.StoryListenRow) {
				yield(stats.Listen{PlayedAt: time.UnixMilli(row.PlayedAtMS), TrackID: row.TrackID, PrimaryArtistID: row.ArtistID})
			})
		})
		start, end := timeOrZero(p.Start), timeOrZero(p.End)
		if p.Start == nil {
			start = time.Time{}
		}
		if p.End == nil {
			end = time.UnixMilli(253402300800000)
		}
		discoveries := stats.DiscoveriesSeq(listens, start, end, 0)
		out.NewTracks, out.NewArtists = uint64(discoveries.NewTracks), uint64(discoveries.NewArtists)
		return out, scanErr
	})
}

func (s snapshot) sessionPreviews(p period, sessions []stats.SessionSummary) ([]*v1.HabitSession, error) {
	var out []*v1.HabitSession
	for _, session := range sessions {
		end := session.Start.Add(time.Duration(session.ElapsedMS) * time.Millisecond)
		summary := &v1.ListeningSession{Start: timestamppb.New(session.Start), End: timestamppb.New(end), Total: total(session.Counts)}
		item := &v1.HabitSession{Summary: summary, ElapsedMs: uint64(session.ElapsedMS), PlaysTruncated: session.Plays > sessionPlayLimit}
		var rows []storedb.StatsListenRow
		err := s.q.StreamVisibleStatsListens(s.ctx, s.opts.UserID, session.Start.UnixMilli(), min(p.lastMS, end.UnixMilli()), func(row storedb.StatsListenRow) bool {
			rows = append(rows, row)
			return len(rows) < sessionPlayLimit
		})
		if err != nil {
			return nil, err
		}
		for _, row := range rows {
			track, err := s.catalog.ItemByKey(readstats.Song, row.TrackID)
			if err != nil {
				return nil, err
			}
			item.Plays = append(item.Plays, &v1.SessionPlay{
				PlayedAt: timestamp(row.PlayedAtMS), Track: ranked(track, stats.Counts{Plays: 1, DurationMS: row.DurationMS}), DurationMs: uint64(row.DurationMS),
			})
		}
		out = append(out, item)
	}
	return out, nil
}

func dayPart(hour int) v1.DayPart {
	switch {
	case hour >= 5 && hour < 11:
		return v1.DayPart_DAY_PART_MORNING
	case hour >= 11 && hour < 17:
		return v1.DayPart_DAY_PART_AFTERNOON
	case hour >= 17 && hour < 22:
		return v1.DayPart_DAY_PART_EVENING
	default:
		return v1.DayPart_DAY_PART_NIGHT
	}
}

func addPlay(counts stats.Counts, duration int64) stats.Counts {
	counts.Plays++
	counts.DurationMS += duration
	return counts
}

func addRank(ranks map[int64]stats.Counts, key, duration int64) {
	ranks[key] = addPlay(ranks[key], duration)
}

func (s snapshot) ranksByKey(kind readstats.ItemKind, counts map[int64]stats.Counts, limit int, score func(stats.Counts) int64) ([]*v1.RankedItem, error) {
	keys := slices.SortedFunc(maps.Keys(counts), func(a, b int64) int {
		return cmp.Or(cmp.Compare(score(counts[b]), score(counts[a])), cmp.Compare(a, b))
	})
	end := min(limit, len(keys))
	// Include any candidates tied at the cutoff without hydrating catalog
	// details for them. Spotify IDs give ranks stable ties across imports.
	tiedEnd := end
	for tiedEnd > 0 && tiedEnd < len(keys) && score(counts[keys[tiedEnd]]) == score(counts[keys[end-1]]) {
		tiedEnd++
	}
	keys = keys[:tiedEnd]
	if len(keys) > 1 {
		ids, err := s.q.StatsSpotifyIDs(s.ctx, string(kind), keys)
		if err != nil {
			return nil, err
		}
		slices.SortFunc(keys, func(a, b int64) int {
			return cmp.Or(cmp.Compare(score(counts[b]), score(counts[a])), cmp.Compare(ids[a], ids[b]))
		})
	}
	var out []*v1.RankedItem
	for _, key := range keys[:end] {
		if key == 0 {
			continue
		}
		item, err := s.catalog.ItemByKey(kind, key)
		if err != nil {
			return nil, err
		}
		rank := ranked(item, counts[key])
		rank.Score = float64(score(counts[key]))
		out = append(out, rank)
	}
	return out, nil
}
