package maintenancerpc

import (
	"context"
	"database/sql"
	"errors"
	"strconv"
	"time"

	"github.com/Kirari04/your_spotify/internal/gen/yourspotify/v1"
	"github.com/Kirari04/your_spotify/internal/spotify"
	"github.com/Kirari04/your_spotify/internal/storage/storedb"
)

const (
	day          = 24 * time.Hour
	week         = 7 * day
	historyWeeks = 13
)

// Keep output stable and group sources unknown to this version under Other.
var usageSources = [...]spotify.Source{
	spotify.SourcePolling, spotify.SourceImport, spotify.SourceISRC,
	spotify.SourceCatalog, spotify.SourceAlbums, spotify.SourceAuth, spotify.SourcePlayer, spotify.SourceOther,
}

func (s *Service) GetSpotifyUsage(ctx context.Context, _ *yourspotifyv1.GetSpotifyUsageRequest) (*yourspotifyv1.GetSpotifyUsageResponse, error) {
	if _, err := s.requireAdmin(ctx); err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(ctx, readTimeout)
	defer cancel()
	now := time.Now().UTC()
	res := &yourspotifyv1.GetSpotifyUsageResponse{}
	err := s.db.ReadStats(ctx, func(q *storedb.Queries) error {
		return readUsage(ctx, q, now, res)
	})
	if err != nil {
		return nil, s.rpcError(ctx, "read Spotify usage", err)
	}
	return res, nil
}

func readUsage(ctx context.Context, q *storedb.Queries, now time.Time, res *yourspotifyv1.GetSpotifyUsageResponse) error {
	prefs, err := q.GetInstanceSettings(ctx)
	if err != nil {
		return err
	}
	block, err := q.GetSpotifyBlock(ctx)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	if block.UntilMS > now.UnixMilli() {
		res.Block = &yourspotifyv1.SpotifyUsageBlock{Kind: block.Kind, Until: timestamp(time.UnixMilli(block.UntilMS))}
	}

	currentHour := now.Truncate(time.Hour)
	currentDay := now.Truncate(day)
	currentWeek := currentDay.Add(-time.Duration((int(currentDay.Weekday())+6)%7) * day)
	weekStart := currentWeek.Add(-(historyWeeks - 1) * week)
	rows, err := q.ListSpotifyUsage(ctx, storedb.ListSpotifyUsageParams{
		FirstHourMS: weekStart.UnixMilli(), EndHourMS: currentHour.Add(time.Hour).UnixMilli(),
	})
	if err != nil {
		return err
	}

	hours := collectHours(rows, weekStart, currentHour)
	res.Hourly = usageBuckets(hours[len(hours)-24:], time.Hour)
	res.Daily = usageBuckets(hours[int(currentDay.Add(-29*day).Sub(weekStart)/time.Hour):], day)
	res.Weekly = usageBuckets(hours, week)
	previousHour := len(hours) - 2
	res.LastFullHour, _ = usageWindow(hours, previousHour, 1)
	res.LastDay, res.ErrorsLastDay = usageWindow(hours, len(hours)-1, 24)
	res.LastWeek, _ = usageWindow(hours, len(hours)-1, 7*24)

	var totals [len(usageSources)]uint64
	for _, hour := range hours[len(hours)-7*24:] {
		for i, count := range hour.sources {
			totals[i] += count
		}
	}
	for i, source := range usageSources {
		res.Sources = append(res.Sources, &yourspotifyv1.SpotifySourceUsage{Source: string(source), Requests: totals[i]})
	}

	budgetHours := make([]spotify.UsageHour, 0, 25)
	for _, hour := range hours[len(hours)-25:] {
		entry := spotify.UsageHour{Hour: hour.at, Total: int(hour.requests)}
		for i, source := range usageSources {
			if source.IsBackground() {
				entry.Background += int(hour.sources[i])
			}
		}
		budgetHours = append(budgetHours, entry)
	}
	budget := spotify.CalculateBudget(budgetHours, now, int(prefs.SpotifyDailyBudget))
	res.Budget = &yourspotifyv1.SpotifyUsageBudget{
		DailyLimit: uint64(budget.Budget), Used: uint64(budget.Used), Background: uint64(budget.Background),
	}
	if budget.Used >= budget.Budget {
		res.Budget.ResumesAt = timestamp(budget.Until)
	}

	limits, err := q.ListSpotifyLimitEventsInRange(ctx, storedb.ListSpotifyLimitEventsInRangeParams{
		FromMS: now.Add(-historyWeeks * week).UnixMilli(), ThroughMS: now.UnixMilli(),
	})
	if err != nil {
		return err
	}
	for _, limit := range limits {
		res.Limits = append(res.Limits, &yourspotifyv1.SpotifyRateLimit{
			Id: strconv.FormatInt(limit.ID, 10), StartedAt: timestamp(time.UnixMilli(limit.StartedAtMS)),
			LastAt: timestamp(time.UnixMilli(limit.LastAtMS)), Kind: limit.Kind, Source: limit.Source, Endpoint: limit.Endpoint,
			Count: uint64(limit.Count), GaveUp: uint64(limit.GaveUp), Until: savedTimestamp(limit.UntilMS),
			RetryAfter: limit.RetryAfter, Body: limit.Body,
		})
	}
	return nil
}

type usageHour struct {
	at                        time.Time
	requests, limited, errors uint64
	sources                   [len(usageSources)]uint64
}

func collectHours(rows []storedb.SpotifyUsage, first, last time.Time) []usageHour {
	hours := make([]usageHour, int(last.Sub(first)/time.Hour)+1)
	for i := range hours {
		hours[i].at = first.Add(time.Duration(i) * time.Hour)
	}
	for _, row := range rows {
		hour := &hours[(row.HourMS-first.UnixMilli())/time.Hour.Milliseconds()]
		count := uint64(row.Count)
		if row.Dimension == "source" {
			hour.requests += count
			hour.sources[sourceIndex(spotify.Source(row.Label))] += count
			continue
		}
		switch spotify.Outcome(row.Label) {
		case spotify.OutcomeRetried429, spotify.OutcomeBan, spotify.OutcomeQuota:
			hour.limited += count
		case spotify.OutcomeError:
			hour.errors += count
		}
	}
	return hours
}

func sourceIndex(source spotify.Source) int {
	for i, known := range usageSources {
		if known == source {
			return i
		}
	}
	return len(usageSources) - 1
}

func usageBuckets(hours []usageHour, period time.Duration) []*yourspotifyv1.SpotifyUsageBucket {
	var buckets []*yourspotifyv1.SpotifyUsageBucket
	size := int(period / time.Hour)
	for start := 0; start < len(hours); start += size {
		bucket := &yourspotifyv1.SpotifyUsageBucket{Start: timestamp(hours[start].at)}
		for _, hour := range hours[start:min(start+size, len(hours))] {
			bucket.Requests += hour.requests
			bucket.RateLimited += hour.limited
		}
		buckets = append(buckets, bucket)
	}
	return buckets
}

func usageWindow(hours []usageHour, end, size int) (*yourspotifyv1.SpotifyUsageWindow, uint64) {
	window := &yourspotifyv1.SpotifyUsageWindow{}
	var failures uint64
	start := end + 1 - size
	for _, hour := range hours[start : end+1] {
		window.Requests += hour.requests
		window.RateLimited += hour.limited
		failures += hour.errors
	}
	for _, hour := range hours[start-size : start] {
		window.PreviousRequests += hour.requests
	}
	return window, failures
}
