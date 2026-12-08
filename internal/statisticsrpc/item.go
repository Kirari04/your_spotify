package statisticsrpc

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"strconv"
	"strings"
	"time"

	"connectrpc.com/connect/v2"
	v1 "github.com/Kirari04/your_spotify/internal/gen/yourspotify/v1"
	"github.com/Kirari04/your_spotify/internal/readstats"
	"github.com/Kirari04/your_spotify/internal/stats"
	"github.com/Kirari04/your_spotify/internal/storage/storedb"
	"google.golang.org/protobuf/types/known/timestamppb"
)

const itemHistoryPageSize = 50

func (s *Service) itemQuery(ctx context.Context, catalogKind v1.CatalogKind, id string, period *v1.ListeningPeriod) (readstats.DetailQuery, error) {
	user, shared, err := s.statisticsUser(ctx)
	if err != nil {
		return readstats.DetailQuery{}, err
	}
	scope, err := scopeFor(user, period)
	if err != nil {
		return readstats.DetailQuery{}, err
	}
	kind, err := itemKind(catalogKind)
	if err != nil {
		return readstats.DetailQuery{}, err
	}
	if strings.TrimSpace(id) == "" {
		return readstats.DetailQuery{}, connect.NewError(connect.CodeInvalidArgument, "item ID is required")
	}
	return readstats.DetailQuery{
		Scope: scope, Kind: kind, SpotifyID: id, InstanceTimezone: s.instanceTimezone, RequireHistory: shared,
	}, nil
}

func (s *Service) GetItemListeningPattern(ctx context.Context, req *v1.GetItemListeningPatternRequest) (*v1.GetItemListeningPatternResponse, error) {
	ctx, cancel := context.WithTimeout(ctx, queryTimeout)
	defer cancel()
	query, err := s.itemQuery(ctx, req.GetKind(), req.GetId(), req.GetPeriod())
	if err != nil {
		return nil, err
	}
	comparison, err := s.stats.ItemPattern(ctx, query)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, connect.NewError(connect.CodeNotFound, "item not found")
	}
	if err != nil {
		return nil, queryError(ctx, "read item listening pattern", err)
	}
	out := &v1.GetItemListeningPatternResponse{}
	if comparison != nil {
		out.Item = listeningPattern(comparison.Item)
		out.Overall = listeningPattern(comparison.Overall)
	}
	return out, nil
}

func listeningPattern(pattern readstats.ListeningPattern) *v1.ListeningPattern {
	out := &v1.ListeningPattern{
		Weekdays: make([]*v1.ListeningTotal, len(pattern.Weekdays)),
		Hours:    make([]*v1.ListeningTotal, len(pattern.Hours)),
	}
	for i, counts := range pattern.Weekdays {
		out.Weekdays[i] = listeningTotal(counts)
	}
	for i, counts := range pattern.Hours {
		out.Hours[i] = listeningTotal(counts)
	}
	return out
}

func addItemDetails(out *v1.GetItemResponse, detail readstats.Detail, shared bool) {
	out.DistinctTracks = uint64(detail.DistinctSongs)
	out.PrimaryPlays, out.FeaturedPlays = uint64(detail.PrimaryPlays), uint64(detail.FeaturedPlays)
	out.TrackDurationMs = uint64(detail.Item.DurationMS)
	for _, artist := range detail.Item.Artists {
		out.Artists = append(out.Artists, &v1.ArtistCredit{Id: artist.ID, Name: artist.Name})
	}
	if detail.Item.Album != nil {
		out.Album = rankedItem(*detail.Item.Album, stats.Counts{}, 0)
	}
	if detail.Item.Kind == readstats.Artist {
		var metadata struct {
			Genres []string `json:"genres"`
		}
		if json.Unmarshal([]byte(detail.Item.MetadataJSON), &metadata) == nil {
			out.Genres = metadata.Genres
		}
	}
	for _, rank := range detail.TopAlbums {
		out.RelatedAlbums = append(out.RelatedAlbums, rankedItem(rank.Item, rank.Counts, float64(rank.Plays)))
	}
	for _, row := range detail.Elsewhere {
		out.Elsewhere = append(out.Elsewhere, &v1.AlbumElsewhere{
			Track: rankedItem(row.Track, row.Counts, 0), Album: rankedItem(row.Album, stats.Counts{}, 0),
			OnlyElsewhere: row.OnlyElsewhere,
		})
	}
	if rank := detail.Rank; rank != nil {
		out.Rank = &v1.ItemRank{Position: uint64(rank.Position), Population: uint64(rank.Population)}
		for _, neighbor := range rank.Neighbors {
			out.Rank.Neighbors = append(out.Rank.Neighbors, &v1.ItemRankEntry{
				Id: neighbor.SpotifyID, Name: neighbor.Name, Position: uint64(neighbor.Position), Listens: uint64(neighbor.Plays),
			})
		}
	}
	if !shared {
		for _, play := range detail.Recent {
			out.RecentPlays = append(out.RecentPlays, itemHistoryListen(play))
		}
	}
}

func itemHistoryListen(play readstats.Playback) *v1.HistoryListen {
	entry := &v1.HistoryListen{
		Id: strconv.FormatInt(play.ID, 10), TrackId: play.Track.ID, TrackName: play.Track.Name,
		PlayedAt: timestamppb.New(play.PlayedAt), DurationMs: uint32(play.DurationMS),
	}
	if play.Album != nil {
		entry.AlbumId, entry.AlbumName, entry.CoverUrl = play.Album.ID, play.Album.Name, play.Album.CoverURL
	}
	for _, artist := range play.Artists {
		entry.Artists = append(entry.Artists, &v1.ArtistCredit{Id: artist.ID, Name: artist.Name})
	}
	return entry
}

func (s *Service) ListItemHistory(ctx context.Context, req *v1.ListItemHistoryRequest) (*v1.ListItemHistoryResponse, error) {
	ctx, cancel := context.WithTimeout(ctx, queryTimeout)
	defer cancel()
	user, shared, err := s.statisticsUser(ctx)
	if err != nil {
		return nil, err
	}
	if shared {
		return nil, connect.NewError(connect.CodeUnauthenticated, "sign in to view listening history")
	}
	scope, err := scopeFor(user, req.GetPeriod())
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
	var before *storedb.StatsPlaybackPosition
	if cursor := req.GetBefore(); cursor != nil {
		if cursor.GetListenId() <= 0 || !cursor.GetPlayedAt().IsValid() || cursor.PlayedAt.Nanos%int32(time.Millisecond) != 0 {
			return nil, connect.NewError(connect.CodeInvalidArgument, "invalid item history cursor")
		}
		before = &storedb.StatsPlaybackPosition{PlayedAtMS: cursor.PlayedAt.AsTime().UnixMilli(), ListenID: cursor.ListenId}
	}
	rows, err := s.stats.ItemHistory(ctx, readstats.DetailQuery{Scope: scope, Kind: kind, SpotifyID: req.GetId()}, itemHistoryPageSize+1, before)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, connect.NewError(connect.CodeNotFound, "item not found")
	}
	if err != nil {
		return nil, queryError(ctx, "read item history", err)
	}
	out := &v1.ListItemHistoryResponse{}
	if len(rows) > itemHistoryPageSize {
		rows = rows[:itemHistoryPageSize]
		last := rows[len(rows)-1]
		out.Next = &v1.ItemHistoryCursor{PlayedAt: timestamppb.New(last.PlayedAt), ListenId: last.ID}
	}
	for _, play := range rows {
		out.Listens = append(out.Listens, itemHistoryListen(play))
	}
	return out, nil
}
