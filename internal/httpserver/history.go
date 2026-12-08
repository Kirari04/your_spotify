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
	"google.golang.org/protobuf/types/known/timestamppb"
)

const (
	defaultPageSize = 50
	maxPageSize     = 100
	maxListenIDs    = 200
)

// HistoryQuery selects an owner's visible history or their removed listens.
// Start and End are exclusive. Before is a descending keyset cursor.
type HistoryQuery struct {
	UserID      int64
	Limit       int
	Start       *time.Time
	End         *time.Time
	Before      *HistoryPosition
	RemovedOnly bool
}

type HistoryPage struct {
	Listens []Listen
	Next    *HistoryPosition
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
	page, err := a.repo.History(ctx, query)
	if err != nil {
		return nil, a.internalError(ctx, "list history", err)
	}
	resp := &yourspotifyv1.ListHistoryResponse{}
	if page.Next != nil {
		resp.NextPageToken = encodeHistoryPosition(*page.Next)
	}
	resp.Listens = make([]*yourspotifyv1.HistoryListen, 0, len(page.Listens))
	for _, listen := range page.Listens {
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
		return HistoryQuery{}, errors.New("page size exceeds 100")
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

const cursorSize = 20

func encodeHistoryPosition(position HistoryPosition) string {
	var data [cursorSize]byte
	binary.BigEndian.PutUint64(data[:8], uint64(position.PlayedAt.Unix()))
	binary.BigEndian.PutUint32(data[8:12], uint32(position.PlayedAt.Nanosecond()))
	binary.BigEndian.PutUint64(data[12:], uint64(position.ListenID))
	return base64.RawURLEncoding.EncodeToString(data[:])
}

func decodeHistoryPosition(token string) (HistoryPosition, error) {
	if len(token) != base64.RawURLEncoding.EncodedLen(cursorSize) {
		return HistoryPosition{}, errors.New("invalid history page token")
	}
	var data [cursorSize]byte
	if _, err := base64.RawURLEncoding.Decode(data[:], []byte(token)); err != nil {
		return HistoryPosition{}, errors.New("invalid history page token")
	}
	seconds := int64(binary.BigEndian.Uint64(data[:8]))
	nanos := binary.BigEndian.Uint32(data[8:12])
	id := int64(binary.BigEndian.Uint64(data[12:]))
	stamp := &timestamppb.Timestamp{Seconds: seconds, Nanos: int32(nanos)}
	if id < 1 || nanos >= uint32(time.Second) || !stamp.IsValid() {
		return HistoryPosition{}, errors.New("invalid history page token")
	}
	return HistoryPosition{PlayedAt: stamp.AsTime(), ListenID: id}, nil
}

func (a *api) RemoveListens(ctx context.Context, req *yourspotifyv1.RemoveListensRequest) (*yourspotifyv1.RemoveListensResponse, error) {
	if err := a.setRemoved(ctx, req.GetListenIds(), true); err != nil {
		return nil, err
	}
	return &yourspotifyv1.RemoveListensResponse{}, nil
}

func (a *api) RestoreListens(ctx context.Context, req *yourspotifyv1.RestoreListensRequest) (*yourspotifyv1.RestoreListensResponse, error) {
	if err := a.setRemoved(ctx, req.GetListenIds(), false); err != nil {
		return nil, err
	}
	return &yourspotifyv1.RestoreListensResponse{}, nil
}

func (a *api) setRemoved(ctx context.Context, ids []string, removed bool) error {
	userID, err := a.requireUser(ctx)
	if err != nil {
		return err
	}
	if len(ids) == 0 || len(ids) > maxListenIDs {
		return connect.NewError(connect.CodeInvalidArgument, "select between 1 and 200 listens")
	}
	listenIDs := make([]int64, 0, len(ids))
	for _, raw := range ids {
		id, err := strconv.ParseInt(raw, 10, 64)
		if err != nil || id < 1 {
			return connect.NewError(connect.CodeInvalidArgument, "invalid listen ID")
		}
		listenIDs = append(listenIDs, id)
	}
	if err := a.repo.SetListensRemoved(ctx, userID, listenIDs, removed); err != nil {
		return a.internalError(ctx, "update listens", err)
	}
	return nil
}
