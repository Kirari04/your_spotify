package insightsrpc

import (
	"context"
	"time"

	v1 "github.com/Kirari04/your_spotify/internal/gen/yourspotify/v1"
	"github.com/Kirari04/your_spotify/internal/listeningstory"
	"github.com/Kirari04/your_spotify/internal/readstats"
	"github.com/Kirari04/your_spotify/internal/stats"
	"google.golang.org/protobuf/types/known/timestamppb"
)

func (svc *Service) GetRecap(ctx context.Context, req *v1.GetRecapRequest) (*v1.GetRecapResponse, error) {
	return readInsight(ctx, svc, "recap", func(s snapshot) (*v1.GetRecapResponse, error) {
		now := s.opts.Now
		lastYear, firstYear := now.Year(), now.Year()
		history, err := s.stats.VisibleDateRange(s.ctx, readstats.Scope{
			UserID: s.opts.UserID, Period: readstats.Period{End: &now},
		})
		if err != nil {
			return nil, err
		}
		if history != nil {
			firstYear = history.First.In(now.Location()).Year()
		}
		year := int(req.GetYear())
		if year == 0 {
			year = lastYear
			if now.Month() <= time.February && firstYear < lastYear {
				year--
			}
		}
		if year < max(1, firstYear) || year > lastYear {
			return nil, invalid("year is outside your listening history")
		}
		limit := 30
		if req.GetLimit() != 0 {
			limit = limitFor(req.GetLimit())
		}
		recap, err := s.story.RecapWithLimit(s.ctx, s.opts, year, limit)
		if err != nil {
			return nil, err
		}
		window := recap.Window
		loc := now.Location().String()
		out := &v1.GetRecapResponse{
			Year: int32(year), FirstYear: int32(max(1, firstYear)), CurrentYear: int32(lastYear), SoFar: window.SoFar,
			Period: annualPeriod(window.Current), PreviousPeriod: annualPeriod(window.Previous),
			Current: overview(recap.Current, loc), Previous: overview(recap.Previous, loc),
			LongestStreak: formatStreak(recap.Current.Streaks.Longest),
			Rhythm: &v1.RecapRhythm{
				Part: rhythmPart(recap.Rhythm.Part), SharePercent: uint32(recap.Rhythm.Share),
				PreviousSharePercent: uint32(recap.Rhythm.PreviousShare), Compared: recap.Rhythm.Compared,
			},
		}
		if recap.DurationChange != nil {
			out.DurationChangePercent = new(int64(*recap.DurationChange))
		}
		if recap.GoldenHour != nil {
			out.GoldenHour = new(uint32(*recap.GoldenHour))
		}
		out.Tracks, out.DroppedTracks, err = s.recapRanks(readstats.Song, recap.Tracks)
		if err != nil {
			return nil, err
		}
		out.Artists, out.DroppedArtists, err = s.recapRanks(readstats.Artist, recap.Artists)
		if err != nil {
			return nil, err
		}
		for _, row := range recap.Albums {
			item, err := s.rank(readstats.Album, row.ID, row.Counts)
			if err != nil {
				return nil, err
			}
			item.Score = float64(s.score(row.Counts))
			out.Albums = append(out.Albums, item)
		}
		out.Months = monthsOf(recap.Current.Days)
		p, err := periodFor(out.Period)
		if err != nil {
			return nil, err
		}
		out.Discoveries, err = s.discoveries(p, listeningstory.ByMonth, limit)
		if err != nil {
			return nil, err
		}
		tracks, err := s.story.HookedSongs(s.ctx, s.opts, window.Current.Start, window.Current.End, limit, false)
		if err != nil {
			return nil, err
		}
		out.TrackPhases, err = s.phases(tracks, readstats.Song)
		if err != nil {
			return nil, err
		}
		artists, err := s.story.HookedArtists(s.ctx, s.opts, window.Current.Start, window.Current.End, limit)
		if err != nil {
			return nil, err
		}
		out.ArtistPhases, err = s.phases(artists, readstats.Artist)
		if err != nil {
			return nil, err
		}
		out.Taste, err = s.taste(p, listeningstory.ByYear, 1)
		if median := out.Taste.GetMedianReleaseYear(); median > 0 {
			out.Taste.MusicalAge = new(int32(stats.MusicalAge(int(median), year)))
		}
		return out, err
	})
}

func annualPeriod(p listeningstory.AnnualPeriod) *v1.ListeningPeriod {
	start, end := timestamppb.New(p.Start), timestamppb.New(p.End)
	start.Seconds = max(-62135596800, start.Seconds)
	end.Seconds = max(-62135596800, end.Seconds)
	return &v1.ListeningPeriod{Start: start, End: end}
}

func monthsOf(days []stats.DailyListening) []*v1.ListeningDay {
	var out []*v1.ListeningDay
	for _, day := range days {
		year, month, _ := day.Day.Date()
		key := stats.DateDay(year, month, 1).String()
		if len(out) == 0 || out[len(out)-1].Date != key {
			out = append(out, &v1.ListeningDay{Date: key, Total: total(stats.Counts{})})
		}
		counts := out[len(out)-1].Total
		counts.Listens += uint64(day.Plays)
		counts.DurationMs += uint64(day.DurationMS)
	}
	return out
}

func (s snapshot) recapRanks(kind readstats.ItemKind, ranks listeningstory.RankChanges) (current, dropped []*v1.RecapRank, err error) {
	for _, row := range ranks.Current {
		item, err := s.rank(kind, row.Item.ID, row.Item.Counts)
		if err != nil {
			return nil, nil, err
		}
		item.Score = float64(s.score(row.Item.Counts))
		current = append(current, &v1.RecapRank{Item: item, Rank: uint32(row.Rank), PreviousRank: uint32(row.Before)})
	}
	for _, row := range ranks.Dropped {
		item, err := s.rank(kind, row.Item.ID, row.Item.Counts)
		if err != nil {
			return nil, nil, err
		}
		item.Score = float64(s.score(row.Item.Counts))
		dropped = append(dropped, &v1.RecapRank{Item: item, PreviousRank: uint32(row.Before)})
	}
	return current, dropped, nil
}

func rhythmPart(part listeningstory.DayPart) v1.DayPart {
	switch part {
	case listeningstory.Morning:
		return v1.DayPart_DAY_PART_MORNING
	case listeningstory.Afternoon:
		return v1.DayPart_DAY_PART_AFTERNOON
	case listeningstory.Evening:
		return v1.DayPart_DAY_PART_EVENING
	case listeningstory.Night:
		return v1.DayPart_DAY_PART_NIGHT
	default:
		return v1.DayPart_DAY_PART_UNSPECIFIED
	}
}
