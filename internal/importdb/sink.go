package importdb

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"strconv"
	"time"

	"github.com/Kirari04/your_spotify/internal/historyimport"
	"github.com/Kirari04/your_spotify/internal/spotify"
	"github.com/Kirari04/your_spotify/internal/storage"
	"github.com/Kirari04/your_spotify/internal/storage/storedb"
)

const checkpointVersion = 1

type savedCheckpoint struct {
	Version int
	historyimport.Checkpoint
}

func readCheckpoint(row storedb.ImportJob) (historyimport.Checkpoint, error) {
	if row.Checkpoint == "" || row.Checkpoint == "{}" {
		if row.Position != 0 {
			return historyimport.Checkpoint{}, fmt.Errorf("%w: missing checkpoint for existing progress", historyimport.ErrInvalidImport)
		}
		return historyimport.Checkpoint{}, nil
	}
	var saved savedCheckpoint
	if err := decodeSaved(row.Checkpoint, &saved); err != nil {
		return historyimport.Checkpoint{}, err
	}
	if saved.Version != checkpointVersion {
		return historyimport.Checkpoint{}, fmt.Errorf("%w: unknown checkpoint version", historyimport.ErrInvalidImport)
	}
	return saved.Checkpoint, nil
}

func (s *Store) Checkpoint(ctx context.Context, job historyimport.Job) (historyimport.Checkpoint, error) {
	row, err := historyJob(ctx, s.db.Read(), job)
	if err != nil {
		return historyimport.Checkpoint{}, err
	}
	return readCheckpoint(row)
}

// Commit checks the active scheduler claim and engine checkpoint under the
// same writer transaction as the listen mutations.
func (s *Store) Commit(ctx context.Context, job historyimport.Job, batch historyimport.Batch) error {
	if err := validateBatch(job.Format, batch); err != nil {
		return err
	}
	checkpoint, err := json.Marshal(savedCheckpoint{checkpointVersion, batch.After})
	if err != nil {
		return err
	}
	err = s.db.Write(ctx, func(tx *storage.Tx) error {
		row, err := historyJob(ctx, tx.Queries, job)
		if err != nil {
			return err
		}
		stored, err := readCheckpoint(row)
		if err != nil {
			return err
		}
		if stored != batch.Before {
			return ErrCheckpointConflict
		}
		// The engine owns progress. The scheduler owns job status and retry metadata.
		_, err = tx.UpdateImportJob(ctx, storedb.UpdateImportJobParams{
			ID: row.ID, ExpectedRevision: row.Revision, Status: row.Status, RetryAtMS: row.RetryAtMS,
			MetadataJSON: row.MetadataJSON, NowMS: time.Now().UnixMilli(), Total: sql.NullInt64{
				Int64: batch.After.TotalRows, Valid: batch.After.Validated,
			}, Position: batch.After.NextRow, Checkpoint: string(checkpoint),
		})
		if errors.Is(err, sql.ErrNoRows) {
			return ErrCheckpointConflict
		}
		if err != nil {
			return err
		}
		for file, span := range batch.SourceRanges {
			if err := tx.PutHistoryImportSourceRange(ctx, storedb.PutHistoryImportSourceRangeParams{
				JobID: row.ID, FileIndex: int64(file), FirstMS: span.FirstMS, LastMS: span.LastMS,
			}); err != nil {
				return err
			}
		}
		for _, move := range batch.Moves {
			if err := moveListen(ctx, tx, row.UserID, move); err != nil {
				return err
			}
		}
		for _, candidate := range batch.Candidates {
			if err := insertCandidate(ctx, tx, row, job.Format, candidate); err != nil {
				return err
			}
		}
		return nil
	})
	if err == nil {
		s.processed.Add(uint64(batch.After.NextRow - batch.Before.NextRow))
	}
	return err
}

func validateBatch(format historyimport.Format, batch historyimport.Batch) error {
	before, after := batch.Before, batch.After
	if before.Done || before == after || !after.Validated ||
		(before.Validated && before.TotalRows != after.TotalRows) ||
		(!before.Validated && before != (historyimport.Checkpoint{})) ||
		after.NextRow < before.NextRow || after.NextRow > after.TotalRows ||
		after.NextMove < before.NextMove || len(batch.Moves) != after.NextMove-before.NextMove ||
		int64(len(batch.Candidates)) > after.NextRow-before.NextRow ||
		(before.Validated && len(batch.SourceRanges) > 0) ||
		(after.Done && after.NextRow != after.TotalRows) ||
		(format == historyimport.Privacy && after.NextMove != 0) {
		return fmt.Errorf("%w: invalid checkpoint transition", historyimport.ErrInvalidImport)
	}
	return nil
}

const minPlaybackMS, maxPlaybackMS = -62135596800000, 253402300799999

func moveListen(ctx context.Context, tx *storage.Tx, userID int64, move historyimport.ListenMove) error {
	id, err := strconv.ParseInt(move.ID, 10, 64)
	if err != nil || id <= 0 || move.ToMS < minPlaybackMS || move.ToMS > maxPlaybackMS {
		return fmt.Errorf("%w: invalid listen move", historyimport.ErrInvalidImport)
	}
	window := historyimport.ExtendedDuplicate.Milliseconds()
	count, err := tx.MoveHistoryImportListen(ctx, storedb.MoveHistoryImportListenParams{
		ListenID: id, UserID: userID, FromMS: move.FromMS, ToMS: move.ToMS,
		FirstMS: move.ToMS - window + 1, LastMS: move.ToMS + window - 1,
	})
	if err != nil || count == 0 {
		return err
	}
	return recordFirstListen(ctx, tx, userID, move.ToMS)
}

func recordFirstListen(ctx context.Context, tx *storage.Tx, userID, at int64) error {
	return tx.SetEarlierFirstListen(ctx, storedb.SetEarlierFirstListenParams{
		UserID: userID, PlayedAtMS: sql.NullInt64{Int64: at, Valid: true},
	})
}

func insertCandidate(ctx context.Context, tx *storage.Tx, job storedb.ImportJob, format historyimport.Format, c historyimport.Candidate) error {
	if c.Track.ID == "" || len(c.Track.ArtistIDs) == 0 || c.Track.ArtistIDs[0] == "" {
		return nil
	}
	if c.Track.DurationMS < 0 || c.Track.DurationMS > math.MaxUint32 ||
		c.PlayedAtMS < minPlaybackMS || c.PlayedAtMS > maxPlaybackMS {
		return fmt.Errorf("%w: invalid resolved playback time or duration", historyimport.ErrInvalidImport)
	}
	track, err := tx.GetTrackBySpotifyID(ctx, c.Track.ID)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	staged, err := loadCatalog(ctx, tx.Queries, job.ID, c.Track.ID)
	if err != nil {
		return err
	}
	isrc := spotify.NormalizeISRC(c.Track.ISRC)
	if isrc == "" && staged != nil {
		isrc = spotify.NormalizeISRC(staged.ISRC)
	}
	if isrc == "" {
		isrc = track.ISRC.String
	}
	canonical, err := canonicalMatch(ctx, tx, track, isrc)
	if err != nil {
		return err
	}
	duplicate, err := candidateDuplicate(ctx, tx, job.UserID, format, c, track.ID, canonical, isrc)
	if err != nil || duplicate {
		return err
	}

	input, err := storePlaybackCatalog(ctx, tx, track, isrc, c.Track, staged)
	if err != nil {
		return err
	}
	if canonical != 0 && canonical != input.OriginalTrackID && !track.MergedInto.Valid {
		if err := tx.MergeTracks(ctx, input.OriginalTrackID, canonical); err != nil {
			return err
		}
	}
	input.UserID, input.PlayedAt = job.UserID, time.UnixMilli(c.PlayedAtMS).UTC()
	id, err := tx.InsertListen(ctx, input)
	if err != nil {
		return err
	}
	if err := tx.MarkHistoryImportedListen(ctx, id); err != nil {
		return err
	}
	if err := tx.TrackImportJobListen(ctx, storedb.TrackImportJobListenParams{JobID: job.ID, ListenID: id}); err != nil {
		return err
	}
	return recordFirstListen(ctx, tx, job.UserID, c.PlayedAtMS)
}

func canonicalMatch(ctx context.Context, tx *storage.Tx, track storedb.Track, isrc string) (int64, error) {
	if track.MergedInto.Valid {
		return track.MergedInto.Int64, nil
	}
	if isrc == "" {
		return track.ID, nil
	}
	id, err := tx.GetHistoryImportISRCMatch(ctx, nullableText(isrc))
	if errors.Is(err, sql.ErrNoRows) {
		return track.ID, nil
	}
	// The track may be gaining an ISRC now. An older root keeps its identity.
	if err == nil && track.ID != 0 && track.ID < id {
		return track.ID, nil
	}
	return id, err
}

func candidateDuplicate(ctx context.Context, tx *storage.Tx, userID int64, format historyimport.Format, c historyimport.Candidate, actual, canonical int64, isrc string) (bool, error) {
	var requested int64
	if c.RequestedID != "" && c.RequestedID != c.Track.ID {
		track, err := tx.GetTrackBySpotifyID(ctx, c.RequestedID)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return false, err
		}
		requested = track.ID
	}
	window := historyimport.DuplicateWindow(format).Milliseconds()
	args := storedb.FindDuplicateListenParams{
		UserID: userID, FirstMS: c.PlayedAtMS - window + 1, LastMS: c.PlayedAtMS + window - 1,
	}
	for i, id := range [...]int64{canonical, actual, requested} {
		if id == 0 || (i > 0 && id == canonical) || (i == 2 && id == actual) {
			continue
		}
		args.TrackID = id
		_, err := tx.FindDuplicateListen(ctx, args)
		if !errors.Is(err, sql.ErrNoRows) {
			return err == nil, err
		}
		_, err = tx.FindHistoryImportRawDuplicate(ctx, storedb.FindHistoryImportRawDuplicateParams(args))
		if !errors.Is(err, sql.ErrNoRows) {
			return err == nil, err
		}
	}
	if isrc == "" && canonical != 0 && canonical != actual {
		root, err := tx.GetTrack(ctx, canonical)
		if err != nil {
			return false, err
		}
		isrc = root.ISRC.String
	}
	if isrc == "" {
		return false, nil
	}
	// Older roots may have gained an ISRC without joining an existing family.
	// Check every family with the code while leaving their catalog links alone.
	_, err := tx.FindHistoryImportISRCDuplicate(ctx, storedb.FindHistoryImportISRCDuplicateParams{
		UserID: userID, FirstMS: args.FirstMS, LastMS: args.LastMS, ISRC: nullableText(isrc),
	})
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	return err == nil, err
}
