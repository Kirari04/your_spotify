package migrationdb

import (
	"context"
	"database/sql"
	"errors"
	"maps"
	"time"

	"github.com/Kirari04/your_spotify/internal/mongomigrate"
	"github.com/Kirari04/your_spotify/internal/spotify"
	"github.com/Kirari04/your_spotify/internal/storage"
	"github.com/Kirari04/your_spotify/internal/storage/storedb"
)

func writePreferences(ctx context.Context, tx *storage.Tx, row *mongomigrate.Preferences) (projection, error) {
	p := projection{id: key(1), details: row}
	err := tx.PutInstanceSettings(ctx, storedb.PutInstanceSettingsParams{
		AllowRegistrations: row.AllowRegistrations, AllowAffinity: row.AllowAffinity, SpotifyDailyBudget: row.SpotifyDailyBudget,
	})
	if err != nil {
		return p, err
	}
	if err := tx.ClearMongoSpotifyBlock(ctx); err != nil {
		return p, err
	}
	if row.SpotifyBlock != nil {
		err = tx.PutSpotifyBlock(ctx, storedb.PutSpotifyBlockParams{Kind: row.SpotifyBlock.Kind, UntilMS: row.SpotifyBlock.Until.UnixMilli()})
	}
	return p, err
}

func verifyPreferences(ctx context.Context, q *storedb.Queries, mapping storedb.MongoSourceRecord) error {
	want, err := decodeDetails[mongomigrate.Preferences](mapping)
	if err != nil {
		return err
	}
	got, err := q.GetInstanceSettings(ctx)
	if err != nil {
		return err
	}
	if got.ID != mapping.DestinationID.Int64 || got.AllowRegistrations != want.AllowRegistrations ||
		got.AllowAffinity != want.AllowAffinity || got.SpotifyDailyBudget != want.SpotifyDailyBudget {
		return errors.New("instance settings differ from migrated preferences")
	}
	block, err := q.GetSpotifyBlock(ctx)
	if want.SpotifyBlock == nil && errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	if want.SpotifyBlock == nil || want.SpotifyBlock.Kind != block.Kind || want.SpotifyBlock.Until.UnixMilli() != block.UntilMS {
		return errors.New("Spotify block differs from migrated preferences")
	}
	return nil
}

func writeUsage(ctx context.Context, tx *storage.Tx, row *mongomigrate.SpotifyUsage) (projection, error) {
	hour := row.Hour.UnixMilli()
	p := projection{id: key(hour), details: row}
	if err := tx.ClearMongoUsageHour(ctx, hour); err != nil {
		return p, err
	}
	for dimension, counts := range usageDimensions(row) {
		for label, count := range counts {
			err := tx.PutMongoUsage(ctx, storedb.PutMongoUsageParams{HourMS: hour, Dimension: dimension, Label: label, Count: count})
			if err != nil {
				return p, err
			}
		}
	}
	bucket, total := recentUsage(row)
	if total == 0 {
		return p, tx.ClearMongoRecentRequests(ctx, bucket)
	}
	return p, tx.PutMongoRecentRequests(ctx, storedb.PutMongoRecentRequestsParams{BucketMS: bucket, Count: total})
}

// recentUsage places the hour's attempts in the rolling-hour bucket at the end
// of that hour, so they leave the rolling hour no earlier than the attempts
// themselves would. The bucket depends only on the hour, so a resumed
// migration overwrites the same bucket instead of adding to another one.
// Each hour has its own bucket, and the migration has exclusive use of the
// database, so the bucket holds only this hour's attempts.
func recentUsage(row *mongomigrate.SpotifyUsage) (bucketMS, total int64) {
	for _, count := range row.Sources {
		total += count
	}
	end := row.Hour.UTC().Truncate(time.Hour).Add(time.Hour - spotify.RecentBucketSize)
	return end.UnixMilli(), total
}

func usageDimensions(row *mongomigrate.SpotifyUsage) map[string]map[string]int64 {
	return map[string]map[string]int64{"source": row.Sources, "outcome": row.Outcomes}
}

func verifyUsage(ctx context.Context, q *storedb.Queries, mapping storedb.MongoSourceRecord) error {
	want, err := decodeDetails[mongomigrate.SpotifyUsage](mapping)
	if err != nil {
		return err
	}
	hour := mapping.DestinationID.Int64
	if want.Hour.UnixMilli() != hour {
		return errors.New("Spotify usage bucket has the wrong timestamp")
	}
	rows, err := q.ListMongoUsageHour(ctx, hour)
	if err != nil {
		return err
	}
	got := usageDimensions(&mongomigrate.SpotifyUsage{Sources: map[string]int64{}, Outcomes: map[string]int64{}})
	for _, row := range rows {
		got[row.Dimension][row.Label] = row.Count
	}
	if !maps.Equal(got["source"], want.Sources) || !maps.Equal(got["outcome"], want.Outcomes) {
		return errors.New("Spotify usage differs from migrated request counts")
	}
	bucket, total := recentUsage(&want)
	recent, err := q.GetMongoRecentRequests(ctx, bucket)
	if errors.Is(err, sql.ErrNoRows) {
		err = nil
	}
	if err != nil {
		return err
	}
	if recent != total {
		return errors.New("rolling-hour Spotify usage differs from migrated request counts")
	}
	return nil
}

func writeLimitEvent(ctx context.Context, tx *storage.Tx, row *mongomigrate.SpotifyLimitEvent, existing sql.NullInt64) (projection, error) {
	var p projection
	metadata, err := jsonText(struct {
		Requests24h map[string]int64
		SinceBan    *int64
	}{row.Requests24h, row.SinceBan})
	if err != nil {
		return p, err
	}
	id, err := tx.UpsertMongoLimitEvent(ctx, storedb.UpsertMongoLimitEventParams{
		ID: existing, StartedAtMS: row.At.UnixMilli(), LastAtMS: row.LastAt.UnixMilli(), Kind: row.Kind,
		Source: row.Source, Endpoint: row.Endpoint, Count: row.Count, GaveUp: row.GaveUp, UntilMS: millis(row.Until),
		RetryAfter: stringValue(row.RetryAfter), Body: row.Body, MetadataJSON: metadata,
	})
	p.id = key(id)
	return p, err
}
