package accountrpc

import (
	"context"
	"database/sql"
	"errors"
	"strconv"

	"connectrpc.com/connect/v2"
	v1 "github.com/Kirari04/your_spotify/internal/gen/yourspotify/v1"
	"github.com/Kirari04/your_spotify/internal/spotify"
	"github.com/Kirari04/your_spotify/internal/storage"
	"github.com/Kirari04/your_spotify/internal/storage/storedb"
)

func (s *service) GetAdminSettings(ctx context.Context, _ *v1.GetAdminSettingsRequest) (*v1.GetAdminSettingsResponse, error) {
	actor, err := s.owner(ctx)
	if err != nil {
		return nil, err
	}
	settings, err := readAdminSettings(ctx, s.db.Read(), actor)
	if err != nil {
		return nil, rpcError(ctx, err)
	}
	return &v1.GetAdminSettingsResponse{Settings: adminSettings(settings)}, nil
}

func (s *service) UpdateAdminSettings(ctx context.Context, req *v1.UpdateAdminSettingsRequest) (*v1.UpdateAdminSettingsResponse, error) {
	actor, err := s.owner(ctx)
	if err != nil {
		return nil, err
	}
	var settings storedb.InstanceSetting
	err = s.db.Write(ctx, func(tx *storage.Tx) error {
		current, err := readAdminSettings(ctx, tx.Queries, actor)
		if err != nil {
			return err
		}
		settings = current
		if req.AllowRegistrations != nil {
			settings.AllowRegistrations = *req.AllowRegistrations
		}
		if req.AllowAffinity != nil {
			settings.AllowAffinity = *req.AllowAffinity
		}
		if req.SpotifyDailyBudget != nil {
			if *req.SpotifyDailyBudget < 2*spotify.BudgetResumeRoom {
				return connect.NewError(connect.CodeInvalidArgument, "spotify_daily_budget must be at least 500")
			}
			settings.SpotifyDailyBudget = int64(*req.SpotifyDailyBudget)
		}
		if req.SpotifyHourlyBudget != nil {
			if *req.SpotifyHourlyBudget < spotify.MinHourlyBudget {
				return connect.NewError(connect.CodeInvalidArgument, "spotify_hourly_budget must be at least 50")
			}
			settings.SpotifyHourlyBudget = int64(*req.SpotifyHourlyBudget)
		}
		if settings == current {
			return nil
		}
		if settings.SpotifyHourlyBudget != current.SpotifyHourlyBudget {
			if err := tx.PutSpotifyHourlyBudget(ctx, settings.SpotifyHourlyBudget); err != nil {
				return err
			}
		}
		return tx.PutInstanceSettings(ctx, storedb.PutInstanceSettingsParams{
			AllowRegistrations: settings.AllowRegistrations, AllowAffinity: settings.AllowAffinity,
			SpotifyDailyBudget: settings.SpotifyDailyBudget,
		})
	})
	if err != nil {
		return nil, rpcError(ctx, err)
	}
	return &v1.UpdateAdminSettingsResponse{Settings: adminSettings(settings)}, nil
}

func (s *service) ListUsers(ctx context.Context, _ *v1.ListUsersRequest) (*v1.ListUsersResponse, error) {
	ctx, cancel := context.WithTimeout(ctx, trackingReadTimeout)
	defer cancel()
	actor, err := s.owner(ctx)
	if err != nil {
		return nil, err
	}
	var rows []storedb.ListAdminAccountSummariesRow
	var interruptions []storedb.SpotifyTrackingInterruption
	var ranges []storedb.ListAdminSpotifyTrackingImportRangesRow
	err = s.db.ReadStats(ctx, func(q *storedb.Queries) error {
		if rows, err = q.ListAdminAccountSummaries(ctx, actor); err != nil {
			return err
		}
		interruptions, err = q.ListAdminSpotifyTrackingInterruptions(ctx, actor)
		if err == nil && len(interruptions) > 0 {
			ranges, err = q.ListAdminSpotifyTrackingImportRanges(ctx, actor)
		}
		return err
	})
	if err != nil {
		return nil, rpcError(ctx, err)
	}
	if len(rows) == 0 { // An authorized list always contains the calling admin.
		return nil, adminRequired()
	}
	byUser := make(map[int64][]storedb.SpotifyTrackingInterruption)
	for _, row := range interruptions {
		byUser[row.UserID] = append(byUser[row.UserID], row)
	}
	rangesByUser := make(map[int64][]storedb.HistoryImportSourceRange)
	for _, row := range ranges {
		rangesByUser[row.UserID] = append(rangesByUser[row.UserID], row.HistoryImportSourceRange)
	}
	users := make([]*v1.ListedUser, 0, len(rows))
	for _, row := range rows {
		users = append(users, &v1.ListedUser{
			Id: strconv.FormatInt(row.ID, 10), DisplayName: row.DisplayName,
			Admin: row.Admin, SpotifyReauthRequired: row.SpotifyReauthRequired, LocalUsername: row.LocalUsername,
			Tracking: trackingStatus(row.RecordedSinceMS, row.LastCheckedAtMS, row.InterruptionCount, byUser[row.ID], rangesByUser[row.ID]),
		})
	}
	return &v1.ListUsersResponse{Users: users}, nil
}

func (s *service) SetUserAdmin(ctx context.Context, req *v1.SetUserAdminRequest) (*v1.SetUserAdminResponse, error) {
	err := s.changeUser(ctx, req.GetId(), !req.GetAdmin(), func(tx *storage.Tx, id int64) error {
		return tx.SetUserAdmin(ctx, storedb.SetUserAdminParams{ID: id, Admin: req.GetAdmin()})
	})
	if err != nil {
		return nil, err
	}
	return &v1.SetUserAdminResponse{}, nil
}

func (s *service) DeleteUser(ctx context.Context, req *v1.DeleteUserRequest) (*v1.DeleteUserResponse, error) {
	err := s.changeUser(ctx, req.GetId(), true, func(tx *storage.Tx, id int64) error {
		return tx.DeleteAccount(ctx, id)
	})
	if err != nil {
		return nil, err
	}
	return &v1.DeleteUserResponse{}, nil
}

// Keep authorization, the last-admin check, and the change in one write
// transaction so two admins cannot concurrently remove the remaining admins.
func (s *service) changeUser(ctx context.Context, target string, removesAdmin bool, change func(*storage.Tx, int64) error) error {
	actorID, err := s.owner(ctx)
	if err != nil {
		return err
	}
	err = s.db.Write(ctx, func(tx *storage.Tx) error {
		actor, err := tx.GetUser(ctx, actorID)
		if err != nil {
			return ownerError(ctx, err)
		}
		if !actor.Admin {
			return adminRequired()
		}
		id, err := strconv.ParseInt(target, 10, 64)
		if err != nil || id <= 0 || strconv.FormatInt(id, 10) != target {
			return connect.NewError(connect.CodeInvalidArgument, "id must be a positive decimal account ID")
		}
		user, err := tx.GetUser(ctx, id)
		if errors.Is(err, sql.ErrNoRows) {
			return connect.NewError(connect.CodeNotFound, "account not found")
		}
		if err != nil {
			return err
		}
		if removesAdmin && user.Admin {
			count, err := tx.CountAdmins(ctx)
			if err != nil {
				return err
			}
			if count == 1 {
				return connect.NewError(connect.CodeFailedPrecondition, "the instance must retain at least one administrator")
			}
		}
		return change(tx, id)
	})
	if err != nil {
		return rpcError(ctx, err)
	}
	return nil
}

func readAdminSettings(ctx context.Context, q *storedb.Queries, actor int64) (storedb.InstanceSetting, error) {
	settings, err := q.GetAdminInstanceSettings(ctx, actor)
	if errors.Is(err, sql.ErrNoRows) {
		return settings, adminRequired()
	}
	return settings, err
}

func adminRequired() error {
	return connect.NewError(connect.CodePermissionDenied, "administrator access required")
}

func adminSettings(settings storedb.InstanceSetting) *v1.AdminSettings {
	return &v1.AdminSettings{
		AllowRegistrations: settings.AllowRegistrations, AllowAffinity: settings.AllowAffinity,
		SpotifyDailyBudget: uint32(settings.SpotifyDailyBudget), SpotifyHourlyBudget: uint32(settings.SpotifyHourlyBudget),
	}
}
