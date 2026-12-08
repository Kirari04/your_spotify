package mongomigrate

import (
	"context"
	"errors"
	"fmt"
	"maps"

	"go.mongodb.org/mongo-driver/v2/bson"
)

const (
	defaultBatchRows = 250
	maxBatchRows     = 1000
	maxBatchBytes    = 4 << 20
	maxIssueExamples = 10

	// ContractVersion identifies the mapping and validation rules used by a
	// destination migration marker.
	ContractVersion = 1
)

type Options struct {
	// BatchRows controls the cursor's fetch size and caps sink batch length.
	// Zero uses the default. One oversized BSON document can exceed the
	// runner's byte budget and will be sent in a batch by itself.
	BatchRows int
	// OnIssue can stream every affected source row to a review report.
	// A rerun emits the same issues again. Returning an error stops the run.
	OnIssue func(IssueCode, Issue) error
}

type Batch struct {
	Collection Collection
	Records    []Record
}

// Sink is the destination contract. The caller must give the run exclusive
// use of the destination until completion. An interrupted or unvalidated
// migration must never be treated as ready for serving traffic.
type Sink interface {
	// Begin accepts a fresh destination or an incomplete migration bound
	// to the same SourceInfo and contract version. A completed destination
	// may return an already-complete error. Never adopt populated app data.
	Begin(ctx context.Context, source SourceInfo, contractVersion int) error

	// WriteBatch commits atomically. It must upsert each document by its
	// (collection, SourceID), including its dependent rows, since Run
	// replays all batches on restart. Never deduplicate recorded plays by
	// user, track, timestamp or canonical track. Preserve unresolved
	// references for review even if they cannot serve as normal SQLite FKs.
	// The records slice is reused as soon as the method returns.
	WriteBatch(context.Context, Batch) error

	// Readback builds validation from persisted destination rows using
	// NewValidator. Check references, report unresolved data for review, and
	// verify retained files needed for retries or report the affected jobs
	// as unable to resume. Build the result from persisted destination rows.
	Readback(context.Context) (Validation, error)

	// Finish marks the migration complete. Run calls it only after
	// successful readback and comparison. Errors must leave the run safe
	// to replay, including when a commit outcome is uncertain.
	Finish(context.Context) error
}

type Issue struct {
	Collection Collection
	SourceID   SourceID
}

type IssueSummary struct {
	Count    int64
	Examples []Issue
}

type Report struct {
	Source    SourceInfo
	Expected  Validation
	Issues    map[IssueCode]IssueSummary
	Validated bool
}

// Run reads a stable source, in collection order with _id-ordered batches.
// Stop legacy writers and use a stable copy if expiry or other background
// Mongo activity can change the collections. The schema check is not a DB
// snapshot. Resume an interrupted run against the same source by calling Run
// again, with any valid batch size.
func Run(ctx context.Context, source Source, sink Sink, opts Options) (Report, error) {
	batchRows := opts.BatchRows
	if batchRows == 0 {
		batchRows = defaultBatchRows
	}
	if batchRows < 1 || batchRows > maxBatchRows {
		return Report{}, fmt.Errorf("batch size must be between 1 and %d", maxBatchRows)
	}
	info, err := source.Inspect(ctx)
	if err != nil {
		return Report{}, fmt.Errorf("inspect source: %w", err)
	}
	report := Report{Source: info, Issues: make(map[IssueCode]IssueSummary)}
	if err := sink.Begin(ctx, info, ContractVersion); err != nil {
		return report, fmt.Errorf("begin migration: %w", err)
	}

	validator := NewValidator()
	accounts := make(map[SourceID]struct{})
	for _, collection := range collectionOrder {
		if _, ok := info.CollectionUUIDs[collection]; !ok {
			continue
		}
		if err := transfer(ctx, source, sink, collection, int32(batchRows), validator, accounts, report.Issues, opts.OnIssue); err != nil {
			return report, fmt.Errorf("migrate %s: %w", collection, err)
		}
	}
	report.Expected = validator.Validation()

	current, err := source.Inspect(ctx)
	if err != nil {
		return report, fmt.Errorf("recheck source: %w", err)
	}
	if current.Database != info.Database || current.Edition != info.Edition ||
		current.LastMigration != info.LastMigration || !maps.Equal(current.CollectionUUIDs, info.CollectionUUIDs) {
		return report, errors.New("source collection identities or schema changed during migration")
	}
	actual, err := sink.Readback(ctx)
	if err != nil {
		return report, fmt.Errorf("read back destination: %w", err)
	}
	if err := compareValidation(report.Expected, actual); err != nil {
		return report, err
	}
	if err := sink.Finish(ctx); err != nil {
		return report, fmt.Errorf("finish migration: %w", err)
	}
	report.Validated = true
	return report, nil
}

func transfer(ctx context.Context, source Source, sink Sink, collection Collection, batchRows int32,
	validator *Validator, accounts map[SourceID]struct{}, issues map[IssueCode]IssueSummary,
	onIssue func(IssueCode, Issue) error,
) error {
	batch := Batch{Collection: collection, Records: make([]Record, 0, batchRows)}
	var batchBytes int
	flush := func() error {
		if len(batch.Records) == 0 {
			return nil
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		if err := sink.WriteBatch(ctx, batch); err != nil {
			return fmt.Errorf("commit batch: %w", err)
		}
		clear(batch.Records)
		batch.Records = batch.Records[:0]
		batchBytes = 0
		return nil
	}

	var previous SourceID
	err := source.Stream(ctx, collection, batchRows, func(raw bson.Raw) error {
		if err := ctx.Err(); err != nil {
			return err
		}
		if batchBytes+len(raw) > maxBatchBytes {
			if err := flush(); err != nil {
				return err
			}
		}
		record, rowIssues, err := Decode(collection, raw)
		if err != nil {
			return err
		}
		id := record.MongoID()
		if id <= previous {
			return &RowError{Collection: collection, SourceID: id, Problem: "source IDs are not strictly increasing"}
		}
		previous = id
		switch row := record.(type) {
		case *Account:
			accounts[id] = struct{}{}
		case *Listen:
			if _, found := accounts[row.OwnerID]; row.OwnerID != "" && !found {
				rowIssues = append(rowIssues, UnknownListenOwner)
			}
		case *Import:
			if _, found := accounts[row.OwnerID]; row.OwnerID != "" && !found {
				rowIssues = append(rowIssues, UnknownImportOwner)
			}
		}
		for _, code := range rowIssues {
			summary := issues[code]
			summary.Count++
			issue := Issue{Collection: collection, SourceID: id}
			if len(summary.Examples) < maxIssueExamples {
				summary.Examples = append(summary.Examples, issue)
			}
			issues[code] = summary
			if onIssue != nil {
				if err := onIssue(code, issue); err != nil {
					return fmt.Errorf("report source issue: %w", err)
				}
			}
		}
		if err := validator.Add(collection, record); err != nil {
			return err
		}
		batch.Records = append(batch.Records, record)
		batchBytes += len(raw)
		if len(batch.Records) == int(batchRows) {
			return flush()
		}
		return nil
	})
	if err != nil {
		return err
	}
	return flush()
}
