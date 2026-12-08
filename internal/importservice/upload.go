package importservice

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"syscall"
	"time"

	"github.com/Kirari04/your_spotify/internal/historyimport"
	"github.com/Kirari04/your_spotify/internal/storage"
	"github.com/Kirari04/your_spotify/internal/storage/storedb"
)

const (
	MaxFiles      = historyimport.MaxUploadFiles
	MaxFileBytes  = 20 << 20
	MaxUploadSize = MaxFiles*MaxFileBytes + 1<<20 // Includes multipart framing.
	uploadPrefix  = historyimport.UploadPrefix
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

// Upload streams the imports parts in submission order. Only the authenticated
// application user ID supplied by the caller is used to establish ownership.
func (s *Service) Upload(ctx context.Context, ownerID int64, format historyimport.Format, request *http.Request) (_ storedb.ImportJob, resultErr error) {
	defer func() {
		if errors.Is(resultErr, syscall.ENOSPC) {
			resultErr = ErrUploadCapacity
		}
	}()
	if format != historyimport.Privacy && format != historyimport.Extended {
		return storedb.ImportJob{}, ErrInvalidFormat
	}
	owner, err := s.db.Read().GetUser(ctx, ownerID)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			err = ErrNotFound
		}
		return storedb.ImportJob{}, err
	}
	if err := canQueue(ctx, s.db.Read(), ownerID, 0); err != nil {
		return storedb.ImportJob{}, err
	}
	if request.ContentLength > MaxUploadSize {
		return storedb.ImportJob{}, ErrUploadTooLarge
	}
	limit := request.ContentLength
	if limit <= 0 {
		limit = MaxUploadSize
	}
	request = request.WithContext(ctx)
	request.Body = http.MaxBytesReader(nil, request.Body, limit)
	reader, err := request.MultipartReader()
	if err != nil {
		return storedb.ImportJob{}, ErrInvalidUpload
	}

	dir, err := s.reserveUpload(ctx, ownerID, limit)
	if err != nil {
		return storedb.ImportJob{}, err
	}
	retain := false
	defer func() {
		defer func() {
			s.uploadMu.Lock()
			delete(s.uploading, ownerID)
			s.uploadMu.Unlock()
		}()
		if !retain {
			if err := os.RemoveAll(dir); err != nil {
				s.logger.Error("could not remove incomplete history upload", "error", err)
			}
		}
	}()
	count := 0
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
		if count == MaxFiles {
			return storedb.ImportJob{}, ErrUploadTooLarge
		}
		if part.FormName() != "imports" || part.FileName() == "" || part.Header.Get("Content-Transfer-Encoding") != "" {
			return storedb.ImportJob{}, ErrInvalidUpload
		}
		if err := saveUpload(ctx, filepath.Join(dir, uploadName(count)), part); err != nil {
			return storedb.ImportJob{}, err
		}
		count++
	}
	if count == 0 {
		return storedb.ImportJob{}, ErrInvalidUpload
	}
	if err := syncDirectory(dir); err != nil {
		return storedb.ImportJob{}, err
	}
	if err := syncDirectory(s.dir); err != nil {
		return storedb.ImportJob{}, err
	}

	meta, err := json.Marshal(metadata{Files: count})
	if err != nil {
		return storedb.ImportJob{}, err
	}
	var row storedb.ImportJob
	err = s.db.Write(ctx, func(tx *storage.Tx) error {
		current, err := tx.GetUser(ctx, ownerID)
		if errors.Is(err, sql.ErrNoRows) || (err == nil && current.SpotifyID != owner.SpotifyID) {
			return ErrNotFound
		}
		if err != nil {
			return err
		}
		if err := canQueue(ctx, tx.Queries, ownerID, 0); err != nil {
			return err
		}
		now := time.Now().UnixMilli()
		row, err = tx.CreateImportJob(ctx, storedb.CreateImportJobParams{
			UserID: ownerID, Kind: string(format), Status: StatusQueued,
			UploadPath:   sql.NullString{String: filepath.Base(dir), Valid: true},
			MetadataJSON: string(meta), CreatedAtMS: now, UpdatedAtMS: now,
		})
		return err
	})
	if err != nil {
		// If COMMIT yielded an ambiguous error, keep files until the database
		// confirms that it has no reference to this exact directory.
		if row.ID != 0 {
			check, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
			defer cancel()
			current, checkErr := s.db.Read().GetImportJob(check, row.ID)
			retain = (checkErr == nil && current.UploadPath == row.UploadPath) ||
				(checkErr != nil && !errors.Is(checkErr, sql.ErrNoRows))
		}
		return storedb.ImportJob{}, err
	}
	retain = true
	s.notify()
	return row, nil
}

func (s *Service) reserveUpload(ctx context.Context, ownerID, size int64) (string, error) {
	s.uploadMu.Lock()
	defer s.uploadMu.Unlock()
	if _, busy := s.uploading[ownerID]; busy {
		return "", ErrConflict
	}
	if len(s.uploading) >= s.limits.concurrent {
		return "", ErrUploadBusy
	}
	directories, used, err := s.sweepUploads(ctx)
	if err != nil {
		return "", err
	}
	for _, pending := range s.uploading {
		directories++
		used += pending.bytes
	}
	if directories >= s.limits.directories || size > s.limits.bytes-used {
		return "", ErrUploadCapacity
	}
	name := uploadPrefix + rand.Text()
	dir := filepath.Join(s.dir, name)
	if err := os.Mkdir(dir, 0700); err != nil {
		return "", err
	}
	s.uploading[ownerID] = uploadReservation{name: name, bytes: size}
	return dir, nil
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

func saveUpload(ctx context.Context, path string, source io.Reader) error {
	file, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return err
	}
	n, err := io.Copy(file, io.LimitReader(uploadReader{ctx, source}, MaxFileBytes+1))
	if err == nil && n > MaxFileBytes {
		err = ErrUploadTooLarge
	}
	if err == nil && n == 0 {
		err = ErrInvalidUpload
	}
	if err == nil {
		err = file.Sync()
	}
	return errors.Join(err, file.Close())
}

func syncDirectory(path string) error {
	directory, err := os.Open(path)
	if err != nil {
		return err
	}
	return errors.Join(directory.Sync(), directory.Close())
}
