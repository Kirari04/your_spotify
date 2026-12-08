package enrichment

import (
	"context"
	"database/sql"
	"time"

	"github.com/Kirari04/your_spotify/internal/storage"
	"github.com/Kirari04/your_spotify/internal/storage/storedb"
)

const (
	defaultPreviewPage = 20
	maxPreviewPage     = 50
	maxPreviewTracks   = 51 // Includes the primary.
	mergeBatch         = 16
)

type TrackSummary struct {
	ID, Name, Artist, Album, CoverURL string
	Plays                             int64
}

type ISRCMergeGroup struct {
	ISRC             string
	Primary          TrackSummary
	Secondaries      []TrackSummary
	SecondaryCount   int64
	ListensToRepoint int64
}

// ISRCPreview describes a page in ISRC order. Counts cover the page, including
// secondaries omitted from its summaries and standalone ISRCs to store.
type ISRCPreview struct {
	Groups                                        []ISRCMergeGroup
	TracksToMerge, ListensToRepoint, ISRCsToStore int64
	NextISRC                                      string
}

func (s *Service) PreviewISRC(ctx context.Context, afterISRC string, limit int) (ISRCPreview, error) {
	if limit <= 0 {
		limit = defaultPreviewPage
	}
	limit = min(limit, maxPreviewPage)
	queries := s.db.Read()
	codes, err := candidateCodes(ctx, queries, afterISRC, int64(limit+1))
	if err != nil {
		return ISRCPreview{}, err
	}
	var plan ISRCPreview
	if len(codes) > limit {
		codes = codes[:limit]
		plan.NextISRC = codes[limit-1]
	}
	for _, code := range codes {
		tracks, err := planTracks(ctx, queries, code, maxPreviewTracks)
		if err != nil {
			return ISRCPreview{}, err
		}
		if len(tracks) == 0 {
			continue
		}
		primary := tracks[0]
		plan.ISRCsToStore += primary.Pending
		if len(tracks) == 1 {
			continue
		}
		group := ISRCMergeGroup{
			ISRC: code, Primary: summarizeTrack(primary),
			Secondaries: make([]TrackSummary, 0, len(tracks)-1), SecondaryCount: primary.GroupSize - 1,
			ListensToRepoint: primary.GroupPlays - primary.Plays,
		}
		for _, track := range tracks[1:] {
			group.Secondaries = append(group.Secondaries, summarizeTrack(track))
		}
		plan.Groups = append(plan.Groups, group)
		plan.TracksToMerge += group.SecondaryCount
		plan.ListensToRepoint += group.ListensToRepoint
	}
	return plan, nil
}

func summarizeTrack(row storedb.ListISRCEnrichmentPlanTracksRow) TrackSummary {
	return TrackSummary{
		ID: row.SpotifyID, Name: row.Name, Artist: row.Artist,
		Album: row.Album, CoverURL: row.CoverURL, Plays: row.Plays,
	}
}

// ApplyISRC queues a resumable apply. Its worker uses the current library and
// can merge tracks with stored ISRCs even if Spotify lookups have never run.
func (s *Service) ApplyISRC(ctx context.Context) error {
	err := s.db.Write(ctx, func(tx *storage.Tx) error {
		claimed, err := tx.StartISRCEnrichmentApply(ctx)
		if err == nil && claimed == 0 {
			return ErrApplyInProgress
		}
		return err
	})
	if err == nil {
		s.wake()
	}
	return err
}

func (s *Service) applyStep(ctx context.Context, afterISRC string) error {
	// Find the next code on a reader so scanning the library never holds the
	// writer connection. Replan this code in the transaction before merging.
	codes, err := candidateCodes(ctx, s.db.Read(), afterISRC, 1)
	if err != nil {
		return err
	}
	return s.db.Write(ctx, func(tx *storage.Tx) error {
		current, err := tx.GetISRCEnrichmentJob(ctx)
		if err != nil || !current.Applying || current.ApplyAfterISRC != afterISRC {
			return err
		}
		if len(codes) == 0 {
			return tx.FinishISRCEnrichmentApply(ctx, optionalTime(time.Now()))
		}
		return mergeISRC(ctx, tx, afterISRC, codes[0])
	})
}

func mergeISRC(ctx context.Context, tx *storage.Tx, afterISRC, code string) error {
	tracks, err := planTracks(ctx, tx.Queries, code, mergeBatch+1)
	if err != nil {
		return err
	}
	progress := storedb.AdvanceISRCEnrichmentApplyParams{AfterISRC: code}
	if len(tracks) != 0 {
		primary := tracks[0]
		// Choose by all plays, including hidden ones, then by internal ID
		// (the oldest catalog entry in SQLite).
		progress.Stored, err = tx.StoreISRCEnrichmentCode(ctx, storedb.StoreISRCEnrichmentCodeParams{
			TrackID: primary.ID, ISRC: sql.NullString{String: code, Valid: true},
		})
		if err != nil {
			return err
		}
		for _, secondary := range tracks[1:] {
			if err := tx.MergeTracks(ctx, secondary.ID, primary.ID); err != nil {
				return err
			}
			progress.Merged++
			progress.Repointed += secondary.Plays
		}
		if primary.GroupSize > int64(len(tracks)) {
			progress.AfterISRC = afterISRC
		}
	}
	return tx.AdvanceISRCEnrichmentApply(ctx, progress)
}

func candidateCodes(ctx context.Context, queries *storedb.Queries, afterISRC string, limit int64) ([]string, error) {
	return queries.ListISRCEnrichmentCodes(ctx, storedb.ListISRCEnrichmentCodesParams{
		AfterISRC: sql.NullString{String: afterISRC, Valid: true}, PageSize: limit,
	})
}

func planTracks(ctx context.Context, queries *storedb.Queries, code string, limit int64) ([]storedb.ListISRCEnrichmentPlanTracksRow, error) {
	return queries.ListISRCEnrichmentPlanTracks(ctx, storedb.ListISRCEnrichmentPlanTracksParams{
		Code: sql.NullString{String: code, Valid: true}, TrackLimit: limit,
	})
}
