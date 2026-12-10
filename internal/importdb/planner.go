package importdb

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"slices"
	"strconv"

	"github.com/Kirari04/your_spotify/internal/historyimport"
	"github.com/Kirari04/your_spotify/internal/storage"
	"github.com/Kirari04/your_spotify/internal/storage/storedb"
)

func (s *Store) ReadPlanningState(ctx context.Context, job historyimport.Job, query historyimport.PlanningQuery) (historyimport.PlanningState, error) {
	if job.Format != historyimport.Extended || query.FromMS > query.ToMS {
		return historyimport.PlanningState{}, fmt.Errorf("%w: invalid Extended planning query", historyimport.ErrInvalidImport)
	}
	state := historyimport.PlanningState{
		Tracks: make(map[string]historyimport.StoredTrack), NewestPolled: make(map[string]bool),
	}
	err := s.db.Read().WithHistoryImportSnapshot(ctx, func(queries *storedb.Queries) error {
		row, err := historyJob(ctx, queries, job)
		if err != nil {
			return err
		}
		ids := make(map[string]bool)
		checked := make(map[string]bool)
		var pending []string
		add := func(id string) {
			if id != "" && !ids[id] {
				pending = append(pending, id)
				ids[id] = true
			}
		}
		for _, id := range query.TrackIDs {
			add(id)
		}
		args := storedb.ListHistoryImportPlanningListensParams{
			UserID: row.UserID, FirstMS: query.FromMS, LastMS: query.ToMS,
			AfterMS: query.FromMS, AfterID: math.MinInt64, PageSize: pageSize,
		}
		for {
			listens, err := queries.ListHistoryImportPlanningListens(ctx, args)
			if err != nil {
				return err
			}
			if len(state.Listens)+len(listens) > historyimport.MaxPlanningRows {
				return historyimport.ErrPlanningLimit
			}
			for _, listen := range listens {
				state.Listens = append(state.Listens, historyimport.StoredListen{
					ID: strconv.FormatInt(listen.ID, 10), TrackID: listen.SpotifyID, PlayedAtMS: listen.PlayedAtMS,
				})
				add(listen.SpotifyID)
			}
			if len(listens) < pageSize {
				break
			}
			last := listens[len(listens)-1]
			args.AfterMS, args.AfterID = last.PlayedAtMS, last.ID
		}
		for len(pending) > 0 {
			n := min(len(pending), pageSize)
			batch := pending[:n]
			pending = pending[n:]
			if err := loadTrackFacts(ctx, queries, row.ID, state.Tracks, checked, batch, add); err != nil {
				return err
			}
		}
		// Keep merge targets so recording keys can still follow the link.
		// Leave incomplete standalone export tracks eligible for the engine's
		// budgeted lookup when there is a nearby stored listen to match.
		targets := make(map[string]bool)
		for _, track := range state.Tracks {
			targets[track.MergedInto] = true
		}
		for _, id := range query.TrackIDs {
			if track := state.Tracks[id]; track.ISRC == "" && track.MergedInto == "" && !targets[id] && !checked[id] {
				delete(state.Tracks, id)
			}
		}
		return markNewestPolled(ctx, queries, row.UserID, query.ExportTimes, state.NewestPolled)
	})
	if err != nil {
		return historyimport.PlanningState{}, err
	}
	return state, nil
}

func loadTrackFacts(ctx context.Context, queries *storedb.Queries, jobID int64, tracks map[string]historyimport.StoredTrack, checked map[string]bool, ids []string, add func(string)) error {
	facts, err := queries.ListHistoryImportTrackFacts(ctx, ids)
	if err != nil {
		return err
	}
	for _, track := range facts {
		info := tracks[track.SpotifyID]
		if track.FamilyISRC != "" {
			info.ISRC = track.FamilyISRC
		}
		if track.CatalogChecked == 1 {
			checked[track.SpotifyID] = true
		}
		if track.MergedSpotifyID != "" {
			info.MergedInto = track.MergedSpotifyID
		}
		tracks[track.SpotifyID] = info
		add(info.MergedInto)
	}
	cached, err := queries.ListHistoryImportCachedTrackFacts(ctx, storedb.ListHistoryImportCachedTrackFactsParams{
		JobID: jobID, TrackIds: ids,
	})
	if err != nil {
		return err
	}
	for _, entry := range cached {
		if entry.ReturnedID == "" {
			continue
		}
		info := tracks[entry.TrackID]
		if info.ISRC == "" {
			info.ISRC = entry.ISRC
		}
		if info.MergedInto == "" && entry.TrackID != entry.ReturnedID {
			info.MergedInto = entry.ReturnedID
			// Include a relink target even while its catalog data is staged.
			target := tracks[entry.ReturnedID]
			if target.ISRC == "" {
				target.ISRC = entry.ISRC
			}
			tracks[entry.ReturnedID] = target
		}
		tracks[entry.TrackID] = info
		add(info.MergedInto)
	}
	var missingISRC []string
	for _, id := range ids {
		if tracks[id].ISRC == "" {
			missingISRC = append(missingISRC, id)
		}
	}
	if len(missingISRC) == 0 {
		return nil
	}
	staged, err := queries.ListHistoryImportStagedTrackFacts(ctx, storedb.ListHistoryImportStagedTrackFactsParams{
		JobID: jobID, TrackIds: missingISRC,
	})
	if err != nil {
		return err
	}
	for _, entry := range staged {
		info := tracks[entry.TrackID]
		info.ISRC = entry.ISRC
		tracks[entry.TrackID] = info
	}
	return nil
}

func markNewestPolled(ctx context.Context, queries *storedb.Queries, userID int64, exportTimes []int64, protected map[string]bool) error {
	args := storedb.ListHistoryImportPollCandidatesParams{
		UserID: userID, BeforeMS: math.MaxInt64, BeforeID: math.MaxInt64, PageSize: pageSize,
	}
	for {
		rows, err := queries.ListHistoryImportPollCandidates(ctx, args)
		if err != nil {
			return err
		}
		for _, row := range rows {
			// The current poller and migrated data have no provenance markers.
			if _, exact := slices.BinarySearch(exportTimes, row.PlayedAtMS); exact {
				continue
			}
			protected[strconv.FormatInt(row.ID, 10)] = true
			if len(protected) == 50 {
				return nil
			}
		}
		if len(rows) < pageSize {
			return nil
		}
		last := rows[len(rows)-1]
		args.BeforeMS, args.BeforeID = last.PlayedAtMS, last.ID
	}
}

// A header and fixed-size parts keep each encode/decode and SQL value small.
// The planner's public result holds the complete plan in memory.
type planHeader struct {
	TotalRows       int64
	Matched         int
	UnmatchedCount  int
	OldestUnmatched []historyimport.StoredListen
	Plays, Moves    int
	SourceRanges    map[int]historyimport.SourceRange `json:",omitempty"`
}

func (s *Store) LoadPlan(ctx context.Context, job historyimport.Job) (plan *historyimport.Plan, err error) {
	if job.Format != historyimport.Extended {
		return nil, fmt.Errorf("%w: Extended job required for retained plan", historyimport.ErrInvalidImport)
	}
	err = s.db.Read().WithHistoryImportSnapshot(ctx, func(queries *storedb.Queries) error {
		row, err := historyJob(ctx, queries, job)
		if err != nil {
			return err
		}
		headerJSON, err := queries.GetHistoryImportPlanPart(ctx, storedb.GetHistoryImportPlanPartParams{JobID: row.ID})
		if errors.Is(err, sql.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
		var header planHeader
		if err := decodeSaved(headerJSON, &header); err != nil {
			return err
		}
		if header.Plays < 0 || header.Moves < 0 || int64(header.Plays) > header.TotalRows || int64(header.Moves) > header.TotalRows {
			return fmt.Errorf("%w: invalid retained Extended plan sizes", historyimport.ErrInvalidImport)
		}
		part := int64(1)
		plays, err := loadParts[historyimport.PlannedPlay](ctx, queries, row.ID, &part, header.Plays)
		if err != nil {
			return err
		}
		moves, err := loadParts[historyimport.ListenMove](ctx, queries, row.ID, &part, header.Moves)
		if err != nil {
			return err
		}
		plan = &historyimport.Plan{
			TotalRows: header.TotalRows, Matched: header.Matched, UnmatchedCount: header.UnmatchedCount,
			OldestUnmatched: header.OldestUnmatched, Plays: plays, Moves: moves,
			SourceRanges: header.SourceRanges,
		}
		return nil
	})
	return plan, err
}

func loadParts[T any](ctx context.Context, queries *storedb.Queries, jobID int64, part *int64, total int) ([]T, error) {
	var result []T
	for len(result) < total {
		data, err := queries.GetHistoryImportPlanPart(ctx, storedb.GetHistoryImportPlanPartParams{JobID: jobID, Part: *part})
		if errors.Is(err, sql.ErrNoRows) {
			return nil, fmt.Errorf("%w: incomplete retained Extended plan", historyimport.ErrInvalidImport)
		}
		if err != nil {
			return nil, err
		}
		var values []T
		if err := decodeSaved(data, &values); err != nil {
			return nil, err
		}
		if len(values) != min(pageSize, total-len(result)) {
			return nil, fmt.Errorf("%w: invalid retained Extended plan part size", historyimport.ErrInvalidImport)
		}
		result = append(result, values...)
		(*part)++
	}
	return result, nil
}

func (s *Store) SavePlan(ctx context.Context, job historyimport.Job, plan historyimport.Plan) (historyimport.Plan, error) {
	if job.Format != historyimport.Extended || plan.TotalRows < 0 || int64(len(plan.Plays)) > plan.TotalRows ||
		int64(len(plan.Moves)) > plan.TotalRows || len(plan.OldestUnmatched) > 100 {
		return historyimport.Plan{}, fmt.Errorf("%w: invalid Extended plan", historyimport.ErrInvalidImport)
	}
	header := planHeader{
		TotalRows: plan.TotalRows, Matched: plan.Matched, UnmatchedCount: plan.UnmatchedCount,
		OldestUnmatched: plan.OldestUnmatched, Plays: len(plan.Plays), Moves: len(plan.Moves),
		SourceRanges: plan.SourceRanges,
	}
	if job.Claim != "" {
		return s.saveManagedPlan(ctx, job, plan, header)
	}
	var existing bool
	err := s.db.Write(ctx, func(tx *storage.Tx) error {
		row, err := historyJob(ctx, tx.Queries, job)
		if err != nil {
			return err
		}
		_, err = tx.GetHistoryImportPlanPart(ctx, storedb.GetHistoryImportPlanPartParams{JobID: row.ID})
		if err == nil {
			existing = true
			return nil
		}
		if !errors.Is(err, sql.ErrNoRows) {
			return err
		}
		return writePlanParts(plan, header, func(part int64, value any) error {
			data, err := json.Marshal(value)
			if err != nil {
				return err
			}
			return tx.PutHistoryImportPlanPart(ctx, storedb.PutHistoryImportPlanPartParams{
				JobID: row.ID, Part: part, Payload: string(data),
			})
		})
	})
	if err != nil {
		return historyimport.Plan{}, err
	}
	if existing {
		return s.savedPlan(ctx, job)
	}
	return plan, nil
}

var errPlanPublished = errors.New("history import plan already published")

// Each claimed job has one plan writer. Publish the header last so a canceled
// or interrupted write never exposes partial results. A new claim overwrites
// unpublished parts in order, and every write is fenced against the old claim.
func (s *Store) saveManagedPlan(ctx context.Context, job historyimport.Job, plan historyimport.Plan, header planHeader) (historyimport.Plan, error) {
	writePart := func(part int64, value any) error {
		if err := ctx.Err(); err != nil {
			return err
		}
		data, err := json.Marshal(value)
		if err != nil {
			return err
		}
		return s.db.Write(ctx, func(tx *storage.Tx) error {
			row, err := historyJob(ctx, tx.Queries, job)
			if err != nil {
				return err
			}
			_, err = tx.GetHistoryImportPlanPart(ctx, storedb.GetHistoryImportPlanPartParams{JobID: row.ID})
			if err == nil {
				return errPlanPublished
			}
			if !errors.Is(err, sql.ErrNoRows) {
				return err
			}
			return tx.PutUnpublishedHistoryImportPlanPart(ctx, storedb.PutUnpublishedHistoryImportPlanPartParams{
				JobID: row.ID, Part: part, Payload: string(data),
			})
		})
	}
	err := writePlanParts(plan, header, writePart)
	if errors.Is(err, errPlanPublished) {
		return s.savedPlan(ctx, job)
	}
	if err != nil {
		return historyimport.Plan{}, err
	}
	return plan, nil
}

func writePlanParts(plan historyimport.Plan, header planHeader, write func(int64, any) error) error {
	part := int64(1)
	for plays := range slices.Chunk(plan.Plays, pageSize) {
		if err := write(part, plays); err != nil {
			return err
		}
		part++
	}
	for moves := range slices.Chunk(plan.Moves, pageSize) {
		if err := write(part, moves); err != nil {
			return err
		}
		part++
	}
	return write(0, header)
}

func (s *Store) savedPlan(ctx context.Context, job historyimport.Job) (historyimport.Plan, error) {
	plan, err := s.LoadPlan(ctx, job)
	if err != nil {
		return historyimport.Plan{}, err
	}
	if plan == nil {
		return historyimport.Plan{}, fmt.Errorf("%w: retained Extended plan disappeared", historyimport.ErrInvalidImport)
	}
	return *plan, nil
}
