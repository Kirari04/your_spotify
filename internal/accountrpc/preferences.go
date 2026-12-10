package accountrpc

import (
	"context"
	"database/sql"
	"regexp"
	"time"

	"connectrpc.com/connect/v2"
	v1 "github.com/Kirari04/your_spotify/internal/gen/yourspotify/v1"
	"github.com/Kirari04/your_spotify/internal/storage"
	"github.com/Kirari04/your_spotify/internal/storage/storedb"
)

// Locale identifiers used for date formatting have a language, an optional
// script, and an optional alphabetic or numeric region.
var dateLocale = regexp.MustCompile(`^[A-Za-z]{2,3}(-[A-Za-z]{4})?(-([A-Za-z]{2}|[0-9]{3}))?$`)

func (s *service) GetPreferences(ctx context.Context, _ *v1.GetPreferencesRequest) (*v1.GetPreferencesResponse, error) {
	ctx, cancel := context.WithTimeout(ctx, trackingReadTimeout)
	defer cancel()
	id, err := s.owner(ctx)
	if err != nil {
		return nil, err
	}
	var account storedb.GetAccountPreferencesRow
	var interruptions []storedb.SpotifyTrackingInterruption
	var ranges []storedb.HistoryImportSourceRange
	err = s.db.ReadStats(ctx, func(q *storedb.Queries) error {
		if account, err = q.GetAccountPreferences(ctx, id); err != nil {
			return err
		}
		interruptions, err = q.ListSpotifyTrackingInterruptions(ctx, id)
		if err == nil && len(interruptions) > 0 {
			ranges, err = q.ListSpotifyTrackingImportRanges(ctx, id)
		}
		return err
	})
	if err != nil {
		return nil, ownerError(ctx, err)
	}
	return &v1.GetPreferencesResponse{
		Preferences: preferences(account.UserSetting),
		DisplayName: account.DisplayName,
		ShareToken:  account.ShareToken.String,
		Tracking:    trackingStatus(account.RecordedSinceMS, account.LastCheckedAtMS, account.InterruptionCount, interruptions, ranges),
	}, nil
}

func (s *service) UpdatePreferences(ctx context.Context, req *v1.UpdatePreferencesRequest) (*v1.UpdatePreferencesResponse, error) {
	id, err := s.owner(ctx)
	if err != nil {
		return nil, err
	}
	if err := validatePreferences(req); err != nil {
		return nil, err
	}
	var saved storedb.UserSetting
	err = s.db.Write(ctx, func(tx *storage.Tx) error {
		current, err := tx.GetUserSettings(ctx, id)
		if err != nil {
			return err
		}
		saved = applyPreferences(current, req)
		if saved == current {
			return nil
		}
		return tx.PutUserSettings(ctx, storedb.PutUserSettingsParams{
			UserID: id, HistoryLine: saved.HistoryLine, PreferredStatsPeriod: saved.PreferredStatsPeriod,
			NbElements: saved.NbElements, MetricUsed: saved.MetricUsed, DarkMode: saved.DarkMode,
			Timezone: saved.Timezone, DateFormat: saved.DateFormat, WeekStartsOn: saved.WeekStartsOn,
		})
	})
	if err != nil {
		return nil, ownerError(ctx, err)
	}
	return &v1.UpdatePreferencesResponse{Preferences: preferences(saved)}, nil
}

func validatePreferences(req *v1.UpdatePreferencesRequest) error {
	if req.Theme != nil {
		switch *req.Theme {
		case "follow", "dark", "light":
		default:
			return connect.NewError(connect.CodeInvalidArgument, "theme must be follow, dark or light")
		}
	}
	if req.Timezone != nil && *req.Timezone != "" {
		zone := *req.Timezone
		if _, err := time.LoadLocation(zone); err != nil || zone == "Local" {
			return connect.NewError(connect.CodeInvalidArgument, "timezone must be an IANA timezone or empty")
		}
	}
	if req.DateFormat != nil && *req.DateFormat != "default" && !dateLocale.MatchString(*req.DateFormat) {
		return connect.NewError(connect.CodeInvalidArgument, "date_format must be a locale tag or default")
	}
	if req.GetWeekStartsOn() > 6 {
		return connect.NewError(connect.CodeInvalidArgument, "week_starts_on must be between 0 and 6")
	}
	if req.Metric != nil {
		switch *req.Metric {
		case "number", "duration":
		default:
			return connect.NewError(connect.CodeInvalidArgument, "metric must be number or duration")
		}
	}
	if req.StatsPeriod != nil {
		if _, ok := statsPeriod(*req.StatsPeriod); !ok {
			return connect.NewError(connect.CodeInvalidArgument, "stats_period must be 24h, 7d, 30d, 12m or all")
		}
	}
	if req.TopItems != nil && (*req.TopItems < 5 || *req.TopItems > 50) {
		return connect.NewError(connect.CodeInvalidArgument, "top_items must be between 5 and 50")
	}
	return nil
}

func applyPreferences(current storedb.UserSetting, req *v1.UpdatePreferencesRequest) storedb.UserSetting {
	if req.Theme != nil {
		current.DarkMode = *req.Theme
	}
	if req.Timezone != nil {
		current.Timezone = sql.NullString{String: *req.Timezone, Valid: *req.Timezone != ""}
	}
	if req.DateFormat != nil {
		current.DateFormat = *req.DateFormat
	}
	if req.WeekStartsOn != nil {
		current.WeekStartsOn = int64(*req.WeekStartsOn)
	}
	if req.Metric != nil {
		current.MetricUsed = *req.Metric
	}
	if req.StatsPeriod != nil {
		current.PreferredStatsPeriod, _ = statsPeriod(*req.StatsPeriod)
	}
	if req.TopItems != nil {
		current.NbElements = int64(*req.TopItems)
	}
	if req.GroupHistory != nil {
		current.HistoryLine = *req.GroupHistory
	}
	return current
}

func preferences(settings storedb.UserSetting) *v1.Preferences {
	return &v1.Preferences{
		Theme: settings.DarkMode, Timezone: settings.Timezone.String, DateFormat: settings.DateFormat,
		WeekStartsOn: uint32(settings.WeekStartsOn), Metric: settings.MetricUsed, StatsPeriod: storedStatsPeriod(settings.PreferredStatsPeriod),
		TopItems: uint32(settings.NbElements), GroupHistory: settings.HistoryLine,
	}
}

// statsPeriod returns the default statistics window for a requested value.
// Statistics pages open on a rolling window: the last 24 hours, 7 or 30 days,
// 12 months, or all time. Older clients and imported settings name a
// calendar unit, which maps onto the nearest window. "day" was the default
// nobody had to choose, so it maps onto the 30-day default instead of 24h.
func statsPeriod(value string) (string, bool) {
	switch value {
	case "24h", "7d", "30d", "12m", "all":
		return value, true
	case "day", "month":
		return "30d", true
	case "week":
		return "7d", true
	case "year":
		return "12m", true
	}
	return "", false
}

func storedStatsPeriod(value string) string {
	if period, ok := statsPeriod(value); ok {
		return period
	}
	return "30d"
}
