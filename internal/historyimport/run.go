package historyimport

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"slices"
	"sort"
	"time"
)

// ErrInvalidImport identifies an input or retained checkpoint that cannot be retried as-is.
var ErrInvalidImport = errors.New("invalid history import")

type Engine struct {
	Sink     Sink
	Planner  Planner
	Resolver Resolver
	Cache    ResolutionCache

	// BatchSize bounds candidates or moves per write and the number of
	// uncommitted Privacy rows. Zero uses DefaultBatchSize.
	BatchSize int
}

// Run processes immutable uploads in the order supplied and returns nil once
// the completion checkpoint has committed. The caller owns job claims,
// scheduling retries, and retaining the uploads, plan, and cache until done.
// For any retry, including an ambiguous commit error, Run reloads progress.
func (e Engine) Run(ctx context.Context, job Job, uploads fs.FS, paths []string) error {
	if e.Sink == nil || e.Resolver == nil || e.Cache == nil {
		return fmt.Errorf("history import requires a sink, resolver, and resolution cache")
	}
	switch job.Format {
	case Privacy:
	case Extended:
		if e.Planner == nil {
			return fmt.Errorf("Extended import requires a planner")
		}
	default:
		return fmt.Errorf("%w: unknown format %q", ErrInvalidImport, job.Format)
	}
	size := e.BatchSize
	if size == 0 {
		size = DefaultBatchSize
	}
	if size < 0 {
		return fmt.Errorf("history import batch size must be positive")
	}

	checkpoint, err := e.Sink.Checkpoint(ctx, job)
	if err != nil {
		return fmt.Errorf("load history import checkpoint: %w", err)
	}
	if checkpoint.Done {
		return nil
	}
	if checkpoint.NextRow < 0 || checkpoint.NextRow > checkpoint.TotalRows || checkpoint.NextMove < 0 ||
		(!checkpoint.Validated && checkpoint != (Checkpoint{})) {
		return fmt.Errorf("%w: invalid checkpoint", ErrInvalidImport)
	}

	r := run{engine: e, ctx: ctx, job: job, size: size, batch: Batch{Before: checkpoint, After: checkpoint}}
	if job.Format == Privacy {
		return r.privacy(uploads, paths)
	}
	return r.extended(uploads, paths)
}

type run struct {
	engine Engine
	ctx    context.Context
	job    Job
	size   int
	batch  Batch
}

func (r *run) commit() error {
	if err := r.ctx.Err(); err != nil {
		return err
	}
	if r.batch.Before == r.batch.After {
		return nil
	}
	if err := r.engine.Sink.Commit(r.ctx, r.job, r.batch); err != nil {
		return fmt.Errorf("commit history import batch: %w", err)
	}
	r.batch = Batch{Before: r.batch.After, After: r.batch.After}
	return nil
}

func (r *run) onLookupError(err error) error {
	if _, paused := errors.AsType[*Pause](err); (paused || errors.Is(err, ErrTemporary)) && r.ctx.Err() == nil {
		// Commit only the prefix preceding the interrupted row. A retry rereads
		// the checkpoint even when the previous commit's outcome is unknown.
		if commitErr := r.commit(); commitErr != nil {
			return errors.Join(err, commitErr)
		}
	}
	return err
}

func (r *run) resolve(key Lookup) (Resolution, error) {
	if err := r.ctx.Err(); err != nil {
		return Resolution{}, err
	}
	cached, ok, err := r.engine.Cache.LoadResolution(r.ctx, r.job, key)
	if err != nil || ok {
		return cached, err
	}
	track, err := r.engine.Resolver.Resolve(r.ctx, r.job, key)
	mismatch := errors.Is(err, ErrSearchMismatch)
	if err != nil && !mismatch {
		return Resolution{}, err
	}
	result := Resolution{Track: track, Mismatch: mismatch}
	if err := r.engine.Cache.SaveResolution(r.ctx, r.job, key, result); err != nil {
		return Resolution{}, err
	}
	return result, nil
}

func (r *run) addCandidate(key Lookup, result Resolution, played int64) error {
	track := result.Track
	if track == nil || track.ID == "" || len(track.ArtistIDs) == 0 || track.ArtistIDs[0] == "" {
		return nil
	}
	if !result.Prepared {
		if err := r.ctx.Err(); err != nil {
			return err
		}
		if err := r.engine.Resolver.Prepare(r.ctx, r.job, *track); err != nil {
			return err
		}
		result.Prepared = true
		if err := r.engine.Cache.SaveResolution(r.ctx, r.job, key, result); err != nil {
			return err
		}
	}
	r.batch.Candidates = append(r.batch.Candidates, Candidate{Track: *track, RequestedID: key.ID, PlayedAtMS: played})
	return nil
}

func (r *run) privacy(uploads fs.FS, paths []string) error {
	if !r.batch.Before.Validated {
		ranges := make(map[int]SourceRange)
		total, err := scanUploads(r.ctx, uploads, paths, func(file int, _ int64, row privacyRow) error {
			played, eligible, err := row.play()
			if eligible {
				recordSourceTime(ranges, file, played)
			}
			return err
		})
		if err != nil {
			return err
		}
		r.batch.After.Validated, r.batch.After.TotalRows = true, total
		r.batch.SourceRanges = ranges
		if err := r.commit(); err != nil {
			return err
		}
	}

	total, err := scanUploads(r.ctx, uploads, paths, func(_ int, index int64, row privacyRow) error {
		if index < r.batch.After.NextRow {
			return nil
		}
		if index >= r.batch.After.TotalRows {
			return fmt.Errorf("%w: Privacy uploads have changed since validation", ErrInvalidImport)
		}
		played, eligible, err := row.play()
		if err != nil {
			return err
		}
		if eligible {
			if err := r.addPrivacyCandidate(row, played); err != nil {
				return r.onLookupError(err)
			}
		}
		r.batch.After.NextRow = index + 1
		if r.batch.After.NextRow-r.batch.Before.NextRow == int64(r.size) {
			return r.commit()
		}
		return nil
	})
	if err != nil {
		return err
	}
	if total != r.batch.After.TotalRows {
		return fmt.Errorf("%w: Privacy uploads have changed since validation", ErrInvalidImport)
	}
	r.batch.After.Done = true
	return r.commit()
}

func (r *run) addPrivacyCandidate(row privacyRow, played int64) error {
	key := Lookup{Title: *row.TrackName, Artist: *row.ArtistName}
	result, err := r.resolve(key)
	if err != nil && !errors.Is(err, ErrSearchRejected) {
		return err
	}
	if result.Track == nil && !result.Mismatch {
		fallback := key
		fallback.Fallback = true
		title, artist := key.SearchTerms()
		if t, a := fallback.SearchTerms(); t != title || a != artist {
			key = fallback
			result, err = r.resolve(key)
		}
	}
	if err != nil {
		return err
	}
	return r.addCandidate(key, result, played)
}

func (r *run) extended(uploads fs.FS, paths []string) error {
	plan, err := r.loadOrPlan(uploads, paths)
	if err != nil {
		return err
	}
	if !r.batch.Before.Validated {
		r.batch.After.Validated, r.batch.After.TotalRows = true, plan.TotalRows
		r.batch.SourceRanges = plan.SourceRanges
		if err := r.commit(); err != nil {
			return err
		}
	}
	if r.batch.Before.TotalRows != plan.TotalRows || r.batch.Before.NextMove > len(plan.Moves) {
		return fmt.Errorf("%w: Extended plan does not match checkpoint", ErrInvalidImport)
	}
	for r.batch.After.NextMove < len(plan.Moves) {
		from := r.batch.After.NextMove
		to := from + min(r.size, len(plan.Moves)-from)
		r.batch.Moves = plan.Moves[from:to]
		r.batch.After.NextMove = to
		if err := r.commit(); err != nil {
			return err
		}
	}
	start := sort.Search(len(plan.Plays), func(i int) bool { return plan.Plays[i].Row >= r.batch.After.NextRow })
	for i, play := range plan.Plays[start:] {
		// All rows before this selected play have either been handled or
		// excluded by the retained plan, so they can be checkpointed on pause.
		r.batch.After.NextRow = play.Row
		key := Lookup{ID: play.TrackID}
		result, err := r.resolve(key)
		if err != nil {
			return r.onLookupError(err)
		}
		if err := r.addCandidate(key, result, play.PlayedAtMS); err != nil {
			return r.onLookupError(err)
		}
		r.batch.After.NextRow++
		if (i+1)%r.size == 0 {
			if err := r.commit(); err != nil {
				return err
			}
		}
	}
	r.batch.After.NextRow, r.batch.After.Done = plan.TotalRows, true
	return r.commit()
}

func (r *run) loadOrPlan(uploads fs.FS, paths []string) (*Plan, error) {
	plan, err := r.engine.Planner.LoadPlan(r.ctx, r.job)
	if err != nil || plan != nil {
		return plan, err
	}
	if r.batch.Before.Validated {
		return nil, fmt.Errorf("%w: retained Extended plan is missing", ErrInvalidImport)
	}
	var plays []ExportPlay
	ranges := make(map[int]SourceRange)
	total, err := scanUploads(r.ctx, uploads, paths, func(file int, index int64, row extendedRow) error {
		play, eligible, err := row.play(index)
		if eligible {
			if len(plays) >= MaxPlanningRows {
				return ErrPlanningLimit
			}
			plays = append(plays, play)
			if play.MSPlayed >= MinPlayMS {
				recordSourceTime(ranges, file, play.StoppedMS)
			}
		}
		return err
	})
	if err != nil {
		return nil, err
	}
	state, err := r.planningState(plays)
	if err != nil {
		return nil, err
	}
	if err := r.ctx.Err(); err != nil {
		return nil, err
	}
	planned, err := PlanExtended(r.ctx, total, plays, state)
	if err != nil {
		return nil, err
	}
	planned.SourceRanges = ranges
	saved, err := r.engine.Planner.SavePlan(r.ctx, r.job, planned)
	if err != nil {
		return nil, err
	}
	return &saved, nil
}

func recordSourceTime(ranges map[int]SourceRange, file int, at int64) {
	if year := time.UnixMilli(at).UTC().Year(); year < 1 || year > 9999 {
		return
	}
	value, ok := ranges[file]
	if !ok {
		value = SourceRange{FirstMS: at, LastMS: at}
	}
	value.FirstMS = min(value.FirstMS, at)
	value.LastMS = max(value.LastMS, at)
	ranges[file] = value
}

func (r *run) planningState(plays []ExportPlay) (PlanningState, error) {
	var query PlanningQuery
	if len(plays) == 0 {
		return PlanningState{}, nil
	}
	ids := make(map[string]bool)
	for _, play := range plays {
		if !ids[play.TrackID] {
			query.TrackIDs = append(query.TrackIDs, play.TrackID)
			ids[play.TrackID] = true
		}
		query.ExportTimes = append(query.ExportTimes, play.ReportedMS, play.StoppedMS)
	}
	slices.Sort(query.ExportTimes)
	query.ExportTimes = slices.Compact(query.ExportTimes)
	query.FromMS = query.ExportTimes[0] - lateMS
	query.ToMS = query.ExportTimes[len(query.ExportTimes)-1] + lateMS
	state, err := r.engine.Planner.ReadPlanningState(r.ctx, r.job, query)
	if err != nil {
		return PlanningState{}, err
	}

	times := listenTimes(state.Listens)
	tracks := maps.Clone(state.Tracks)
	if tracks == nil {
		tracks = make(map[string]StoredTrack)
	}
	for _, play := range plays {
		if _, known := tracks[play.TrackID]; known || play.MSPlayed < MinPlayMS {
			continue
		}
		if !nearListen(times, play.ReportedMS) && !nearListen(times, play.StoppedMS) {
			continue
		}
		result, err := r.resolve(Lookup{ID: play.TrackID})
		if err != nil {
			return PlanningState{}, err
		}
		var stored StoredTrack
		if track := result.Track; track != nil {
			stored.ISRC = track.ISRC
			if track.ID != play.TrackID {
				stored.MergedInto = track.ID
			}
		}
		tracks[play.TrackID] = stored
	}
	state.Tracks = tracks
	return state, nil
}
