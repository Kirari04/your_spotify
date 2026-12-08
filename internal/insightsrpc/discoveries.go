package insightsrpc

import (
	"cmp"
	"context"
	"maps"
	"math"
	"slices"
	"strings"
	"time"

	v1 "github.com/Kirari04/your_spotify/internal/gen/yourspotify/v1"
	"github.com/Kirari04/your_spotify/internal/listeningstory"
	"github.com/Kirari04/your_spotify/internal/readstats"
	"github.com/Kirari04/your_spotify/internal/stats"
	"github.com/Kirari04/your_spotify/internal/storage/storedb"
)

const dayMS = int64(24 * time.Hour / time.Millisecond)

func (svc *Service) GetDiscoveries(ctx context.Context, req *v1.GetDiscoveriesRequest) (*v1.GetDiscoveriesResponse, error) {
	return readInsight(ctx, svc, "discoveries", func(s snapshot) (*v1.GetDiscoveriesResponse, error) {
		p, err := periodFor(req.GetPeriod())
		if err != nil {
			return nil, err
		}
		step, err := stepFor(req.GetStep(), v1.InsightStep_INSIGHT_STEP_MONTH)
		if err != nil {
			return nil, err
		}
		limit := limitFor(req.GetLimit())
		out := &v1.GetDiscoveriesResponse{Timezone: s.opts.Now.Location().String()}
		out.Discoveries, err = s.discoveries(p, step, limit)
		if err != nil {
			return nil, err
		}
		start, end := timeOrZero(p.Start), timeOrZero(p.End)
		hookStep, err := s.hookStep(p, step)
		if err != nil {
			return nil, err
		}
		tracks, hooks, err := s.story.HooksAndSummary(s.ctx, s.opts, start, end, hookStep, limit)
		if err != nil {
			return nil, err
		}
		out.TrackPhases, err = s.phases(tracks, readstats.Song)
		if err != nil {
			return nil, err
		}
		artists, err := s.story.HookedArtists(s.ctx, s.opts, start, end, limit)
		if err != nil {
			return nil, err
		}
		out.ArtistPhases, err = s.phases(artists, readstats.Artist)
		out.Hooks = hookSummary(hooks)
		return out, err
	})
}

type discoveryRecord struct {
	id, firstRelated      string
	first, last, firstIn  int64
	lastBefore, before    int64
	inPeriod, total, late int64
	months                int
	lastMonth             listeningstory.Month
}

// Streams an owner's history in chronological order. Earlier listens
// establish first-heard and comeback dates, and later listens can show that a
// discovery stuck. Only selected-period listens contribute to period totals.
func (s snapshot) discoveries(p period, step readstats.BucketSize, limit int) (*v1.DiscoverySummary, error) {
	tracks := make(map[string]*discoveryRecord)
	artists := make(map[string]*discoveryRecord)
	steps := make(map[stats.Day]*v1.DiscoveryStep)
	loc := s.opts.Now.Location()
	record := func(records map[string]*discoveryRecord, id, firstRelated string, at int64, local time.Time) *discoveryRecord {
		entry := records[id]
		if entry == nil {
			entry = &discoveryRecord{id: id, first: at, firstRelated: firstRelated}
			records[id] = entry
		} else if at == entry.first && firstRelated < entry.firstRelated {
			entry.firstRelated = firstRelated
		}
		entry.total++
		entry.last = at
		if at-entry.first >= 91*dayMS {
			entry.late++
		}
		switch {
		case at < p.firstMS:
			entry.before++
			entry.lastBefore = at
		case at <= p.lastMS:
			if entry.inPeriod == 0 {
				entry.firstIn = at
			}
			entry.inPeriod++
			month := listeningstory.DateMonth(local.Year(), local.Month())
			if entry.months == 0 || month != entry.lastMonth {
				entry.months++
				entry.lastMonth = month
			}
		}
		return entry
	}
	out := &v1.DiscoverySummary{}
	err := s.q.StreamStoryListens(s.ctx, s.opts.UserID, math.MinInt64, math.MaxInt64, func(row storedb.StoryListenRow) {
		at := row.PlayedAtMS
		local := time.UnixMilli(at).In(loc)
		track := record(tracks, row.TrackID, row.ArtistID, at, local)
		record(artists, row.ArtistID, row.TrackID, at, local)
		if at < p.firstMS || at > p.lastMS {
			return
		}
		out.Listens++
		day := s.stepDay(local, step)
		bucket := steps[day]
		if bucket == nil {
			bucket = &v1.DiscoveryStep{Date: day.String()}
			steps[day] = bucket
		}
		bucket.Listens++
		if track.first >= p.firstMS && (at == track.first || day == s.stepDay(time.UnixMilli(track.first).In(loc), step)) {
			bucket.NewTrackListens++
		}
	})
	if err != nil {
		return nil, err
	}

	var known, newTracks, newArtists, keptTracks, keptArtists, comebacks, stuck []*discoveryRecord
	for _, track := range tracks {
		if track.inPeriod == 0 || track.first < p.firstMS {
			continue
		}
		out.NewTracks++
		out.NewTrackListens += uint64(track.inPeriod)
		if artist := artists[track.firstRelated]; artist != nil && artist.first < p.firstMS {
			out.NewTracksByKnownArtists++
			known = append(known, track)
		} else {
			newTracks = append(newTracks, track)
		}
		if track.last-track.first >= 30*dayMS {
			keptTracks = append(keptTracks, track)
		}
	}
	now := s.opts.Now.UnixMilli()
	for _, artist := range artists {
		if artist.inPeriod == 0 {
			continue
		}
		if artist.before >= 10 && artist.firstIn-artist.lastBefore >= 182*dayMS {
			comebacks = append(comebacks, artist)
		}
		if artist.first < p.firstMS {
			continue
		}
		out.NewArtists++
		newArtists = append(newArtists, artist)
		if artist.last-artist.first >= 30*dayMS {
			keptArtists = append(keptArtists, artist)
		}
		if artist.total >= 3 {
			switch {
			case artist.late >= 3:
				out.StuckArtists++
				stuck = append(stuck, artist)
			case artist.first+121*dayMS > now:
				out.EarlyArtists++
			default:
				out.FadedArtists++
			}
		}
	}

	for _, group := range []struct {
		rows                        []*discoveryRecord
		dest                        *[]*v1.DiscoveryItem
		kind                        readstats.ItemKind
		byLate, comeback, withTrack bool
	}{
		{rows: known, dest: &out.KnownArtistTracks, kind: readstats.Song},
		{rows: newTracks, dest: &out.NewArtistTracks, kind: readstats.Song},
		{rows: newArtists, dest: &out.NewArtistsRanked, kind: readstats.Artist, withTrack: true},
		{rows: keptTracks, dest: &out.KeptTracks, kind: readstats.Song},
		{rows: keptArtists, dest: &out.KeptArtists, kind: readstats.Artist},
		{rows: comebacks, dest: &out.ArtistComebacks, kind: readstats.Artist, comeback: true},
		{rows: stuck, dest: &out.StickingArtists, kind: readstats.Artist, byLate: true},
	} {
		groupLimit := limit
		if group.byLate {
			groupLimit = min(20, limit)
		}
		*group.dest, err = s.discoveryList(group.rows, group.kind, groupLimit, group.byLate, group.comeback, group.withTrack)
		if err != nil {
			return nil, err
		}
	}
	for _, day := range slices.Sorted(maps.Keys(steps)) {
		out.Steps = append(out.Steps, steps[day])
	}
	return out, nil
}

func (s snapshot) discoveryList(rows []*discoveryRecord, kind readstats.ItemKind, limit int, byLate, comeback, withTrack bool) ([]*v1.DiscoveryItem, error) {
	slices.SortFunc(rows, func(a, b *discoveryRecord) int {
		x, y := a.inPeriod, b.inPeriod
		if byLate {
			x, y = a.late, b.late
		}
		return cmp.Or(cmp.Compare(y, x), strings.Compare(strings.ToLower(a.id), strings.ToLower(b.id)), strings.Compare(b.id, a.id))
	})
	var out []*v1.DiscoveryItem
	for _, row := range rows[:min(limit, len(rows))] {
		item, err := s.rank(kind, row.id, stats.Counts{Plays: row.inPeriod})
		if err != nil {
			return nil, err
		}
		if item == nil {
			continue
		}
		result := &v1.DiscoveryItem{
			Item: item, FirstPlayedAt: timestamp(row.first), ActiveMonths: uint32(row.months), LaterListens: uint64(row.late),
		}
		if withTrack {
			result.FirstTrack, err = s.rank(readstats.Song, row.firstRelated, stats.Counts{})
			if err != nil {
				return nil, err
			}
		}
		if comeback {
			result.FirstPlayedAt, result.LastPlayedBeforePeriod = timestamp(row.firstIn), timestamp(row.lastBefore)
		}
		out = append(out, result)
	}
	return out, nil
}
