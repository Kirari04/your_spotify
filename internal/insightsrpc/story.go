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

func (svc *Service) GetStory(ctx context.Context, req *v1.GetStoryRequest) (*v1.GetStoryResponse, error) {
	return readInsight(ctx, svc, "story", func(s snapshot) (*v1.GetStoryResponse, error) {
		days := req.GetForgottenDays()
		if days == 0 {
			days = 182
		}
		if days > 36500 {
			return nil, invalid("forgotten_days must be at most 36500")
		}
		limit := limitFor(req.GetLimit())
		forgotten, loyal, err := s.story.Favorites(s.ctx, s.opts, int(days), limit)
		if err != nil {
			return nil, err
		}
		eras, err := s.story.Eras(s.ctx, s.opts)
		if err != nil {
			return nil, err
		}
		hooks, years, err := s.story.StoryHooks(s.ctx, s.opts, limit)
		if err != nil {
			return nil, err
		}
		out := &v1.GetStoryResponse{Timezone: s.opts.Now.Location().String()}
		if eras.First != nil {
			out.FirstMonth, out.LastMonth = eras.First.String(), eras.Last.String()
		}
		for _, row := range eras.Artists {
			item, err := s.rank(readstats.Artist, row.Key, stats.Counts{Plays: row.Plays})
			if err != nil {
				return nil, err
			}
			track, err := s.rank(readstats.Song, row.TopTrackID, stats.Counts{})
			if err != nil {
				return nil, err
			}
			out.ArtistEras = append(out.ArtistEras, &v1.ArtistEra{Era: era(row.Era), Artist: item, TopTrack: track})
		}
		for _, row := range eras.Genres {
			group := &v1.GenreEra{Era: era(row.Era), Genre: row.Key}
			for _, id := range row.ArtistIDs {
				item, err := s.rank(readstats.Artist, id, stats.Counts{})
				if err != nil {
					return nil, err
				}
				group.Artists = append(group.Artists, item)
			}
			out.GenreEras = append(out.GenreEras, group)
		}
		out.ForgottenTracks, err = s.forgotten(readstats.Song, forgotten.Tracks)
		if err != nil {
			return nil, err
		}
		out.ForgottenArtists, err = s.forgotten(readstats.Artist, forgotten.Artists)
		if err != nil {
			return nil, err
		}
		out.LoyalTracks, err = s.loyal(readstats.Song, loyal.Tracks)
		if err != nil {
			return nil, err
		}
		out.LoyalArtists, err = s.loyal(readstats.Artist, loyal.Artists)
		if err != nil {
			return nil, err
		}
		out.Hooks, err = s.phases(hooks, readstats.Song)
		if err != nil {
			return nil, err
		}
		for _, year := range years {
			hooks, err := s.phases(year.Hooks, readstats.Song)
			if err != nil {
				return nil, err
			}
			out.HookYears = append(out.HookYears, &v1.HookYear{Year: int32(year.Year), Hooks: hooks})
		}
		return out, nil
	})
}

func era(row listeningstory.Era) *v1.ListeningEra {
	return &v1.ListeningEra{FirstMonth: row.From.String(), LastMonth: row.To.String(), Listens: uint64(row.Plays), TotalListens: uint64(row.Total)}
}

func (s snapshot) forgotten(kind readstats.ItemKind, rows []listeningstory.ForgottenItem) ([]*v1.ForgottenFavorite, error) {
	var out []*v1.ForgottenFavorite
	for _, row := range rows {
		item, err := s.rank(kind, row.ID, stats.Counts{Plays: row.Total})
		if err != nil {
			return nil, err
		}
		out = append(out, &v1.ForgottenFavorite{
			Item: item, LastPlayedAt: timestamppb.New(row.Last), PeakMonth: row.Peak.String(), PeakListens: uint64(row.PeakPlays),
		})
	}
	return out, nil
}

func (s snapshot) loyal(kind readstats.ItemKind, rows []listeningstory.LoyalItem) ([]*v1.LoyalFavorite, error) {
	var out []*v1.LoyalFavorite
	for _, row := range rows {
		item, err := s.rank(kind, row.ID, stats.Counts{Plays: row.Total})
		if err != nil {
			return nil, err
		}
		favorite := &v1.LoyalFavorite{Item: item, ActiveMonths: uint32(row.Months), FirstMonth: row.First.String()}
		for _, year := range row.Years {
			favorite.Years = append(favorite.Years, &v1.ListeningDay{
				Date: stats.DateDay(year.Year, time.January, 1).String(), Total: &v1.ListeningTotal{Listens: uint64(year.Plays)},
			})
		}
		out = append(out, favorite)
	}
	return out, nil
}

func (svc *Service) GetOnThisDay(ctx context.Context, _ *v1.GetOnThisDayRequest) (*v1.GetOnThisDayResponse, error) {
	return readInsight(ctx, svc, "on this day", func(s snapshot) (*v1.GetOnThisDayResponse, error) {
		data, err := s.story.OnThisDay(s.ctx, s.opts)
		if err != nil {
			return nil, err
		}
		out := &v1.GetOnThisDayResponse{Date: data.Today.String(), Timezone: s.opts.Now.Location().String()}
		for _, row := range data.Years {
			item, err := s.rank(readstats.Song, row.TrackID, stats.Counts{Plays: row.TrackPlays})
			if err != nil {
				return nil, err
			}
			out.Anniversaries = append(out.Anniversaries, &v1.ListeningAnniversary{Date: row.Day.String(), Listens: uint64(row.Plays), FavoriteTrack: item})
		}
		return out, nil
	})
}
