package migrationdb

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"

	"github.com/Kirari04/your_spotify/internal/historyimport"
	"github.com/Kirari04/your_spotify/internal/mongomigrate"
	"github.com/Kirari04/your_spotify/internal/storage"
	"github.com/Kirari04/your_spotify/internal/storage/storedb"
)

type importDetails struct {
	Legacy    *mongomigrate.Import
	Files     []retainedFile
	Resumable bool
}

// Runtime fields are consumed by importservice. The source projection in
// mongo_source_records keeps the original checkpoint after the worker claims it.
type runtimeImportDetails struct {
	Files       int                       `json:"files"`
	PauseReason historyimport.PauseReason `json:"pause_reason,omitempty"`
	BudgetLimit int64                     `json:"budget_limit,omitempty"`
	Migration   importDetails             `json:"legacy_migration"`
}

func runtimeImport(ctx context.Context, q *storedb.Queries, details importDetails) (runtimeImportDetails, error) {
	meta := runtimeImportDetails{Migration: details}
	if !details.Resumable {
		return meta, nil
	}
	meta.Files = len(details.Files)
	if details.Legacy.BudgetWait {
		settings, err := q.GetInstanceSettings(ctx)
		if err != nil {
			return runtimeImportDetails{}, err
		}
		meta.PauseReason = historyimport.BudgetExceeded
		meta.BudgetLimit = settings.SpotifyDailyBudget
	} else if details.Legacy.RateLimitedUntil != nil {
		meta.PauseReason = historyimport.RateLimited
	}
	return meta, nil
}

func importUploadDirectory(files []retainedFile) sql.NullString {
	for _, file := range files {
		if file.Path != "" {
			return nonempty(filepath.Dir(file.Path))
		}
	}
	return sql.NullString{}
}

func writeImport(ctx context.Context, tx *storage.Tx, row *mongomigrate.Import, existing sql.NullInt64, files []retainedFile) (projection, error) {
	owner, err := getMapping(ctx, tx.Queries, mongomigrate.Users, row.OwnerID)
	if err != nil {
		return projection{}, err
	}
	knownKind := row.Kind == mongomigrate.Privacy || row.Kind == mongomigrate.FullPrivacy
	resumable := owner.DestinationID.Valid && knownKind && row.NeedsUploads() &&
		len(files) > 0 && len(files) <= historyimport.MaxUploadFiles
	var p projection
	for _, file := range files {
		if file.Path == "" {
			resumable = false
		}
	}
	if row.NeedsUploads() && !resumable {
		p.issue("import-unable-to-resume")
	}
	details := importDetails{Legacy: row, Files: files, Resumable: resumable}
	p.details = details
	if !owner.DestinationID.Valid || row.Kind == "" || row.Status == "" {
		p.issue("unprojected-import")
		return p, nil
	}
	runtime, err := runtimeImport(ctx, tx.Queries, details)
	if err != nil {
		return p, err
	}
	metadata, err := jsonText(runtime)
	if err != nil {
		return p, err
	}
	status := string(row.Status)
	if !resumable && (row.Status == mongomigrate.ImportProgress || row.Status == mongomigrate.ImportWaiting) {
		status = string(mongomigrate.ImportPaused)
	}
	args := storedb.UpsertMongoImportParams{
		ID: existing, UserID: owner.DestinationID.Int64, Kind: string(row.Kind), Status: status,
		UploadPath: importUploadDirectory(files), Total: sql.NullInt64{Int64: row.Total, Valid: row.Total >= 0},
		Checkpoint: "{}", MetadataJSON: metadata, RetryAtMS: millis(row.RateLimitedUntil),
		CreatedAtMS: millis(row.CreatedAt).Int64, UpdatedAtMS: millis(row.UpdatedAt).Int64,
	}
	if !row.NeedsUploads() {
		args.Position = max(row.Current, 0)
	}
	// The rewrite's parsers and deduplication can differ from the legacy
	// parser. Resume unfinished jobs from row zero via normal deduplication.
	// Keep the exact legacy checkpoint and wait state in metadata.
	id, err := tx.UpsertMongoImport(ctx, args)
	p.id = key(id)
	if err == nil && row.Status == mongomigrate.ImportSuccess {
		// The account already saw this history arrive in the legacy app.
		err = tx.MarkLegacyHistoryReadySeen(ctx, owner.DestinationID.Int64)
	}
	return p, err
}

func (s *Sink) verifyImport(ctx context.Context, q *storedb.Queries, mapping storedb.MongoSourceRecord) error {
	details, err := decodeDetails[importDetails](mapping)
	if err != nil {
		return err
	}
	if details.Legacy == nil || string(details.Legacy.SourceID) != mapping.SourceID {
		return errors.New("missing legacy import checkpoint")
	}
	if mapping.DestinationID.Valid {
		job, err := q.GetImportJob(ctx, mapping.DestinationID.Int64)
		if err != nil {
			return err
		}
		owner, err := getMapping(ctx, q, mongomigrate.Users, details.Legacy.OwnerID)
		if err != nil {
			return err
		}
		runtime, err := runtimeImport(ctx, q, details)
		if err != nil {
			return err
		}
		expectedMetadata, err := jsonText(runtime)
		if err != nil {
			return err
		}
		if job.MetadataJSON != expectedMetadata || owner.DestinationID != key(job.UserID) {
			return errors.New("import job metadata or owner differs from the migrated job")
		}
		if job.UploadPath != importUploadDirectory(details.Files) || (details.Legacy.NeedsUploads() && (job.Position != 0 || job.Checkpoint != "{}")) {
			return errors.New("import upload or checkpoint differs from the migrated job")
		}
	}

	var root *os.Root
	defer func() {
		if root != nil {
			_ = root.Close()
		}
	}()
	for position, file := range details.Files {
		if file.Path == "" {
			continue
		}
		if root == nil {
			if s.options.UploadDestinationRoot == "" {
				return errors.New("retained uploads require a destination root")
			}
			root, err = os.OpenRoot(s.options.UploadDestinationRoot)
			if err != nil {
				return err
			}
		}
		if err := verifyFile(ctx, root, file); err != nil {
			return fmt.Errorf("retained import file %d: %w", position, err)
		}
	}
	return nil
}

func verifyFile(ctx context.Context, root *os.Root, file retainedFile) error {
	info, err := root.Lstat(file.Path)
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() {
		return errors.New("retained upload is not a regular file")
	}
	input, err := root.Open(file.Path)
	if err != nil {
		return err
	}
	defer input.Close()
	hash := sha256.New()
	if _, err := io.Copy(hash, contextReader{ctx, input}); err != nil {
		return err
	}
	if hex.EncodeToString(hash.Sum(nil)) != file.SHA256 {
		return errors.New("retained upload checksum differs")
	}
	return nil
}

// RetainedUploadPaths returns a runnable migrated job's ordered upload paths
// relative to Options.UploadDestinationRoot. The history worker can pass the
// result to historyimport.Engine with the zero checkpoint stored on the job.
func RetainedUploadPaths(job storedb.ImportJob) ([]string, error) {
	var runtime runtimeImportDetails
	if err := json.Unmarshal([]byte(job.MetadataJSON), &runtime); err != nil {
		return nil, err
	}
	metadata := runtime.Migration
	if metadata.Legacy == nil || !metadata.Resumable || len(metadata.Files) == 0 {
		return nil, errors.New("import has no complete set of migrated uploads")
	}
	paths := make([]string, len(metadata.Files))
	for i, file := range metadata.Files {
		if file.Path == "" {
			return nil, errors.New("missing migrated upload path")
		}
		paths[i] = file.Path
	}
	return paths, nil
}
