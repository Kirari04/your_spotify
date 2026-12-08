package statisticsrpc

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"math"
	"strings"
	"time"

	"connectrpc.com/connect/v2"
	"github.com/Kirari04/your_spotify/internal/gen/yourspotify/v1"
	"github.com/Kirari04/your_spotify/internal/readstats"
	"github.com/Kirari04/your_spotify/internal/stats"
	"google.golang.org/protobuf/types/known/timestamppb"
)

const (
	sessionLimit = 5
	topLimit     = 500
)

func (s *Service) GetOverview(ctx context.Context, req *yourspotifyv1.GetOverviewRequest) (*yourspotifyv1.GetOverviewResponse, error) {
	ctx, cancel := context.WithTimeout(ctx, queryTimeout)
	defer cancel()
	userID, _, err := s.statisticsUser(ctx)
	if err != nil {
		return nil, err
	}
	scope, err := scopeFor(userID, req.GetPeriod())
	if err != nil {
		return nil, err
	}
	overview, err := s.stats.Overview(ctx, scope, readstats.OverviewOptions{
		InstanceTimezone: s.instanceTimezone, SessionLimit: sessionLimit,
	})
	if err != nil {
		return nil, queryError(ctx, "read listening overview", err)
	}
	out := &yourspotifyv1.GetOverviewResponse{
		Total: listeningTotal(overview.Counts), Days: listeningDays(overview.Days),
		DistinctTracks: uint64(overview.DistinctTracks), DistinctAlbums: uint64(overview.DistinctAlbums),
		DistinctArtists: uint64(overview.DistinctArtists), Timezone: overview.Timezone,
		CurrentStreak: uint32(overview.Streaks.Current),
	}
	if overview.Streaks.Longest != nil {
		out.LongestStreak = uint32(overview.Streaks.Longest.Days)
	}
	for _, cell := range overview.Heatmap {
		out.Heatmap = append(out.Heatmap, &yourspotifyv1.ListeningHour{
			Weekday: uint32(cell.Weekday), Hour: uint32(cell.Hour), Total: listeningTotal(cell.Counts),
		})
	}
	for _, session := range overview.Sessions {
		end := time.UnixMilli(session.Start.UnixMilli() + session.ElapsedMS).UTC()
		out.Sessions = append(out.Sessions, &yourspotifyv1.ListeningSession{
			Start: timestamppb.New(session.Start), End: timestamppb.New(end), Total: listeningTotal(session.Counts),
		})
	}
	return out, nil
}

func (s *Service) GetTop(ctx context.Context, req *yourspotifyv1.GetTopRequest) (*yourspotifyv1.GetTopResponse, error) {
	ctx, cancel := context.WithTimeout(ctx, queryTimeout)
	defer cancel()
	userID, _, err := s.statisticsUser(ctx)
	if err != nil {
		return nil, err
	}
	scope, err := scopeFor(userID, req.GetPeriod())
	if err != nil {
		return nil, err
	}
	kind, err := itemKind(req.GetKind())
	if err != nil {
		return nil, err
	}
	metric, err := rankingMetric(req.GetMetric())
	if err != nil {
		return nil, err
	}
	limit := int(min(req.GetLimit(), topLimit))
	if limit == 0 || metric == "" {
		settings, err := s.db.Read().GetUserSettings(ctx, userID)
		if err != nil {
			return nil, queryError(ctx, "read ranking preferences", err)
		}
		if limit == 0 {
			limit = int(min(settings.NbElements, topLimit))
		}
		if metric == "" {
			metric = readstats.Metric(settings.MetricUsed)
		}
	}
	offset := req.GetOffset()
	if offset > math.MaxUint32-uint32(limit) {
		return nil, connect.NewError(connect.CodeInvalidArgument, "ranking offset is too large")
	}
	top, err := s.stats.Top(ctx, readstats.TopQuery{
		Scope: scope, Kind: kind, Metric: metric, Limit: limit + 1, Offset: int(offset),
	})
	if err != nil {
		return nil, queryError(ctx, "read top items", err)
	}
	out := &yourspotifyv1.GetTopResponse{}
	if len(top.Items) > limit {
		next := offset + uint32(limit)
		out.NextOffset = &next
	}
	for _, rank := range top.Items[:min(len(top.Items), limit)] {
		out.Items = append(out.Items, rankedItem(rank.Item, rank.Counts, metricScore(rank.Counts, metric)))
	}
	return out, nil
}

func (s *Service) GetItem(ctx context.Context, req *yourspotifyv1.GetItemRequest) (*yourspotifyv1.GetItemResponse, error) {
	ctx, cancel := context.WithTimeout(ctx, queryTimeout)
	defer cancel()
	userID, shared, err := s.statisticsUser(ctx)
	if err != nil {
		return nil, err
	}
	scope, err := scopeFor(userID, req.GetPeriod())
	if err != nil {
		return nil, err
	}
	kind, err := itemKind(req.GetKind())
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(req.GetId()) == "" {
		return nil, connect.NewError(connect.CodeInvalidArgument, "item ID is required")
	}
	detail, err := s.stats.Detail(ctx, readstats.DetailQuery{
		Scope: scope, Kind: kind, SpotifyID: req.GetId(), IncludeDays: true, InstanceTimezone: s.instanceTimezone,
		IncludeRank: true, IncludeRecent: !shared, RequireHistory: shared,
	})
	if errors.Is(err, sql.ErrNoRows) {
		return nil, connect.NewError(connect.CodeNotFound, "item not found")
	}
	if err != nil {
		return nil, queryError(ctx, "read item statistics", err)
	}
	out := &yourspotifyv1.GetItemResponse{Item: rankedItem(detail.Item, detail.Counts, 0), Days: listeningDays(detail.Days)}
	if detail.Dates != nil {
		out.FirstPlayedAt = timestamppb.New(detail.Dates.First)
		out.LastPlayedAt = timestamppb.New(detail.Dates.Last)
	}
	for _, rank := range detail.TopSongs {
		out.RelatedTracks = append(out.RelatedTracks, rankedItem(rank.Item, rank.Counts, float64(rank.Plays)))
	}
	addItemDetails(out, detail, shared)
	return out, nil
}

func rankingMetric(metric yourspotifyv1.RankingMetric) (readstats.Metric, error) {
	switch metric {
	case yourspotifyv1.RankingMetric_RANKING_METRIC_UNSPECIFIED:
		return "", nil
	case yourspotifyv1.RankingMetric_RANKING_METRIC_LISTENS:
		return readstats.Plays, nil
	case yourspotifyv1.RankingMetric_RANKING_METRIC_DURATION:
		return readstats.Duration, nil
	default:
		return "", connect.NewError(connect.CodeInvalidArgument, "metric must be listens or duration")
	}
}

func metricScore(counts stats.Counts, metric readstats.Metric) float64 {
	if metric == readstats.Duration {
		return float64(counts.DurationMS)
	}
	return float64(counts.Plays)
}

func listeningTotal(counts stats.Counts) *yourspotifyv1.ListeningTotal {
	return &yourspotifyv1.ListeningTotal{Listens: uint64(counts.Plays), DurationMs: uint64(counts.DurationMS)}
}

func listeningDays(days []stats.DailyListening) []*yourspotifyv1.ListeningDay {
	out := make([]*yourspotifyv1.ListeningDay, 0, len(days))
	for _, day := range days {
		out = append(out, &yourspotifyv1.ListeningDay{Date: day.Day.String(), Total: listeningTotal(day.Counts)})
	}
	return out
}

func rankedItem(item readstats.CatalogItem, counts stats.Counts, score float64) *yourspotifyv1.RankedItem {
	names := make([]string, 0, len(item.Artists))
	for _, artist := range item.Artists {
		if artist.Name != "" {
			names = append(names, artist.Name)
		}
	}
	image := item.CoverURL
	if item.Kind == readstats.Artist {
		image = artistImage(item.MetadataJSON)
	}
	return &yourspotifyv1.RankedItem{
		Id: item.ID, Name: item.Name, Subtitle: strings.Join(names, ", "),
		ImageUrl: image, Total: listeningTotal(counts), Score: score,
	}
}

func artistImage(metadata string) string {
	var artist struct {
		Images []struct {
			URL string `json:"url"`
		} `json:"images"`
	}
	if json.Unmarshal([]byte(metadata), &artist) == nil {
		for _, image := range artist.Images {
			if image.URL != "" {
				return image.URL
			}
		}
	}
	return ""
}
