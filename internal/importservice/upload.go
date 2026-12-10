package importservice

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"syscall"
	"time"

	"github.com/Kirari04/your_spotify/internal/historyimport"
	"github.com/Kirari04/your_spotify/internal/storage"
	"github.com/Kirari04/your_spotify/internal/storage/storedb"
)

const (
	// MaxFiles bounds the files of one import. A client sends them in
	// consecutive requests of up to MaxBatchFiles files and MaxBatchBytes.
	MaxFiles       = historyimport.MaxUploadFiles
	MaxFileBytes   = 20 << 20
	MaxExportBytes = 1 << 30
	MaxBatchFiles  = 50
	MaxBatchBytes  = 32 << 20
	MaxUploadSize  = MaxBatchBytes + 1<<20 // Includes multipart framing.
	uploadPrefix   = historyimport.UploadPrefix

	// An unfinished upload expires after this long without a new batch.
	uploadIdleTimeout = 24 * time.Hour
)

func uploadName(index int) string {
	return historyimport.UploadFileName(index)
}

type uploadLimits struct {
	concurrent, directories int
	bytes                   int64
}

type uploadReservation struct {
	name  string
	bytes int64
}

// UploadTarget selects a new import or the next batch of an unfinished one.
type UploadTarget struct {
	// Format, Files and Bytes start a new import. Files and Bytes declare the
	// whole export. Zero Files makes this request the complete import.
	Format historyimport.Format
	Files  int
	Bytes  int64
	// ImportID appends to an "uploading" import. Offset must equal the number
	// of files the server has already received, which makes a repeated batch
	// safe after an ambiguous response.
	ImportID int64
	Offset   int
	// Key makes a retried start return the same job and identifies its appends.
	Key string
	// fileSizes is set for a tus export, in the order files will be uploaded.
	fileSizes []int64
}

func validUploadKey(key string) bool {
	if len(key) != 32 {
		return false
	}
	var decoded [16]byte
	_, err := hex.Decode(decoded[:], []byte(key))
	return err == nil
}

// Upload streams one bounded batch of export files in submission order. Only
// the authenticated application user ID supplied by the caller is used to
// establish ownership. An append with a stale offset returns the current job
// with ErrUploadOffset so the client can continue from the received count.
func (s *Service) Upload(ctx context.Context, ownerID int64, target UploadTarget, request *http.Request) (_ storedb.ImportJob, resultErr error) {
	defer func() {
		if errors.Is(resultErr, syscall.ENOSPC) {
			resultErr = ErrUploadCapacity
		}
	}()
	owner, err := s.db.Read().GetUser(ctx, ownerID)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			err = ErrNotFound
		}
		return storedb.ImportJob{}, err
	}
	if target.Key != "" && !validUploadKey(target.Key) {
		return storedb.ImportJob{}, ErrInvalidUpload
	}
	reserve := int64(0)
	if target.ImportID == 0 {
		if target.Format != historyimport.Privacy && target.Format != historyimport.Extended {
			return storedb.ImportJob{}, ErrInvalidFormat
		}
		if target.Files > MaxFiles || target.Bytes > MaxExportBytes || target.Bytes > int64(target.Files)*MaxFileBytes {
			return storedb.ImportJob{}, ErrUploadTooLarge
		}
		if target.Files < 0 || target.Offset != 0 || target.Bytes < int64(target.Files) || (target.Files == 0) != (target.Bytes == 0) ||
			(target.Files == 0 && target.Key != "") {
			return storedb.ImportJob{}, ErrInvalidUpload
		}
		// A declared export reserves its storage before the first byte.
		reserve = target.Bytes
	} else if target.Format != "" || target.Files != 0 || target.Bytes != 0 {
		return storedb.ImportJob{}, ErrInvalidUpload
	}
	if request.ContentLength > MaxUploadSize {
		return storedb.ImportJob{}, ErrUploadTooLarge
	}
	limit := request.ContentLength
	if limit <= 0 {
		limit = MaxUploadSize
	}
	if reserve == 0 && target.ImportID == 0 {
		reserve = limit
	}
	request = request.WithContext(ctx)
	request.Body = http.MaxBytesReader(nil, request.Body, limit)
	reader, err := request.MultipartReader()
	if err != nil {
		return storedb.ImportJob{}, ErrInvalidUpload
	}

	dir, session, meta, err := s.reserveUpload(ctx, ownerID, target, reserve)
	if err != nil {
		return session, err
	}
	var written []string
	retain := false
	defer func() {
		defer s.releaseUpload(ctx, ownerID)
		if retain || session.ID == 0 {
			return
		}
		for _, path := range written {
			if err := os.Remove(path); err != nil && !errors.Is(err, fs.ErrNotExist) {
				s.logger.Error("could not remove rejected history upload batch", "error", err)
			}
		}
	}()
	expected := max(meta.Expected, target.Files)
	if session.ID != 0 {
		// Remove leftovers of an earlier batch that never committed.
		for index := meta.Files; index < expected; index++ {
			if err := os.Remove(filepath.Join(dir, uploadName(index))); err != nil && !errors.Is(err, fs.ErrNotExist) {
				return storedb.ImportJob{}, err
			}
		}
	}
	count, received := 0, int64(0)
	for {
		if err := ctx.Err(); err != nil {
			return storedb.ImportJob{}, err
		}
		part, err := reader.NextRawPart()
		if err == io.EOF {
			break
		}
		if err != nil {
			return storedb.ImportJob{}, readError(err)
		}
		index := meta.Files + count
		if count == MaxBatchFiles || (expected != 0 && index == expected) {
			return storedb.ImportJob{}, ErrUploadTooLarge
		}
		if part.FormName() != "imports" || part.FileName() == "" || part.Header.Get("Content-Transfer-Encoding") != "" {
			return storedb.ImportJob{}, ErrInvalidUpload
		}
		path := filepath.Join(dir, uploadName(index))
		written = append(written, path)
		fileLimit := min(int64(MaxFileBytes), MaxBatchBytes-received)
		if expected != 0 {
			fileLimit = min(fileLimit, max(meta.Bytes, target.Bytes)-meta.Received-received)
		}
		n, err := saveUpload(ctx, path, part, fileLimit)
		if err != nil {
			return storedb.ImportJob{}, err
		}
		received += n
		count++
	}
	if count == 0 {
		return storedb.ImportJob{}, ErrInvalidUpload
	}
	if expected != 0 && meta.Files+count == expected && meta.Received+received != max(meta.Bytes, target.Bytes) {
		return storedb.ImportJob{}, ErrUploadSizeChanged
	}
	if err := syncDirectory(dir); err != nil {
		return storedb.ImportJob{}, err
	}
	if err := syncDirectory(s.dir); err != nil {
		return storedb.ImportJob{}, err
	}

	var row storedb.ImportJob
	if session.ID == 0 {
		row, err = s.createUpload(ctx, owner, target, filepath.Base(dir), count, received)
	} else {
		row, err = s.appendUpload(ctx, session, meta, count, received)
	}
	if err != nil {
		// If COMMIT yielded an ambiguous error, keep files until the database
		// confirms that it has no reference to this batch.
		if id := max(row.ID, session.ID); id != 0 && !errors.Is(err, ErrUploadOffset) {
			check, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
			defer cancel()
			current, checkErr := s.db.Read().GetImportJob(check, id)
			stored, _ := jobMetadata(current)
			retain = (checkErr == nil && current.UploadPath.String == filepath.Base(dir) && stored.Files >= meta.Files+count) ||
				(checkErr != nil && !errors.Is(checkErr, sql.ErrNoRows))
		}
		return row, err
	}
	retain = true
	if row.Status == StatusQueued {
		s.notify()
	}
	return row, nil
}

func (s *Service) releaseUpload(ctx context.Context, ownerID int64) {
	s.uploadMu.Lock()
	reservation := s.uploading[ownerID]
	delete(s.uploading, ownerID)
	s.uploadMu.Unlock()

	// Clearing or completing the import may have reached cleanup while
	// this request still held the reservation.
	cleanup, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	if err := s.removeUnreferencedUpload(cleanup, reservation.name); err != nil {
		s.logger.Error("could not remove unreferenced history upload", "error", err)
	}
}

func (s *Service) uploadingJob(ctx context.Context, ownerID int64, target UploadTarget) (storedb.ImportJob, metadata, error) {
	row, err := s.db.Read().GetImportJob(ctx, target.ImportID)
	if errors.Is(err, sql.ErrNoRows) || (err == nil && row.UserID != ownerID) {
		return storedb.ImportJob{}, metadata{}, ErrNotFound
	}
	if err != nil {
		return storedb.ImportJob{}, metadata{}, err
	}
	meta, managed := jobMetadata(row)
	if meta.UploadKey != target.Key || len(meta.FileSizes) != 0 {
		return storedb.ImportJob{}, metadata{}, ErrNotFound
	}
	if !managed || row.Status != StatusUploading || meta.Files != target.Offset {
		return row, metadata{}, ErrUploadOffset
	}
	return row, meta, nil
}

func (s *Service) createUpload(ctx context.Context, owner storedb.User, target UploadTarget, dir string, count int, received int64) (storedb.ImportJob, error) {
	meta := metadata{
		Files: count, Expected: target.Files, Bytes: target.Bytes, Received: received,
		UploadKey: target.Key, FileSizes: target.fileSizes,
	}
	status := StatusUploading
	if target.Files == 0 || count == target.Files {
		status, meta.Expected = StatusQueued, count
	}
	payload, err := json.Marshal(meta)
	if err != nil {
		return storedb.ImportJob{}, err
	}
	var row storedb.ImportJob
	err = s.db.Write(ctx, func(tx *storage.Tx) error {
		current, err := tx.GetUser(ctx, owner.ID)
		if errors.Is(err, sql.ErrNoRows) || (err == nil && current.SpotifyID != owner.SpotifyID) {
			return ErrNotFound
		}
		if err != nil {
			return err
		}
		now := time.Now().UnixMilli()
		row, err = tx.CreateImportJob(ctx, storedb.CreateImportJobParams{
			UserID: owner.ID, Kind: string(target.Format), Status: status,
			UploadPath:   sql.NullString{String: dir, Valid: true},
			MetadataJSON: string(payload), CreatedAtMS: now, UpdatedAtMS: now,
		})
		return err
	})
	return row, err
}

func (s *Service) appendUpload(ctx context.Context, session storedb.ImportJob, meta metadata, count int, received int64) (storedb.ImportJob, error) {
	var row storedb.ImportJob
	err := s.db.Write(ctx, func(tx *storage.Tx) error {
		current, err := tx.GetImportJob(ctx, session.ID)
		if errors.Is(err, sql.ErrNoRows) {
			return ErrNotFound
		}
		if err != nil {
			return err
		}
		if current.UserID != session.UserID || current.UploadPath != session.UploadPath {
			return ErrNotFound
		}
		if current.Revision != session.Revision {
			// Cleared or expired while the batch was arriving.
			row = current
			return ErrUploadOffset
		}
		meta.Files += count
		meta.Received += received
		status := StatusUploading
		if meta.Files == meta.Expected {
			status = StatusQueued
		}
		row, err = update(ctx, tx, current, status, meta, sql.NullInt64{})
		return err
	})
	return row, err
}

// findUploadStart resolves retries before applying the unfinished-upload limit.
func (s *Service) findUploadStart(ctx context.Context, ownerID int64, target UploadTarget) (storedb.ImportJob, error) {
	jobs, err := s.db.Read().ListUserImportJobs(ctx, ownerID)
	if err != nil {
		return storedb.ImportJob{}, err
	}
	open := false
	for _, row := range jobs {
		meta, managed := jobMetadata(row)
		if !managed {
			continue
		}
		if target.Key != "" && meta.UploadKey == target.Key {
			if row.Kind != string(target.Format) || meta.Expected != target.Files || meta.Bytes != target.Bytes ||
				!slices.Equal(meta.FileSizes, target.fileSizes) {
				return storedb.ImportJob{}, ErrInvalidUpload
			}
			return row, ErrUploadOffset
		}
		open = open || row.Status == StatusUploading
	}
	if open {
		return storedb.ImportJob{}, ErrUploadOpen
	}
	return storedb.ImportJob{}, nil
}

// reserveUpload claims the owner's single upload slot. A new import gets a
// fresh directory and reserves size bytes; an append reuses existing, whose
// remaining declared size is already reserved.
func (s *Service) reserveUpload(ctx context.Context, ownerID int64, target UploadTarget, size int64) (string, storedb.ImportJob, metadata, error) {
	s.uploadMu.Lock()
	defer s.uploadMu.Unlock()
	if _, busy := s.uploading[ownerID]; busy {
		return "", storedb.ImportJob{}, metadata{}, ErrUploadBusy
	}
	if len(s.uploading) >= s.limits.concurrent {
		return "", storedb.ImportJob{}, metadata{}, ErrUploadBusy
	}
	if target.ImportID != 0 {
		// Read the offset while acquiring the same slot that guards file writes.
		row, meta, err := s.uploadingJob(ctx, ownerID, target)
		if err != nil {
			return "", row, metadata{}, err
		}
		name := row.UploadPath.String
		s.uploading[ownerID] = uploadReservation{name: name, bytes: meta.Bytes}
		return filepath.Join(s.dir, name), row, meta, nil
	}
	if row, err := s.findUploadStart(ctx, ownerID, target); err != nil {
		return "", row, metadata{}, err
	}
	directories, used, err := s.sweepUploads(ctx)
	if err != nil {
		return "", storedb.ImportJob{}, metadata{}, err
	}
	outstanding, err := s.outstandingUploadBytes(ctx)
	if err != nil {
		return "", storedb.ImportJob{}, metadata{}, err
	}
	used += outstanding
	for _, pending := range s.uploading {
		directories++
		used += pending.bytes
	}
	if directories >= s.limits.directories || size > s.limits.bytes-used {
		return "", storedb.ImportJob{}, metadata{}, ErrUploadCapacity
	}
	name := uploadPrefix + rand.Text()
	dir := filepath.Join(s.dir, name)
	if err := os.Mkdir(dir, 0700); err != nil {
		return "", storedb.ImportJob{}, metadata{}, err
	}
	s.uploading[ownerID] = uploadReservation{name: name, bytes: size}
	return dir, storedb.ImportJob{}, metadata{}, nil
}

// outstandingUploadBytes is the declared size that unfinished uploads have
// not sent yet. Their received files count through the directory sweep.
func (s *Service) outstandingUploadBytes(ctx context.Context) (int64, error) {
	rows, err := s.db.Read().ListImportJobsByStatus(ctx, StatusUploading)
	if err != nil {
		return 0, err
	}
	var total int64
	for _, row := range rows {
		if s.inProgressUpload(row.UploadPath.String) {
			continue // The live reservation already accounts for the whole export.
		}
		if meta, managed := jobMetadata(row); managed {
			total += max(0, meta.Bytes-meta.Received)
		}
	}
	return total, nil
}

func (s *Service) inProgressUpload(name string) bool {
	for _, pending := range s.uploading {
		if pending.name == name {
			return true
		}
	}
	return false
}

// sweepUploads requires uploadMu. Existing reservations exclude uncommitted
// uploads from deletion up to and including successful or ambiguous COMMIT.
// The application lock excludes another process admitting uploads.
func (s *Service) sweepUploads(ctx context.Context) (directories int, bytes int64, err error) {
	root, err := os.OpenRoot(s.dir)
	if err != nil {
		return 0, 0, err
	}
	defer root.Close()
	entries, err := fs.ReadDir(root.FS(), ".")
	if err != nil {
		return 0, 0, err
	}
	for _, entry := range entries {
		name := entry.Name()
		if !managedName(name) || s.inProgressUpload(name) {
			continue
		}
		if !s.reading[name] {
			removed, err := s.removeIfUnreferenced(ctx, root, name)
			if err != nil {
				return 0, 0, err
			}
			if removed {
				continue
			}
		}
		directories++
		err = fs.WalkDir(root.FS(), name, func(_ string, file fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if err := ctx.Err(); err != nil {
				return err
			}
			if file.Type().IsRegular() {
				info, err := file.Info()
				if err != nil {
					return err
				}
				bytes += info.Size()
			}
			return nil
		})
		if err != nil {
			return 0, 0, err
		}
	}
	return directories, bytes, nil
}

func (s *Service) removeIfUnreferenced(ctx context.Context, root *os.Root, name string) (bool, error) {
	live, err := s.db.Read().HasLiveHistoryImportUpload(ctx, sql.NullString{String: name, Valid: true})
	if err != nil || live {
		return false, err
	}
	err = root.RemoveAll(name)
	return err == nil, err
}

type uploadReader struct {
	ctx context.Context
	io.Reader
}

func (r uploadReader) Read(buffer []byte) (int, error) {
	if err := r.ctx.Err(); err != nil {
		return 0, err
	}
	n, err := r.Reader.Read(buffer)
	if err != nil && err != io.EOF {
		return n, readError(err)
	}
	return n, err
}

func readError(err error) error {
	var size *http.MaxBytesError
	if errors.As(err, &size) {
		return ErrUploadTooLarge
	}
	return ErrInvalidUpload
}

func saveUpload(ctx context.Context, path string, source io.Reader, limit int64) (int64, error) {
	file, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return 0, err
	}
	n, err := io.Copy(file, io.LimitReader(uploadReader{ctx, source}, limit+1))
	if err == nil && n > limit {
		err = ErrUploadTooLarge
	}
	if err == nil && n == 0 {
		err = ErrInvalidUpload
	}
	if err == nil {
		err = file.Sync()
	}
	return n, errors.Join(err, file.Close())
}

func syncDirectory(path string) error {
	directory, err := os.Open(path)
	if err != nil {
		return err
	}
	return errors.Join(directory.Sync(), directory.Close())
}
