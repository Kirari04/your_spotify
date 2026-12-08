package spotifydb

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"github.com/Kirari04/your_spotify/internal/spotify"
	"github.com/Kirari04/your_spotify/internal/storage"
	"github.com/Kirari04/your_spotify/internal/storage/storedb"
)

func (s *Store) LoadBlock(ctx context.Context) (spotify.Block, error) {
	row, err := s.db.Read().GetSpotifyBlock(ctx)
	if errors.Is(err, sql.ErrNoRows) {
		return spotify.Block{}, nil
	}
	if err != nil {
		return spotify.Block{}, err
	}
	return spotify.Block{Until: time.UnixMilli(row.UntilMS).UTC(), Kind: spotify.Outcome(row.Kind)}, nil
}

func (s *Store) ReadBudget(ctx context.Context, now time.Time) (spotify.BudgetRecords, error) {
	var records spotify.BudgetRecords
	err := s.db.ReadStats(ctx, func(q *storedb.Queries) error {
		var err error
		records, err = ReadBudgetRecords(ctx, q, now)
		return err
	})
	return records, err
}

// ReadBudgetRecords reads what spotify.CalculateBudget needs at now from one snapshot.
func ReadBudgetRecords(ctx context.Context, q *storedb.Queries, now time.Time) (spotify.BudgetRecords, error) {
	prefs, err := q.GetInstanceSettings(ctx)
	if err != nil {
		return spotify.BudgetRecords{}, err
	}
	current := now.UTC().Truncate(time.Hour)
	rows, err := q.ListSpotifyUsage(ctx, storedb.ListSpotifyUsageParams{
		FirstHourMS: current.Add(-24 * time.Hour).UnixMilli(),
		EndHourMS:   current.Add(time.Hour).UnixMilli(),
	})
	if err != nil {
		return spotify.BudgetRecords{}, err
	}
	recent, err := q.ListSpotifyRecentRequests(ctx, spotify.RecentCutoff(now).UnixMilli())
	if err != nil {
		return spotify.BudgetRecords{}, err
	}

	records := spotify.BudgetRecords{Limits: BudgetLimits(prefs)}
	for _, row := range rows {
		if row.Dimension != "source" {
			continue
		}
		at := time.UnixMilli(row.HourMS).UTC()
		if len(records.Hours) == 0 || !records.Hours[len(records.Hours)-1].Hour.Equal(at) {
			records.Hours = append(records.Hours, spotify.UsageHour{Hour: at})
		}
		hour := &records.Hours[len(records.Hours)-1]
		hour.Total += int(row.Count)
		if spotify.Source(row.Label).IsBackground() {
			hour.Background += int(row.Count)
		}
	}
	for _, row := range recent {
		records.Recent = append(records.Recent, spotify.RecentBucket{
			Start: time.UnixMilli(row.BucketMS).UTC(), Total: int(row.Count),
		})
	}
	return records, nil
}

// BudgetLimits reads the background allowances from instance settings.
func BudgetLimits(prefs storedb.InstanceSetting) spotify.BudgetLimits {
	return spotify.BudgetLimits{Daily: int(prefs.SpotifyDailyBudget), Hourly: int(prefs.SpotifyHourlyBudget)}
}

func (s *Store) RecordRequest(ctx context.Context, event spotify.RequestEvent) error {
	return s.db.Write(ctx, func(tx *storage.Tx) error {
		err := tx.RecordSpotifyRequest(ctx, storedb.RecordSpotifyRequestParams{
			HourMS: event.SentAt.UTC().Truncate(time.Hour).UnixMilli(),
			Source: string(event.Source), Outcome: string(event.Outcome),
		})
		if err != nil {
			return err
		}
		err = tx.RecordSpotifyRecentRequest(ctx, event.SentAt.UTC().Truncate(spotify.RecentBucketSize).UnixMilli())
		if err != nil || event.Limit == nil {
			return err
		}
		limit := event.Limit
		if !limit.Block.Until.IsZero() {
			err := tx.PutSpotifyBlock(ctx, storedb.PutSpotifyBlockParams{
				Kind: string(limit.Block.Kind), UntilMS: limit.Block.Until.UnixMilli(),
			})
			if err != nil {
				return err
			}
		}

		kind := string(event.Outcome)
		if event.Outcome == spotify.OutcomeRetried429 {
			kind = "retried"
		}
		var gaveUp int64
		if limit.GaveUp {
			gaveUp = 1
		}
		at := event.SentAt.UnixMilli()
		_, err = tx.CreateSpotifyLimitEvent(ctx, storedb.CreateSpotifyLimitEventParams{
			StartedAtMS: at, LastAtMS: at, Kind: kind, Source: string(event.Source), Endpoint: event.Endpoint,
			Count: 1, GaveUp: gaveUp, UntilMS: optionalTime(limit.Block.Until),
			RetryAfter: optionalText(limit.RetryAfter), Body: limit.Body, MetadataJSON: "{}",
		})
		return err
	})
}

func firstMillisecondAtOrAfter(at time.Time) int64 {
	ms := at.UnixMilli()
	if at.Nanosecond()%int(time.Millisecond) != 0 {
		return ms + 1
	}
	return ms
}
