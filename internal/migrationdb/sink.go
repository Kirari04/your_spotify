// Package migrationdb projects normalized legacy MongoDB rows into SQLite.
package migrationdb

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"time"

	"github.com/Kirari04/your_spotify/internal/mongomigrate"
	"github.com/Kirari04/your_spotify/internal/storage"
	"github.com/Kirari04/your_spotify/internal/storage/storedb"
	"go.mongodb.org/mongo-driver/v2/bson"
)

const checkpointName = "mongo-import"
const maxBatchRows = 1000
const readPageSize = 128

var (
	ErrComplete   = errors.New("Mongo migration is already complete")
	ErrIncomplete = errors.New("Mongo migration is incomplete")
)

var collections = [...]mongomigrate.Collection{
	mongomigrate.Users, mongomigrate.Artists, mongomigrate.Albums, mongomigrate.Tracks,
	mongomigrate.AlbumTracklists, mongomigrate.Listens, mongomigrate.GlobalPreferences,
	mongomigrate.SpotifyUsages, mongomigrate.SpotifyLimitEvents, mongomigrate.Imports,
	mongomigrate.ISRCLookups, mongomigrate.ISRCMergeJobs,
}

type Options struct {
	// UploadSourceRoot is an optional copy of the legacy /tmp/imports directory.
	// Use a stable copy with the same destination root when resuming migration.
	UploadSourceRoot string
	// UploadDestinationRoot is the new application's import directory. It is
	// required when copying files. Import paths in SQLite are relative to it.
	UploadDestinationRoot string
}

type Sink struct {
	db              *storage.Store
	options         Options
	active          bool
	readback        bool
	uploadNamespace string
}

var _ mongomigrate.Sink = (*Sink)(nil)

// New wraps an open SQLite store. The caller retains ownership of the store
// and must give the migration exclusive use of it until the run completes.
func New(db *storage.Store, opts Options) (*Sink, error) {
	if db == nil {
		return nil, errors.New("migration requires an open SQLite store")
	}
	if opts.UploadSourceRoot != "" && opts.UploadDestinationRoot == "" {
		return nil, errors.New("upload copying requires a destination root")
	}
	for _, root := range []*string{&opts.UploadSourceRoot, &opts.UploadDestinationRoot} {
		if *root != "" {
			abs, err := filepath.Abs(*root)
			if err != nil {
				return nil, err
			}
			*root = abs
		}
	}
	return &Sink{db: db, options: opts}, nil
}

type marker struct {
	Source          mongomigrate.SourceInfo
	Version         int
	UploadsRoot     string
	UploadNamespace string
	Complete        bool
}

func readMarker(ctx context.Context, q *storedb.Queries) (marker, error) {
	value, err := q.GetMigrationCheckpoint(ctx, checkpointName)
	if err != nil {
		return marker{}, err
	}
	var result marker
	if err := json.Unmarshal([]byte(value), &result); err != nil {
		return marker{}, fmt.Errorf("decode Mongo migration checkpoint: %w", err)
	}
	return result, nil
}

func putMarker(ctx context.Context, tx *storage.Tx, value marker) error {
	data, err := json.Marshal(value)
	if err != nil {
		return err
	}
	return tx.PutMigrationCheckpoint(ctx, storedb.PutMigrationCheckpointParams{Name: checkpointName, Position: string(data)})
}

// CheckReady rejects a database that contains an incomplete migration.
func CheckReady(ctx context.Context, db *storage.Store) error {
	state, err := readMarker(ctx, db.Read())
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	if !state.Complete {
		return ErrIncomplete
	}
	return nil
}

func (s *Sink) Begin(ctx context.Context, source mongomigrate.SourceInfo, version int) error {
	s.active, s.readback = false, false
	if version != mongomigrate.ContractVersion {
		return errors.New("unsupported Mongo migration contract version")
	}
	expected := marker{Source: source, Version: version, UploadsRoot: s.options.UploadDestinationRoot}
	err := s.db.Write(ctx, func(tx *storage.Tx) error {
		current, err := readMarker(ctx, tx.Queries)
		switch {
		case errors.Is(err, sql.ErrNoRows):
			hasData, err := tx.MongoDestinationHasData(ctx)
			if err != nil {
				return err
			}
			if hasData {
				return errors.New("SQLite destination already contains application data")
			}
			expected.UploadNamespace = rand.Text()
			return putMarker(ctx, tx, expected)
		case err != nil:
			return err
		}
		expected.UploadNamespace = current.UploadNamespace
		expected.Complete = current.Complete
		want, err := json.Marshal(expected)
		if err != nil {
			return err
		}
		got, err := json.Marshal(current)
		if err != nil {
			return err
		}
		if string(got) != string(want) {
			return errors.New("SQLite destination is bound to another source, contract version, or upload destination")
		}
		if current.Complete {
			return ErrComplete
		}
		return nil
	})
	s.active = err == nil
	s.uploadNamespace = expected.UploadNamespace
	return err
}

func (s *Sink) WriteBatch(ctx context.Context, batch mongomigrate.Batch) error {
	if !s.active {
		return ErrIncomplete
	}
	s.readback = false
	if len(batch.Records) > maxBatchRows {
		return errors.New("Mongo migration batch exceeds 1000 rows")
	}
	// Files are staged before opening a write transaction. Their names are
	// deterministic on replay and no job can see them until the batch commits.
	uploads, err := s.stageUploads(ctx, batch)
	if err != nil {
		return err
	}
	return s.db.Write(ctx, func(tx *storage.Tx) error {
		for _, record := range batch.Records {
			if err := ctx.Err(); err != nil {
				return err
			}
			id := record.MongoID()
			if _, err := bson.ObjectIDFromHex(string(id)); err != nil {
				return &mongomigrate.RowError{Collection: batch.Collection, SourceID: id, Problem: "invalid source ID"}
			}
			if err := writeRecord(ctx, tx, batch.Collection, record, uploads[id]); err != nil {
				return fmt.Errorf("%s/%s: %w", batch.Collection, id, err)
			}
		}
		return nil
	})
}

func (s *Sink) Finish(ctx context.Context) error {
	if !s.active || !s.readback {
		return ErrIncomplete
	}
	err := s.db.Write(ctx, func(tx *storage.Tx) error {
		state, err := readMarker(ctx, tx.Queries)
		if err != nil {
			return err
		}
		state.Complete = true
		return putMarker(ctx, tx, state)
	})
	if err == nil {
		s.active = false
	}
	return err
}

type projection struct {
	id      sql.NullInt64
	details any
	issues  []string
}

func (p *projection) issue(code string) { p.issues = append(p.issues, code) }

func (p projection) save(ctx context.Context, q *storedb.Queries, c mongomigrate.Collection, id mongomigrate.SourceID) error {
	details, err := jsonText(p.details)
	if err != nil {
		return err
	}
	issues, err := jsonText(p.issues)
	if err != nil {
		return err
	}
	return q.PutMongoSourceRecord(ctx, storedb.PutMongoSourceRecordParams{
		Collection: string(c), SourceID: string(id), DestinationID: p.id, DetailsJSON: details, IssuesJSON: issues,
	})
}

func getMapping(ctx context.Context, q *storedb.Queries, collection mongomigrate.Collection, id mongomigrate.SourceID) (storedb.MongoSourceRecord, error) {
	if id == "" {
		return storedb.MongoSourceRecord{}, nil
	}
	row, err := q.GetMongoSourceRecord(ctx, storedb.GetMongoSourceRecordParams{Collection: string(collection), SourceID: string(id)})
	if errors.Is(err, sql.ErrNoRows) {
		err = nil
	}
	return row, err
}

func jsonText(value any) (string, error) {
	data, err := json.Marshal(value)
	return string(data), err
}

func key(id int64) sql.NullInt64 { return sql.NullInt64{Int64: id, Valid: true} }

func millis(t *time.Time) sql.NullInt64 {
	if t == nil {
		return sql.NullInt64{}
	}
	return key(t.UnixMilli())
}

func stringValue(value *string) sql.NullString {
	if value == nil {
		return sql.NullString{}
	}
	return sql.NullString{String: *value, Valid: true}
}

func nonempty(value string) sql.NullString {
	return sql.NullString{String: value, Valid: value != ""}
}
