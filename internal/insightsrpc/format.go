package insightsrpc

import (
	"encoding/json"
	"strings"
	"time"

	v1 "github.com/Kirari04/your_spotify/internal/gen/yourspotify/v1"
	"github.com/Kirari04/your_spotify/internal/listeningstory"
	"github.com/Kirari04/your_spotify/internal/readstats"
	"github.com/Kirari04/your_spotify/internal/stats"
	"google.golang.org/protobuf/types/known/timestamppb"
)

func total(c stats.Counts) *v1.ListeningTotal {
	return &v1.ListeningTotal{Listens: uint64(c.Plays), DurationMs: uint64(c.DurationMS)}
}

func overview(in stats.ListeningOverview, timezone string) *v1.GetOverviewResponse {
	out := &v1.GetOverviewResponse{
		Total: total(in.Counts), Timezone: timezone,
		DistinctTracks: uint64(in.DistinctTracks), DistinctAlbums: uint64(in.DistinctAlbums),
		DistinctArtists: uint64(in.DistinctArtists), CurrentStreak: uint32(in.Streaks.Current),
	}
	if in.Streaks.Longest != nil {
		out.LongestStreak = uint32(in.Streaks.Longest.Days)
	}
	for _, day := range in.Days {
		out.Days = append(out.Days, &v1.ListeningDay{Date: day.Day.String(), Total: total(day.Counts)})
	}
	for _, cell := range in.Heatmap {
		out.Heatmap = append(out.Heatmap, &v1.ListeningHour{
			Weekday: uint32(cell.Weekday), Hour: uint32(cell.Hour), Total: total(cell.Counts),
		})
	}
	return out
}

func (s snapshot) rank(kind readstats.ItemKind, id string, counts stats.Counts) (*v1.RankedItem, error) {
	if id == "" {
		return nil, nil
	}
	item, err := s.catalog.ItemBySpotifyID(kind, id)
	if err != nil {
		return nil, err
	}
	return ranked(item, counts), nil
}

func ranked(item readstats.CatalogItem, counts stats.Counts) *v1.RankedItem {
	var names []string
	for _, artist := range item.Artists {
		if artist.Name != "" {
			names = append(names, artist.Name)
		}
	}
	image := item.CoverURL
	if item.Kind == readstats.Artist {
		var metadata struct {
			Images []struct{ URL string } `json:"images"`
		}
		if json.Unmarshal([]byte(item.MetadataJSON), &metadata) == nil {
			for _, candidate := range metadata.Images {
				if candidate.URL != "" {
					image = candidate.URL
					break
				}
			}
		}
	}
	return &v1.RankedItem{Id: item.ID, Name: item.Name, ImageUrl: image, Subtitle: strings.Join(names, ", "), Total: total(counts)}
}

func (s snapshot) score(c stats.Counts) int64 {
	if s.settings.MetricUsed == string(readstats.Duration) {
		return c.DurationMS
	}
	return c.Plays
}

func (s snapshot) stepDay(at time.Time, step readstats.BucketSize) stats.Day {
	year, month, day := at.Date()
	switch step {
	case readstats.Year:
		return stats.DateDay(year, time.January, 1)
	case readstats.Month:
		return stats.DateDay(year, month, 1)
	case readstats.Week:
		return stats.DateDay(year, month, day).WeekStart(time.Weekday(s.settings.WeekStartsOn))
	default:
		return stats.DateDay(year, month, day)
	}
}

func trendStep(step readstats.BucketSize) v1.InsightStep {
	switch step {
	case readstats.Year:
		return v1.InsightStep_INSIGHT_STEP_YEAR
	case readstats.Month:
		return v1.InsightStep_INSIGHT_STEP_MONTH
	case readstats.Week:
		return v1.InsightStep_INSIGHT_STEP_WEEK
	default:
		return v1.InsightStep_INSIGHT_STEP_DAY
	}
}

func (s snapshot) phases(rows []listeningstory.ListedPhase, kind readstats.ItemKind) ([]*v1.ListeningPhase, error) {
	out := make([]*v1.ListeningPhase, 0, len(rows))
	for _, row := range rows {
		item, err := s.rank(kind, row.ID, stats.Counts{Plays: row.Plays})
		if err != nil {
			return nil, err
		}
		if item == nil {
			continue
		}
		phase := &v1.ListeningPhase{
			Item: item, StartDate: row.Start.String(),
			Weeks: uint32(row.Weeks), Listens: uint64(row.Plays), Ongoing: row.Ongoing,
			BreakDays: uint32(row.BreakDays), KnownDays: uint32(row.KnownDays), KeptAYearLater: row.YearLater,
		}
		switch row.Kind {
		case listeningstory.Hook:
			phase.Kind = v1.ListeningPhaseKind_LISTENING_PHASE_KIND_HOOK
		case listeningstory.Comeback:
			phase.Kind = v1.ListeningPhaseKind_LISTENING_PHASE_KIND_COMEBACK
		case listeningstory.Again:
			phase.Kind = v1.ListeningPhaseKind_LISTENING_PHASE_KIND_AGAIN
		}
		for _, plays := range row.Shape {
			phase.WeeklyListens = append(phase.WeeklyListens, uint64(plays))
		}
		out = append(out, phase)
	}
	return out, nil
}

func hookSummary(in listeningstory.HookSummary) *v1.HookSummary {
	out := &v1.HookSummary{
		Hooks: uint64(in.Hooks), Comebacks: uint64(in.Comebacks), ClickedLate: uint64(in.ClickedLate),
		AverageWeeks: in.AverageWeeks, KeptAYearLater: uint64(in.YearLater.Kept), CountedAYearLater: uint64(in.YearLater.Counted),
	}
	for _, step := range in.PerStep {
		day := stats.DateDay(step.Year, max(time.January, step.Month), 1)
		out.Steps = append(out.Steps, &v1.HookStep{
			Date: day.String(), NewFinds: uint64(step.NewFinds), ClickedLate: uint64(step.ClickedLate), CameBack: uint64(step.CameBack),
		})
	}
	return out
}

func timestamp(ms int64) *timestamppb.Timestamp {
	return timestamppb.New(time.UnixMilli(ms))
}

func formatStreak(streak *stats.Streak) *v1.InsightStreak {
	if streak == nil {
		return nil
	}
	return &v1.InsightStreak{StartDate: streak.Start.String(), EndDate: streak.End.String(), Days: uint32(streak.Days)}
}
