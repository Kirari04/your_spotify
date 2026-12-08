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

func (s *Store) ReadBudget(ctx context.Context, from, through time.Time) (int, []spotify.UsageHour, error) {
	prefs, err := s.db.Read().GetInstanceSettings(ctx)
	if err != nil {
		return 0, nil, err
	}
	rows, err := s.db.Read().ListSpotifyUsage(ctx, storedb.ListSpotifyUsageParams{
		FirstHourMS: firstMillisecondAtOrAfter(from),
		EndHourMS:   through.UnixMilli() + 1,
	})
	if err != nil {
		return 0, nil, err
	}

	var hours []spotify.UsageHour
	for _, row := range rows {
		if row.Dimension != "source" {
			continue
		}
		at := time.UnixMilli(row.HourMS).UTC()
		if len(hours) == 0 || !hours[len(hours)-1].Hour.Equal(at) {
			hours = append(hours, spotify.UsageHour{Hour: at})
		}
		hour := &hours[len(hours)-1]
		hour.Total += int(row.Count)
		if row.Label == string(spotify.SourceImport) || row.Label == string(spotify.SourceISRC) {
			hour.Background += int(row.Count)
		}
	}
	return int(prefs.SpotifyDailyBudget), hours, nil
}

func (s *Store) RecordRequest(ctx context.Context, event spotify.RequestEvent) error {
	return s.db.Write(ctx, func(tx *storage.Tx) error {
		err := tx.RecordSpotifyRequest(ctx, storedb.RecordSpotifyRequestParams{
			HourMS: event.SentAt.UTC().Truncate(time.Hour).UnixMilli(),
			Source: string(event.Source), Outcome: string(event.Outcome),
		})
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
