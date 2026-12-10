// Package importservice manages retained uploads and schedules history imports.
package importservice

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"io/fs"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"time"

	"github.com/Kirari04/your_spotify/internal/historyimport"
	"github.com/Kirari04/your_spotify/internal/spotify"
	"github.com/Kirari04/your_spotify/internal/spotifydb"
	"github.com/Kirari04/your_spotify/internal/storage"
	"github.com/Kirari04/your_spotify/internal/storage/storedb"
)

const (
	// StatusUploading imports wait for the rest of their files and are not
	// scheduled. They expire after uploadIdleTimeout without a new batch.
	StatusUploading = "uploading"
	StatusQueued    = "queued"
	StatusRunning   = "progress"
	StatusWaiting   = "waiting"
	StatusPaused    = "paused"
	StatusFailed    = "failure"
	StatusDone      = "success"
	StatusRemoved   = "failure-removed"
)

var (
	ErrNotFound          = errors.New("history import not found")
	ErrConflict          = errors.New("history import action conflicts with the current state")
	ErrInvalidFormat     = errors.New("unknown history import format")
	ErrInvalidUpload     = errors.New("invalid history import upload")
	ErrUploadTooLarge    = errors.New("history import upload exceeds the size or file limit")
	ErrUploadSizeChanged = errors.New("history import upload does not match the declared size")
	ErrUploadBusy        = errors.New("too many history uploads are in progress")
	ErrUploadCapacity    = errors.New("history upload storage is full")
	ErrUploadOpen        = errors.New("another history upload is unfinished")
	ErrUploadOffset      = errors.New("history upload batch does not continue the received files")
)

// Store provides the durable engine state and catalog staging.
type Store interface {
	historyimport.Sink
	historyimport.Planner
	historyimport.ResolutionCache
	GetJob(ctx context.Context, spotifyID string, id int64) (storedb.ImportJob, error)
	ListJobs(ctx context.Context, spotifyID string, beforeID int64, limit int) ([]storedb.ImportJob, error)
	LookupCatalogTrack(ctx context.Context, id string) (*historyimport.Track, error)
	StageCatalog(context.Context, historyimport.Job, spotify.Track, []spotify.Artist) error
}

// LoadStagedCatalog returns a zero track when the job has no staged catalog
// entry for the ID. Existing staged artist results must also be returned.
type LoadStagedCatalog func(context.Context, historyimport.Job, string) (spotify.Track, []spotify.Artist, error)

type Service struct {
	db      *storage.Store
	store   Store
	usage   *spotifydb.Store
	engine  historyimport.Engine
	dir     string
	logger  *slog.Logger
	wake    chan struct{}
	running atomic.Bool

	mu     sync.Mutex
	active map[int64]activeClaim // keyed by owner
	served map[int64]time.Time   // last claim per owner, for fair turns

	uploadMu  sync.Mutex
	uploading map[int64]uploadReservation
	reading   map[string]bool
	limits    uploadLimits
	tus       http.Handler
}

func New(db *storage.Store, store Store, load LoadStagedCatalog, client *spotify.Client, dataDir string, logger *slog.Logger) (*Service, error) {
	if db == nil || store == nil || load == nil || client == nil {
		return nil, errors.New("history import storage and Spotify client are required")
	}
	if logger == nil {
		logger = slog.Default()
	}
	directory := filepath.Join(dataDir, "imports")
	if err := os.MkdirAll(directory, 0700); err != nil {
		return nil, err
	}
	spotifyStore := spotifydb.New(db)
	tus, err := newTusHandler()
	if err != nil {
		return nil, err
	}
	return &Service{
		db: db, store: store, usage: spotifyStore, dir: directory, logger: logger, wake: make(chan struct{}, 1),
		uploading: make(map[int64]uploadReservation),
		reading:   make(map[string]bool),
		active:    make(map[int64]activeClaim),
		served:    make(map[int64]time.Time),
		limits:    uploadLimits{concurrent: 4, directories: 64, bytes: 4 << 30},
		tus:       tus,
		engine: historyimport.Engine{
			Sink: store, Planner: store, Cache: store,
			Resolver: resolver{client: client, store: store, load: load, catalog: spotifyStore},
		},
	}, nil
}

// HasActiveClaims reports whether any runtime history import holds a worker slot.
func (s *Service) HasActiveClaims() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.active) != 0
}

func (s *Service) GetJob(ctx context.Context, ownerID, id int64) (storedb.ImportJob, error) {
	user, err := s.db.Read().GetUser(ctx, ownerID)
	if errors.Is(err, sql.ErrNoRows) {
		return storedb.ImportJob{}, ErrNotFound
	}
	if err != nil {
		return storedb.ImportJob{}, err
	}
	row, err := s.store.GetJob(ctx, user.SpotifyID, id)
	if errors.Is(err, sql.ErrNoRows) {
		err = ErrNotFound
	}
	return row, err
}

func (s *Service) ListJobs(ctx context.Context, ownerID, beforeID int64, limit int) ([]storedb.ImportJob, error) {
	user, err := s.db.Read().GetUser(ctx, ownerID)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	rows, err := s.store.ListJobs(ctx, user.SpotifyID, beforeID, limit)
	if errors.Is(err, sql.ErrNoRows) {
		err = ErrNotFound
	}
	return rows, err
}

type metadata struct {
	// Files counts received files. Expected is the declared total, and Bytes
	// and Received track the declared and received size while uploading.
	Files          int                       `json:"files"`
	Expected       int                       `json:"expected,omitempty"`
	Bytes          int64                     `json:"bytes,omitempty"`
	Received       int64                     `json:"received,omitempty"`
	UploadKey      string                    `json:"upload_key,omitempty"`
	FileSizes      []int64                   `json:"file_sizes,omitempty"`
	PartialBytes   int64                     `json:"partial_bytes,omitempty"`
	PauseReason    historyimport.PauseReason `json:"pause_reason,omitempty"`
	ReauthRevision int64                     `json:"reauth_revision,omitempty"`
	BudgetLimit    int                       `json:"budget_limit,omitempty"`
	// BudgetWindow names the allowance that paused the job. Pauses recorded
	// without it resume early only when both allowances have resume room.
	BudgetWindow    string          `json:"budget_window,omitempty"`
	Invalid         bool            `json:"invalid,omitempty"`
	Claim           string          `json:"claim,omitempty"`
	FailureReason   string          `json:"failure_reason,omitempty"`
	Attempts        int             `json:"attempts,omitempty"`
	LegacyMigration json.RawMessage `json:"legacy_migration,omitempty"`
}

// JobPauseReason is empty for jobs without a Spotify wait.
func JobPauseReason(row storedb.ImportJob) historyimport.PauseReason {
	meta, _ := jobMetadata(row)
	return meta.PauseReason
}

// JobFailureReason returns a category that contains no upload or Spotify data.
func JobFailureReason(row storedb.ImportJob) string {
	meta, managed := jobMetadata(row)
	if !managed && migratedImportUnavailable(row, meta) {
		return "missing_legacy_uploads"
	}
	switch meta.FailureReason {
	case "invalid_upload", "planning_limit", "upload_incomplete", "spotify_request", "temporary_failure", "storage_failure":
		return meta.FailureReason
	}
	return ""
}

// JobFiles returns the received and expected file counts of a managed upload.
func JobFiles(row storedb.ImportJob) (files, expected int) {
	meta, managed := jobMetadata(row)
	if !managed {
		return 0, 0
	}
	return meta.Files, max(meta.Files, meta.Expected)
}

func jobMetadata(row storedb.ImportJob) (metadata, bool) {
	var meta metadata
	if json.Unmarshal([]byte(row.MetadataJSON), &meta) != nil {
		return metadata{}, false
	}
	hasFiles := meta.Files > 0 || (meta.Files == 0 && len(meta.FileSizes) == meta.Expected && meta.Expected > 0)
	return meta, row.UploadPath.Valid && managedName(row.UploadPath.String) && hasFiles && meta.Files <= MaxFiles &&
		meta.Expected <= MaxFiles && (row.Status != StatusUploading || meta.Expected > meta.Files)
}

func migratedImportUnavailable(row storedb.ImportJob, meta metadata) bool {
	return meta.Files == 0 && len(meta.LegacyMigration) != 0 &&
		(row.Status == StatusPaused || row.Status == StatusFailed)
}

func managedName(name string) bool {
	return historyimport.ManagedUploadName(name)
}

func (s *Service) Pause(ctx context.Context, ownerID, id int64) (storedb.ImportJob, error) {
	return s.change(ctx, ownerID, id, StatusPaused)
}

func (s *Service) Retry(ctx context.Context, ownerID, id int64) (storedb.ImportJob, error) {
	return s.change(ctx, ownerID, id, StatusQueued)
}

func (s *Service) Cleanup(ctx context.Context, ownerID, id int64) (storedb.ImportJob, error) {
	row, err := s.change(ctx, ownerID, id, StatusRemoved)
	if err == nil {
		s.cleanupTerminal(ctx, row)
	}
	return row, err
}

func (s *Service) change(ctx context.Context, ownerID, id int64, status string) (storedb.ImportJob, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	var updated storedb.ImportJob
	err := s.db.Write(ctx, func(tx *storage.Tx) error {
		row, err := tx.GetImportJob(ctx, id)
		if errors.Is(err, sql.ErrNoRows) || (err == nil && row.UserID != ownerID) {
			return ErrNotFound
		}
		if err != nil {
			return err
		}
		meta, managed := jobMetadata(row)
		if !managed && !(status == StatusRemoved && (migratedImportUnavailable(row, meta) ||
			(row.Status == StatusRemoved && len(meta.LegacyMigration) != 0))) {
			return ErrConflict
		}
		switch status {
		case StatusPaused:
			if row.Status != StatusQueued && row.Status != StatusRunning && row.Status != StatusWaiting {
				return ErrConflict
			}
			// Retain the Spotify deadline if a user pauses an automatic wait.
		case StatusQueued:
			// A resumed import rejoins the owner's queue at its original place.
			if meta.Invalid || (row.Status != StatusPaused && row.Status != StatusFailed) {
				return ErrConflict
			}
			if meta.PauseReason != "" {
				status = StatusWaiting
			}
			if row.Status == StatusFailed {
				meta.Attempts, meta.FailureReason = 0, ""
			}
		case StatusRemoved:
			if row.Status != StatusPaused && row.Status != StatusFailed && row.Status != StatusWaiting &&
				row.Status != StatusRemoved && row.Status != StatusUploading {
				return ErrConflict
			}
			meta.PauseReason = ""
			row.RetryAtMS = sql.NullInt64{}
		}
		meta.Claim = ""
		updated, err = update(ctx, tx, row, status, meta, row.RetryAtMS)
		if err == nil && status == StatusRemoved {
			err = clearStaging(ctx, tx, row.ID)
		}
		return err
	})
	if err == nil {
		if active := s.active[ownerID]; status == StatusPaused && active.id == id {
			active.cancel()
		}
		s.notify()
	}
	return updated, err
}

func update(ctx context.Context, tx *storage.Tx, row storedb.ImportJob, status string, meta metadata, retry sql.NullInt64) (storedb.ImportJob, error) {
	payload, err := json.Marshal(meta)
	if err != nil {
		return storedb.ImportJob{}, err
	}
	return tx.UpdateImportJob(ctx, storedb.UpdateImportJobParams{
		ID: row.ID, ExpectedRevision: row.Revision, Status: status,
		Total: row.Total, Position: row.Position, Checkpoint: row.Checkpoint,
		MetadataJSON: string(payload), RetryAtMS: retry, NowMS: time.Now().UnixMilli(),
	})
}

func (s *Service) notify() {
	select {
	case s.wake <- struct{}{}:
	default:
	}
}

// clearStaging drops the data only an unfinished import needs.
func clearStaging(ctx context.Context, tx *storage.Tx, id int64) error {
	if err := tx.DeleteHistoryImportPlanParts(ctx, id); err != nil {
		return err
	}
	if err := tx.DeleteHistoryImportResolutions(ctx, id); err != nil {
		return err
	}
	if err := tx.DeleteImportJobListens(ctx, id); err != nil {
		return err
	}
	return tx.DeleteHistoryImportCatalog(ctx, id)
}

func (s *Service) removeUnreferencedUpload(ctx context.Context, name string) error {
	s.uploadMu.Lock()
	defer s.uploadMu.Unlock()
	if !managedName(name) || s.inProgressUpload(name) || s.reading[name] {
		return nil
	}
	root, err := os.OpenRoot(s.dir)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	defer root.Close()
	_, err = s.removeIfUnreferenced(ctx, root, name)
	return err
}
