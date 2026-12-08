package httpserver

import (
	"context"
	"encoding/base64"
	"encoding/binary"
	"errors"
	"strconv"
	"time"

	"connectrpc.com/connect/v2"
	"github.com/Kirari04/your_spotify/internal/gen/yourspotify/v1"
	"google.golang.org/protobuf/types/known/emptypb"
	"google.golang.org/protobuf/types/known/timestamppb"
)

const (
	defaultPageSize = 50
	maxPageSize     = 200
)

type HistoryQuery struct {
	UserID      int64
	Limit       int
	Start       *time.Time
	End         *time.Time
	Before      *HistoryPosition
	RemovedOnly bool
}

type HistoryPosition struct {
	PlayedAt time.Time
	ListenID int64
}

type Listen struct {
	ID         int64
	TrackID    string
	TrackName  string
	AlbumID    string
	AlbumName  string
	CoverURL   string
	Artists    []Artist
	PlayedAt   time.Time
	DurationMS uint32
	Removed    bool
}

type Artist struct {
	ID   string
	Name string
}

func (a *api) ListHistory(ctx context.Context, req *yourspotifyv1.ListHistoryRequest) (*yourspotifyv1.ListHistoryResponse, error) {
	userID, err := a.requireUser(ctx)
	if err != nil {
		return nil, err
	}
	query, err := historyQuery(userID, req)
	if err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, err.Error())
	}
	listens, err := a.repo.History(ctx, query)
	if err != nil {
		return nil, a.internalError(ctx, "list history", err)
	}
	resp := &yourspotifyv1.ListHistoryResponse{}
	if len(listens) > query.Limit {
		listens = listens[:query.Limit]
		last := listens[len(listens)-1]
		resp.NextPageToken = encodeHistoryPosition(HistoryPosition{PlayedAt: last.PlayedAt, ListenID: last.ID})
	}
	resp.Listens = make([]*yourspotifyv1.HistoryListen, 0, len(listens))
	for _, listen := range listens {
		entry := &yourspotifyv1.HistoryListen{
			Id: strconv.FormatInt(listen.ID, 10), TrackId: listen.TrackID, TrackName: listen.TrackName,
			AlbumId: listen.AlbumID, AlbumName: listen.AlbumName, CoverUrl: listen.CoverURL,
			PlayedAt: timestamppb.New(listen.PlayedAt), DurationMs: listen.DurationMS, Removed: listen.Removed,
		}
		for _, artist := range listen.Artists {
			entry.Artists = append(entry.Artists, &yourspotifyv1.ArtistCredit{Id: artist.ID, Name: artist.Name})
		}
		resp.Listens = append(resp.Listens, entry)
	}
	return resp, nil
}

func historyQuery(userID int64, req *yourspotifyv1.ListHistoryRequest) (HistoryQuery, error) {
	query := HistoryQuery{UserID: userID, Limit: int(req.GetPageSize()), RemovedOnly: req.GetRemovedOnly()}
	if query.Limit == 0 {
		query.Limit = defaultPageSize
	}
	if query.Limit > maxPageSize {
		return HistoryQuery{}, errors.New("page size exceeds 200")
	}
	if value := req.GetStart(); value != nil {
		if !value.IsValid() {
			return HistoryQuery{}, errors.New("invalid start timestamp")
		}
		start := value.AsTime()
		query.Start = &start
	}
	if value := req.GetEnd(); value != nil {
		if !value.IsValid() {
			return HistoryQuery{}, errors.New("invalid end timestamp")
		}
		end := value.AsTime()
		query.End = &end
	}
	if query.Start != nil && query.End != nil && !query.Start.Before(*query.End) {
		return HistoryQuery{}, errors.New("start must precede end")
	}
	if req.GetPageToken() != "" {
		position, err := decodeHistoryPosition(req.GetPageToken())
		if err != nil {
			return HistoryQuery{}, err
		}
		query.Before = &position
	}
	return query, nil
}

func encodeHistoryPosition(position HistoryPosition) string {
	var data [16]byte
	binary.BigEndian.PutUint64(data[:8], uint64(position.PlayedAt.UnixMilli()))
	binary.BigEndian.PutUint64(data[8:], uint64(position.ListenID))
	return base64.RawURLEncoding.EncodeToString(data[:])
}

func decodeHistoryPosition(token string) (HistoryPosition, error) {
	if len(token) != base64.RawURLEncoding.EncodedLen(16) {
		return HistoryPosition{}, errors.New("invalid history page token")
	}
	var data [16]byte
	if _, err := base64.RawURLEncoding.Decode(data[:], []byte(token)); err != nil {
		return HistoryPosition{}, errors.New("invalid history page token")
	}
	position := HistoryPosition{
		PlayedAt: time.UnixMilli(int64(binary.BigEndian.Uint64(data[:8]))).UTC(),
		ListenID: int64(binary.BigEndian.Uint64(data[8:])),
	}
	if position.ListenID < 1 || !timestamppb.New(position.PlayedAt).IsValid() {
		return HistoryPosition{}, errors.New("invalid history page token")
	}
	return position, nil
}

func (a *api) RemoveListens(ctx context.Context, req *yourspotifyv1.UpdateListensRequest) (*emptypb.Empty, error) {
	return a.setRemoved(ctx, req.GetListenIds(), true)
}

func (a *api) RestoreListens(ctx context.Context, req *yourspotifyv1.UpdateListensRequest) (*emptypb.Empty, error) {
	return a.setRemoved(ctx, req.GetListenIds(), false)
}

func (a *api) setRemoved(ctx context.Context, ids []string, removed bool) (*emptypb.Empty, error) {
	userID, err := a.requireUser(ctx)
	if err != nil {
		return nil, err
	}
	if len(ids) == 0 || len(ids) > maxPageSize {
		return nil, connect.NewError(connect.CodeInvalidArgument, "select between 1 and 200 listens")
	}
	listenIDs := make([]int64, 0, len(ids))
	for _, raw := range ids {
		id, err := strconv.ParseInt(raw, 10, 64)
		if err != nil || id < 1 {
			return nil, connect.NewError(connect.CodeInvalidArgument, "invalid listen ID")
		}
		listenIDs = append(listenIDs, id)
	}
	if err := a.repo.SetListensRemoved(ctx, userID, listenIDs, removed); err != nil {
		return nil, a.internalError(ctx, "update listens", err)
	}
	return &emptypb.Empty{}, nil
}
