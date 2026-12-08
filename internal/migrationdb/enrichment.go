package migrationdb

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"math"
	"strings"
	"time"

	"github.com/Kirari04/your_spotify/internal/mongomigrate"
	"github.com/Kirari04/your_spotify/internal/spotify"
	"github.com/Kirari04/your_spotify/internal/storage"
	"github.com/Kirari04/your_spotify/internal/storage/storedb"
)

func writeISRCLookup(ctx context.Context, tx *storage.Tx, row *mongomigrate.ISRCLookup) (projection, error) {
	p := projection{details: row}
	track, err := tx.GetTrackBySpotifyID(ctx, row.TrackID)
	if errors.Is(err, sql.ErrNoRows) {
		p.issue("unresolved-isrc-lookup-track")
		return p, nil
	}
	if err != nil {
		return p, err
	}
	cache := isrcLookupCache(row, track.ID)
	if row.FetchedAt.IsZero() || (row.ISRC != nil && !cache.ISRC.Valid) {
		p.issue("invalid-isrc-lookup-result")
		return p, nil
	}
	previous, err := tx.GetMongoSourceByDestination(ctx, storedb.GetMongoSourceByDestinationParams{
		Collection: string(mongomigrate.ISRCLookups), DestinationID: key(track.ID),
	})
	if err == nil && previous.SourceID != string(row.SourceID) {
		prior, err := decodeDetails[mongomigrate.ISRCLookup](previous)
		if err != nil {
			return p, err
		}
		const issue = "superseded-isrc-lookup"
		order := row.FetchedAt.Compare(prior.FetchedAt)
		if order < 0 || (order == 0 && row.SourceID < prior.SourceID) {
			p.issue(issue)
			return p, nil
		}
		if err := supersedeEnrichmentRecord(ctx, tx.Queries, previous, issue); err != nil {
			return p, err
		}
	} else if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return p, err
	}
	p.id = key(track.ID)
	return p, tx.PutMongoISRCEnrichmentLookup(ctx, cache)
}

func isrcLookupCache(row *mongomigrate.ISRCLookup, trackID int64) storedb.PutMongoISRCEnrichmentLookupParams {
	// Match the catalog migration's normalization so these codes can form
	// merge groups with codes already on legacy tracks.
	code := strings.ToUpper(strings.ReplaceAll(strings.TrimSpace(stringValue(row.ISRC).String), "-", ""))
	return storedb.PutMongoISRCEnrichmentLookupParams{TrackID: trackID, ISRC: nonempty(code), FetchedAtMS: row.FetchedAt.UnixMilli()}
}

func verifyISRCLookup(ctx context.Context, q *storedb.Queries, mapping storedb.MongoSourceRecord) error {
	source, err := decodeDetails[mongomigrate.ISRCLookup](mapping)
	if err != nil {
		return err
	}
	track, err := q.GetTrack(ctx, mapping.DestinationID.Int64)
	if err != nil {
		return err
	}
	got, err := q.GetMongoISRCEnrichmentLookup(ctx, track.ID)
	if err != nil {
		return err
	}
	want := isrcLookupCache(&source, track.ID)
	if track.SpotifyID != source.TrackID || got.ISRC != want.ISRC || got.FetchedAtMS != want.FetchedAtMS ||
		got.Attempts != 0 || got.RetryAtMS.Valid {
		return errors.New("ISRC lookup differs from migrated result")
	}
	return nil
}

type mergeJobDetails struct {
	Job             *mongomigrate.ISRCMergeJob
	StartedByUserID sql.NullInt64
}

const isrcJobID = 1

func writeISRCMergeJob(ctx context.Context, tx *storage.Tx, row *mongomigrate.ISRCMergeJob) (projection, error) {
	p := projection{}
	owner, err := getMapping(ctx, tx.Queries, mongomigrate.Users, row.StartedBy)
	if err != nil {
		return p, err
	}
	p.details = mergeJobDetails{Job: row, StartedByUserID: owner.DestinationID}
	admin, ownerIssue, err := isrcJobAdmin(ctx, tx.Queries, owner.DestinationID)
	if err != nil {
		return p, err
	}
	if ownerIssue != "" {
		p.issue(ownerIssue)
	}
	job, valid := isrcJobState(row, admin)
	if !valid {
		p.issue("invalid-isrc-merge-job")
		return p, nil
	}
	if row.Applying {
		p.issue("interrupted-isrc-merge-apply")
	}
	previous, err := tx.GetMongoSourceByDestination(ctx, storedb.GetMongoSourceByDestinationParams{
		Collection: string(mongomigrate.ISRCMergeJobs), DestinationID: key(isrcJobID),
	})
	if err == nil && previous.SourceID != string(row.SourceID) {
		const issue = "superseded-isrc-merge-job"
		if string(row.SourceID) < previous.SourceID {
			p.issue(issue)
			return p, nil
		}
		if err := supersedeEnrichmentRecord(ctx, tx.Queries, previous, issue); err != nil {
			return p, err
		}
	} else if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return p, err
	}
	p.id = key(isrcJobID)
	return p, tx.PutMongoISRCEnrichmentJob(ctx, storedb.PutMongoISRCEnrichmentJobParams{
		OwnerID: job.OwnerID, LookupState: job.LookupState, RetryAtMS: job.RetryAtMS, SlowdownMS: job.SlowdownMS,
		ApplyCompletedAtMS: job.ApplyCompletedAtMS, TracksMerged: job.TracksMerged, ListensRepointed: job.ListensRepointed,
	})
}

func supersedeEnrichmentRecord(ctx context.Context, q *storedb.Queries, previous storedb.MongoSourceRecord, issue string) error {
	var issues []string
	if err := json.Unmarshal([]byte(previous.IssuesJSON), &issues); err != nil {
		return err
	}
	p := projection{details: json.RawMessage(previous.DetailsJSON), issues: append(issues, issue)}
	return p.save(ctx, q, mongomigrate.Collection(previous.Collection), mongomigrate.SourceID(previous.SourceID))
}

func isrcJobAdmin(ctx context.Context, q *storedb.Queries, ownerID sql.NullInt64) (sql.NullInt64, string, error) {
	if !ownerID.Valid {
		return sql.NullInt64{}, "unresolved-merge-job-owner", nil
	}
	user, err := q.GetUser(ctx, ownerID.Int64)
	if err != nil {
		return sql.NullInt64{}, "", err
	}
	if !user.Admin {
		return sql.NullInt64{}, "merge-job-owner-not-admin", nil
	}
	return ownerID, "", nil
}

func isrcJobState(row *mongomigrate.ISRCMergeJob, adminID sql.NullInt64) (storedb.ISRCEnrichmentJob, bool) {
	if row.Key != "job" {
		return storedb.ISRCEnrichmentJob{}, false
	}
	job := storedb.ISRCEnrichmentJob{
		ID: isrcJobID, OwnerID: adminID, SlowdownMS: (3 * spotify.DefaultMinDelay / 2).Milliseconds(),
	}
	if row.SlowdownMS != nil {
		const maxSlowdownMS = float64(16 * spotify.DefaultMinDelay / time.Millisecond)
		job.SlowdownMS = int64(math.Ceil(min(*row.SlowdownMS, maxSlowdownMS)))
	}
	switch reason := stringValue(row.StoppedReason).String; reason {
	case "not-started", "paused", "reauth", "user-missing":
		job.LookupState = reason
	case "":
		switch {
		case !adminID.Valid:
			job.LookupState = "user-missing"
		case row.BudgetWait:
			job.LookupState = "budget"
			job.RetryAtMS = millis(row.RateLimitedUntil)
		case row.RateLimitedUntil != nil:
			job.LookupState = "rate-limited"
			job.RetryAtMS = key(row.RateLimitedUntil.Add(spotify.ResumeMargin).UnixMilli())
		default:
			job.LookupState = "running"
		}
	default:
		return storedb.ISRCEnrichmentJob{}, false
	}
	// Legacy applying has no durable cursor. The next apply starts from the
	// current catalog, retaining the last completed result until then.
	if last := row.LastApply; last != nil {
		if last.TracksMerged < 0 || last.ListensRepointed < 0 {
			return storedb.ISRCEnrichmentJob{}, false
		}
		if !last.At.IsZero() {
			job.ApplyCompletedAtMS = key(last.At.UnixMilli())
		}
		job.TracksMerged = last.TracksMerged
		job.ListensRepointed = last.ListensRepointed
	}
	return job, true
}

func verifyISRCMergeJob(ctx context.Context, q *storedb.Queries, mapping storedb.MongoSourceRecord) error {
	details, err := decodeDetails[mergeJobDetails](mapping)
	if err != nil {
		return err
	}
	owner, err := getMapping(ctx, q, mongomigrate.Users, details.Job.StartedBy)
	if err != nil {
		return err
	}
	admin, _, err := isrcJobAdmin(ctx, q, owner.DestinationID)
	if err != nil {
		return err
	}
	got, err := q.GetISRCEnrichmentJob(ctx)
	if err != nil {
		return err
	}
	want, valid := isrcJobState(details.Job, admin)
	if !valid || owner.DestinationID != details.StartedByUserID || got.ID != mapping.DestinationID.Int64 || got != want {
		return errors.New("ISRC job differs from migrated workflow")
	}
	return nil
}

func musicBrainzCache(row *mongomigrate.Artist, artistID int64) (storedb.PutMusicBrainzEnrichmentGenresParams, bool, error) {
	if len(row.MBGenres) == 0 && row.MBGenresFetchedAt == nil {
		return storedb.PutMusicBrainzEnrichmentGenresParams{}, false, nil
	}
	genres := row.MBGenres
	var retryAt sql.NullInt64
	switch {
	case row.MBGenresFetchedAt == nil:
		// Genres without a timestamp are usable while a refresh is pending.
		retryAt = key(0)
	case len(genres) == 0:
		genres = []string{}
		retryAt = key(row.MBGenresFetchedAt.Add(30 * 24 * time.Hour).UnixMilli())
	}
	payload, err := jsonText(genres)
	return storedb.PutMusicBrainzEnrichmentGenresParams{
		ArtistID: artistID, SpotifyID: row.SpotifyID, GenresJSON: payload, NextAttemptAtMS: retryAt,
	}, true, err
}

func verifyMusicBrainzCache(ctx context.Context, q *storedb.Queries, row *mongomigrate.Artist, artistID int64) error {
	want, known, err := musicBrainzCache(row, artistID)
	if err != nil {
		return err
	}
	got, err := q.GetMongoMusicBrainzGenres(ctx, artistID)
	if !known && errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	if !known || got.GenresJSON != want.GenresJSON || got.NextAttemptAtMS != want.NextAttemptAtMS {
		return errors.New("MusicBrainz genres differ from migrated cache")
	}
	return nil
}
