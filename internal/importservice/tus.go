package importservice

import (
	"bytes"
	"context"
	"database/sql"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"github.com/Kirari04/your_spotify/internal/historyimport"
	"github.com/Kirari04/your_spotify/internal/storage"
	"github.com/Kirari04/your_spotify/internal/storage/storedb"
	tus "github.com/tus/tusd/v2/pkg/handler"
	"golang.org/x/exp/slog"
)

const maxTusChunk = 512 << 10

// StartTus reserves storage for the whole export and creates its ordered tus
// resources. A repeated start with the same key returns the existing job.
func (s *Service) StartTus(ctx context.Context, ownerID int64, format historyimport.Format, key string, sizes []int64) (storedb.ImportJob, error) {
	if format != historyimport.Privacy && format != historyimport.Extended {
		return storedb.ImportJob{}, ErrInvalidFormat
	}
	if !validUploadKey(key) || len(sizes) == 0 {
		return storedb.ImportJob{}, ErrInvalidUpload
	}
	if len(sizes) > MaxFiles {
		return storedb.ImportJob{}, ErrUploadTooLarge
	}
	var total int64
	for _, size := range sizes {
		if size <= 0 {
			return storedb.ImportJob{}, ErrInvalidUpload
		}
		if size > MaxExportBytes-total {
			return storedb.ImportJob{}, ErrUploadTooLarge
		}
		total += size
	}
	owner, err := s.db.Read().GetUser(ctx, ownerID)
	if errors.Is(err, sql.ErrNoRows) {
		return storedb.ImportJob{}, ErrNotFound
	}
	if err != nil {
		return storedb.ImportJob{}, err
	}
	target := UploadTarget{Format: format, Files: len(sizes), Bytes: total, Key: key, fileSizes: sizes}
	dir, row, _, err := s.reserveUpload(ctx, ownerID, target, total)
	if errors.Is(err, ErrUploadOffset) {
		meta, _ := jobMetadata(row)
		if tusUploadDiscarded(row, meta) {
			return storedb.ImportJob{}, ErrNotFound
		}
		return row, nil
	}
	if errors.Is(err, syscall.ENOSPC) {
		return storedb.ImportJob{}, ErrUploadCapacity
	}
	if err != nil {
		return storedb.ImportJob{}, err
	}
	defer s.releaseUpload(ctx, ownerID)
	if err := syncDirectory(s.dir); err != nil {
		return storedb.ImportJob{}, err
	}
	return s.createUpload(ctx, owner, target, filepath.Base(dir), 0, 0)
}

// ServeTus resolves one resource under the signed-in owner. PATCH shares the
// existing upload reservation so cleanup and multipart requests cannot race it.
func (s *Service) ServeTus(w http.ResponseWriter, r *http.Request, ownerID, jobID int64, index int) {
	ctx := r.Context()
	w.Header().Set("Tus-Resumable", "1.0.0")
	if r.Method == http.MethodPatch {
		s.uploadMu.Lock()
	}
	file, err := s.getTusFile(ctx, ownerID, jobID, index, strings.Trim(r.URL.Path, "/"), r.Header.Get("Idempotency-Key"))
	if r.Method == http.MethodPatch {
		if err == nil {
			if _, busy := s.uploading[ownerID]; busy || len(s.uploading) >= s.limits.concurrent {
				err = ErrUploadBusy
			} else {
				s.uploading[ownerID] = uploadReservation{name: file.job.UploadPath.String, bytes: file.meta.Bytes}
			}
		}
		s.uploadMu.Unlock()
		if err == nil {
			defer s.releaseUpload(ctx, ownerID)
		}
	}
	if err != nil {
		switch {
		case errors.Is(err, ErrNotFound):
			http.Error(w, "history upload not found", http.StatusNotFound)
		case errors.Is(err, ErrUploadBusy):
			http.Error(w, "other history uploads are in progress", http.StatusTooManyRequests)
		default:
			s.logger.ErrorContext(ctx, "load resumable history upload", "error", err)
			http.Error(w, "could not load history upload", http.StatusInternalServerError)
		}
		return
	}
	if r.Method == http.MethodPatch {
		// Read one bounded chunk before committing any of it. This also handles
		// proxies that forward the request without a Content-Length header.
		if r.ContentLength > maxTusChunk {
			http.Error(w, "upload chunk is too large", http.StatusRequestEntityTooLarge)
			return
		}
		control := http.NewResponseController(w)
		_ = control.SetReadDeadline(time.Now().Add(time.Minute))
		chunk, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxTusChunk))
		_ = control.SetReadDeadline(time.Time{})
		if err != nil {
			var limit *http.MaxBytesError
			if errors.As(err, &limit) {
				http.Error(w, "upload chunk is too large", http.StatusRequestEntityTooLarge)
			} else {
				http.Error(w, "upload chunk was interrupted", http.StatusRequestTimeout)
			}
			return
		}
		r = r.Clone(ctx)
		r.Body = io.NopCloser(bytes.NewReader(chunk))
		r.ContentLength = int64(len(chunk))
	}
	s.tus.ServeHTTP(w, r.WithContext(context.WithValue(ctx, tusFileContextKey{}, file)))
}

func newTusHandler() (http.Handler, error) {
	composer := tus.NewStoreComposer()
	composer.UseCore(tusStore{})
	handler, err := tus.NewUnroutedHandler(tus.Config{
		StoreComposer: composer,
		Cors:          &tus.CorsConfig{Disable: true},
		// Avoid logging each protocol request and its byte offset.
		Logger: slog.New(slog.NewTextHandler(io.Discard, nil)),
	})
	if err != nil {
		return nil, err
	}
	return handler.Middleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodHead {
			handler.HeadFile(w, r)
			return
		}
		handler.PatchFile(w, r)
	})), nil
}

type tusFileContextKey struct{}

// The application creates resources together with their job. The tus handler
// only serves HEAD and PATCH on the resource already authorized for this request.
type tusStore struct{}

func (tusStore) NewUpload(context.Context, tus.FileInfo) (tus.Upload, error) {
	return nil, tus.ErrNotImplemented
}

func (tusStore) GetUpload(ctx context.Context, id string) (tus.Upload, error) {
	file, ok := ctx.Value(tusFileContextKey{}).(*tusFile)
	if !ok || file.info.ID != id {
		return nil, tus.ErrNotFound
	}
	return file, nil
}

type tusFile struct {
	service *Service
	job     storedb.ImportJob
	meta    metadata
	info    tus.FileInfo
	path    string
}

func (s *Service) getTusFile(ctx context.Context, ownerID, jobID int64, index int, id, key string) (*tusFile, error) {
	row, err := s.db.Read().GetImportJob(ctx, jobID)
	if errors.Is(err, sql.ErrNoRows) || (err == nil && row.UserID != ownerID) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	meta, managed := jobMetadata(row)
	if !managed || meta.UploadKey != key || tusUploadDiscarded(row, meta) ||
		index < 0 || index >= len(meta.FileSizes) || index > meta.Files {
		return nil, ErrNotFound
	}
	offset := meta.PartialBytes
	if index < meta.Files {
		offset = meta.FileSizes[index]
	}
	return &tusFile{
		service: s, job: row, meta: meta,
		info: tus.FileInfo{ID: id, Size: meta.FileSizes[index], Offset: offset},
		path: filepath.Join(s.dir, row.UploadPath.String, uploadName(index)),
	}, nil
}

// A worker can reject an export before the client confirms its final chunk.
// Keep reporting that the upload arrived so its processing error stays visible.
func tusUploadDiscarded(row storedb.ImportJob, meta metadata) bool {
	return row.Status == StatusRemoved && meta.FailureReason != "invalid_upload" && meta.FailureReason != "planning_limit"
}

func (f *tusFile) GetInfo(context.Context) (tus.FileInfo, error)  { return f.info, nil }
func (*tusFile) GetReader(context.Context) (io.ReadCloser, error) { return nil, tus.ErrNotImplemented }
func (*tusFile) FinishUpload(context.Context) error               { return nil }

func (f *tusFile) WriteChunk(ctx context.Context, offset int64, source io.Reader) (int64, error) {
	n, err := f.writeChunk(ctx, offset, source)
	switch {
	case err == nil:
		return n, nil
	case errors.Is(err, ErrNotFound), errors.Is(err, sql.ErrNoRows):
		return 0, tus.ErrNotFound
	case errors.Is(err, syscall.ENOSPC):
		return 0, tus.NewError("ERR_UPLOAD_STORAGE", "history upload storage is full", http.StatusInsufficientStorage)
	default:
		f.service.logger.ErrorContext(ctx, "save resumable history upload", "job", f.job.ID, "error", err)
		return 0, tus.NewError("ERR_UPLOAD_WRITE", "could not save history upload", http.StatusInternalServerError)
	}
}

func (f *tusFile) writeChunk(ctx context.Context, offset int64, source io.Reader) (int64, error) {
	n, err := writeTusFile(f.path, offset, source)
	if err != nil || n == 0 {
		return n, err
	}
	meta := f.meta
	meta.Received += n
	meta.PartialBytes += n
	status := StatusUploading
	if meta.PartialBytes == f.info.Size {
		meta.PartialBytes = 0
		meta.Files++
		if meta.Files == meta.Expected {
			status = StatusQueued
		}
	}
	saveCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	err = f.service.db.Write(saveCtx, func(tx *storage.Tx) error {
		if err := verifyClaimRow(saveCtx, tx, f.job); err != nil {
			return err
		}
		_, err := update(saveCtx, tx, f.job, status, meta, sql.NullInt64{})
		return err
	})
	if err != nil {
		return 0, err
	}
	if status == StatusQueued {
		f.service.notify()
	}
	return n, nil
}

func writeTusFile(path string, offset int64, source io.Reader) (int64, error) {
	flags := os.O_WRONLY
	if offset == 0 {
		flags |= os.O_CREATE
	}
	file, err := os.OpenFile(path, flags, 0600)
	if err != nil {
		return 0, err
	}
	n, err := appendTusFile(file, offset, source)
	if err = errors.Join(err, file.Close()); err == nil && offset == 0 {
		err = syncDirectory(filepath.Dir(path))
	}
	return n, err
}

func appendTusFile(file *os.File, offset int64, source io.Reader) (int64, error) {
	info, err := file.Stat()
	if err != nil {
		return 0, err
	}
	if info.Size() < offset {
		return 0, io.ErrUnexpectedEOF
	}
	// The DB offset is authoritative after an interrupted or ambiguous commit.
	if info.Size() > offset {
		if err := file.Truncate(offset); err != nil {
			return 0, err
		}
	}
	if _, err := file.Seek(offset, io.SeekStart); err != nil {
		return 0, err
	}
	n, err := io.Copy(file, source)
	if err == nil && n > 0 {
		err = file.Sync()
	}
	return n, err
}
