package statisticsrpc

import (
	"context"
	"database/sql"
	"errors"
	"strconv"
	"time"

	"connectrpc.com/connect/v2"
	"github.com/Kirari04/your_spotify/internal/gen/yourspotify/v1"
	"github.com/Kirari04/your_spotify/internal/readstats"
	"github.com/Kirari04/your_spotify/internal/spotify"
	"github.com/Kirari04/your_spotify/internal/stats"
	"github.com/Kirari04/your_spotify/internal/storage/storedb"
)

const (
	collaboratorLimit  = 50
	collaborativeLimit = 50
)

func (s *Service) ListCollaborators(ctx context.Context, _ *yourspotifyv1.ListCollaboratorsRequest) (*yourspotifyv1.ListCollaboratorsResponse, error) {
	ctx, cancel := context.WithTimeout(ctx, queryTimeout)
	defer cancel()
	userID, err := s.sessionUser(ctx)
	if err != nil {
		return nil, err
	}
	out := &yourspotifyv1.ListCollaboratorsResponse{}
	err = s.db.ReadStats(ctx, func(q *storedb.Queries) error {
		if err := requireAffinity(ctx, q); err != nil {
			return err
		}
		users, err := q.ListUsers(ctx)
		if err != nil {
			return err
		}
		for _, user := range users {
			if user.ID != userID {
				out.Collaborators = append(out.Collaborators, &yourspotifyv1.Collaborator{
					Id: strconv.FormatInt(user.ID, 10), DisplayName: user.DisplayName,
					ImageUrl: spotify.CurrentImageURL(user.SpotifyImageURL, time.Now()),
				})
			}
		}
		return nil
	})
	if err != nil {
		return nil, queryError(ctx, "list collaborators", err)
	}
	return out, nil
}

func (s *Service) GetCollaborativeTop(ctx context.Context, req *yourspotifyv1.GetCollaborativeTopRequest) (*yourspotifyv1.GetCollaborativeTopResponse, error) {
	ctx, cancel := context.WithTimeout(ctx, queryTimeout)
	defer cancel()
	userID, err := s.sessionUser(ctx)
	if err != nil {
		return nil, err
	}
	ids, err := s.collaborativeUsers(ctx, userID, req.GetUserIds())
	if err != nil {
		return nil, queryError(ctx, "authorize collaborators", err)
	}
	scope, err := scopeFor(userID, req.GetPeriod())
	if err != nil {
		return nil, err
	}
	kind, err := itemKind(req.GetKind())
	if err != nil {
		return nil, err
	}
	limit := min(req.GetLimit(), collaborativeLimit)
	if limit == 0 {
		limit = collaborativeLimit
	}
	mode := stats.CollaborativeAverage
	if req.GetUseMinimum() {
		mode = stats.CollaborativeMinimum
	}
	ranks, err := s.stats.Collaborative(ctx, readstats.CollaborativeQuery{
		UserIDs: ids, Period: scope.Period, Kind: kind, Mode: mode, Limit: int(limit),
	})
	if err != nil {
		return nil, queryError(ctx, "read collaborative top items", err)
	}

	out := &yourspotifyv1.GetCollaborativeTopResponse{SharedCount: uint64(ranks.Shared)}
	for _, rank := range ranks.Items {
		if rank.Item == nil {
			continue
		}
		score := rank.Average
		if mode == stats.CollaborativeMinimum {
			score = rank.Minimum
		}
		item := rankedItem(*rank.Item, rank.Counts, score)
		item.Listeners = listenerShares(ids, rank.Users)
		out.Items = append(out.Items, item)
	}
	return out, nil
}

// listenerShares lists each account's plays in the order of ids.
func listenerShares(ids []int64, users map[int64]stats.UserShare) []*yourspotifyv1.ListenerShare {
	out := make([]*yourspotifyv1.ListenerShare, 0, len(ids))
	for _, id := range ids {
		share := users[id]
		out = append(out, &yourspotifyv1.ListenerShare{
			UserId: strconv.FormatInt(id, 10), Listens: uint64(max(share.Plays, 0)), Share: share.Share,
		})
	}
	return out
}

func (s *Service) collaborativeUsers(ctx context.Context, userID int64, requested []string) ([]int64, error) {
	ids := []int64{userID}
	err := s.db.ReadStats(ctx, func(q *storedb.Queries) error {
		if err := requireAffinity(ctx, q); err != nil {
			return err
		}
		if len(requested) > collaboratorLimit {
			return connect.NewError(connect.CodeInvalidArgument, "select at most 50 collaborators")
		}
		seen := map[int64]bool{userID: true}
		for _, raw := range requested {
			id, err := strconv.ParseInt(raw, 10, 64)
			if err != nil || id <= 0 || strconv.FormatInt(id, 10) != raw {
				return connect.NewError(connect.CodeInvalidArgument, "invalid collaborator ID")
			}
			if seen[id] {
				continue
			}
			if _, err := q.GetUser(ctx, id); err != nil {
				if errors.Is(err, sql.ErrNoRows) {
					return connect.NewError(connect.CodeInvalidArgument, "unknown collaborator")
				}
				return err
			}
			seen[id] = true
			ids = append(ids, id)
		}
		if len(ids) == 1 {
			return connect.NewError(connect.CodeInvalidArgument, "select at least one collaborator")
		}
		return nil
	})
	return ids, err
}
