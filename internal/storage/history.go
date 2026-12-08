package storage

import (
	"context"
	"database/sql"
	"errors"
	"math"
	"time"

	"github.com/Kirari04/your_spotify/internal/storage/storedb"
)

const (
	DefaultHistoryPageSize = 50
	MaxHistoryPageSize     = 100
)

var ErrInvalidHistoryQuery = errors.New("invalid history query")

type HistoryCursor struct {
	PlayedAt time.Time
	ID       int64
}

type HistoryQuery struct {
	UserID      int64
	PageSize    int
	Before      *HistoryCursor
	Start       *time.Time
	End         *time.Time
	RemovedOnly bool
}

type ArtistCredit struct {
	SpotifyID string
	Name      string
}

type HistoryListen struct {
	ID             int64
	TrackSpotifyID string
	TrackName      string
	AlbumSpotifyID string
	AlbumName      string
	CoverURL       string
	Artists        []ArtistCredit
	PlayedAt       time.Time
	DurationMS     uint32
	Removed        bool
}

type HistoryPage struct {
	Listens []HistoryListen
	Next    *HistoryCursor
}

// ListHistory returns newest plays first, with descending listen ID breaking
// timestamp ties. Start and End are exclusive. An omitted or zero PageSize
// uses the default. The page and its playback credits share a SQLite snapshot.
func (s *Store) ListHistory(ctx context.Context, query HistoryQuery) (HistoryPage, error) {
	if query.UserID <= 0 || query.PageSize < 0 ||
		(query.Start != nil && !validPlayTime(*query.Start)) ||
		(query.End != nil && !validPlayTime(*query.End)) ||
		(query.Start != nil && query.End != nil && !query.Start.Before(*query.End)) ||
		(query.Before != nil && (query.Before.ID <= 0 || !validPlayTime(query.Before.PlayedAt) ||
			query.Before.PlayedAt.Nanosecond()%int(time.Millisecond) != 0)) {
		return HistoryPage{}, ErrInvalidHistoryQuery
	}

	size := query.PageSize
	if size == 0 {
		size = DefaultHistoryPageSize
	}
	size = min(size, MaxHistoryPageSize)

	args := storedb.ListVisibleHistoryParams{
		UserID: query.UserID, PageSize: int64(size + 1),
		FirstMS: math.MinInt64, LastMS: math.MaxInt64,
		BeforeMS: math.MaxInt64, BeforeID: math.MaxInt64,
	}
	if query.Start != nil {
		args.FirstMS = query.Start.UnixMilli() + 1
	}
	if query.End != nil {
		args.LastMS = lastMillisecondBefore(*query.End)
	}
	if query.Before != nil {
		args.BeforeMS = query.Before.PlayedAt.UnixMilli()
		args.BeforeID = query.Before.ID
	}

	tx, err := s.readers.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return HistoryPage{}, err
	}
	defer tx.Rollback()

	queries := storedb.New(tx)
	rows, err := historyRows(ctx, queries, query.RemovedOnly, args)
	if err != nil {
		return HistoryPage{}, err
	}

	page := HistoryPage{Listens: make([]HistoryListen, 0, min(len(rows), size))}
	if len(rows) > size {
		last := rows[size-1]
		page.Next = &HistoryCursor{PlayedAt: time.UnixMilli(last.PlayedAtMS).UTC(), ID: last.ID}
		rows = rows[:size]
	}
	if len(rows) == 0 {
		return page, nil
	}

	ids := make([]int64, 0, len(rows))
	positions := make(map[int64]int, len(rows))
	for _, row := range rows {
		ids = append(ids, row.ID)
		positions[row.ID] = len(page.Listens)
		page.Listens = append(page.Listens, HistoryListen{
			ID: row.ID, TrackSpotifyID: row.TrackSpotifyID, TrackName: row.TrackName,
			AlbumSpotifyID: row.AlbumSpotifyID, AlbumName: row.AlbumName, CoverURL: row.CoverURL,
			Artists: []ArtistCredit{}, PlayedAt: time.UnixMilli(row.PlayedAtMS).UTC(),
			DurationMS: uint32(row.DurationMS), Removed: row.Removed,
		})
	}
	credits, err := queries.ListListenArtists(ctx, ids)
	if err != nil {
		return HistoryPage{}, err
	}
	for _, credit := range credits {
		listen := &page.Listens[positions[credit.ListenID]]
		listen.Artists = append(listen.Artists, ArtistCredit{SpotifyID: credit.SpotifyID, Name: credit.Name})
	}
	return page, nil
}

func historyRows(ctx context.Context, queries *storedb.Queries, removedOnly bool, args storedb.ListVisibleHistoryParams) ([]storedb.ListVisibleHistoryRow, error) {
	if !removedOnly {
		return queries.ListVisibleHistory(ctx, args)
	}
	removed, err := queries.ListRemovedHistory(ctx, storedb.ListRemovedHistoryParams(args))
	if err != nil {
		return nil, err
	}
	rows := make([]storedb.ListVisibleHistoryRow, 0, len(removed))
	for _, row := range removed {
		rows = append(rows, storedb.ListVisibleHistoryRow(row))
	}
	return rows, nil
}

func lastMillisecondBefore(at time.Time) int64 {
	ms := at.UnixMilli()
	if at.Nanosecond()%int(time.Millisecond) == 0 {
		return ms - 1
	}
	return ms
}
