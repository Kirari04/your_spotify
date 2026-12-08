package migrationdb

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base32"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"

	"github.com/Kirari04/your_spotify/internal/historyimport"
	"github.com/Kirari04/your_spotify/internal/mongomigrate"
	"go.mongodb.org/mongo-driver/v2/bson"
)

type retainedFile struct {
	LegacyPath string
	Path       string `json:",omitempty"`
	SHA256     string `json:",omitempty"`
	Problem    string `json:",omitempty"`
}

func (s *Sink) stageUploads(ctx context.Context, batch mongomigrate.Batch) (map[mongomigrate.SourceID][]retainedFile, error) {
	if batch.Collection != mongomigrate.Imports {
		return nil, nil
	}
	var from, to *os.Root
	defer func() {
		if from != nil {
			_ = from.Close()
		}
		if to != nil {
			_ = to.Close()
		}
	}()
	staged := make(map[mongomigrate.SourceID][]retainedFile)
	for _, record := range batch.Records {
		row, ok := record.(*mongomigrate.Import)
		if !ok {
			return nil, errors.New("expected an import record")
		}
		id, err := bson.ObjectIDFromHex(string(row.SourceID))
		if err != nil {
			return nil, errors.New("invalid import source ID")
		}
		files := make([]retainedFile, len(row.UploadPaths))
		directory := historyimport.UploadPrefix + s.uploadNamespace + base32.StdEncoding.WithPadding(base32.NoPadding).EncodeToString(id[:])
		for position, legacyPath := range row.UploadPaths {
			if err := ctx.Err(); err != nil {
				return nil, err
			}
			file := retainedFile{LegacyPath: legacyPath}
			if row.NeedsUploads() {
				name, err := mongomigrate.UploadName(legacyPath)
				switch {
				case err != nil:
					file.Problem = "invalid-upload-path"
				case s.options.UploadSourceRoot == "":
					file.Problem = "upload-source-root-unspecified"
				default:
					if from == nil {
						from, to, err = s.openUploadRoots()
						if err != nil {
							return nil, err
						}
					}
					if err := to.MkdirAll(directory, 0700); err != nil {
						return nil, err
					}
					target := filepath.Join(directory, historyimport.UploadFileName(position))
					file, err = copyUpload(ctx, from, to, name, target, file)
					if err != nil {
						return nil, fmt.Errorf("copy import %s file %d: %w", id.Hex(), position, err)
					}
				}
			}
			files[position] = file
		}
		for _, file := range files {
			if file.Path != "" {
				if err := syncUploadRoot(to, directory); err != nil {
					return nil, err
				}
				break
			}
		}
		staged[row.SourceID] = files
	}
	if to != nil {
		if err := syncUploadRoot(to, "."); err != nil {
			return nil, err
		}
	}
	return staged, nil
}

func syncUploadRoot(root *os.Root, name string) error {
	dir, err := root.Open(name)
	if err != nil {
		return err
	}
	return errors.Join(dir.Sync(), dir.Close())
}

func (s *Sink) openUploadRoots() (*os.Root, *os.Root, error) {
	from, err := os.OpenRoot(s.options.UploadSourceRoot)
	if err != nil {
		return nil, nil, fmt.Errorf("open legacy upload root: %w", err)
	}
	destination := s.options.UploadDestinationRoot
	if err := os.MkdirAll(destination, 0o700); err != nil {
		from.Close()
		return nil, nil, err
	}
	to, err := os.OpenRoot(destination)
	if err != nil {
		from.Close()
		return nil, nil, err
	}
	fromInfo, fromErr := from.Stat(".")
	toInfo, toErr := to.Stat(".")
	err = errors.Join(fromErr, toErr)
	if err == nil && os.SameFile(fromInfo, toInfo) {
		err = errors.New("legacy and destination upload roots must be different directories")
	}
	if err != nil {
		from.Close()
		to.Close()
		return nil, nil, err
	}
	return from, to, nil
}

func copyUpload(ctx context.Context, from, to *os.Root, name, target string, result retainedFile) (retainedFile, error) {
	// Reject symlinks, directories and special files. Root also confines open
	// and rename if any symlink changes between operations.
	info, err := from.Lstat(name)
	if errors.Is(err, fs.ErrNotExist) {
		result.Problem = "missing-upload-file"
		return result, nil
	}
	if err != nil {
		return result, err
	}
	if !info.Mode().IsRegular() {
		result.Problem = "nonregular-upload-file"
		return result, nil
	}
	input, err := from.Open(name)
	if err != nil {
		return result, err
	}
	defer input.Close()
	fileInfo, err := input.Stat()
	if err != nil {
		return result, err
	}
	if !fileInfo.Mode().IsRegular() || !os.SameFile(info, fileInfo) {
		return result, errors.New("legacy upload changed while opening")
	}
	temp := ".mongo-upload-" + rand.Text()
	output, err := to.OpenFile(temp, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return result, err
	}
	defer to.Remove(temp)
	hash := sha256.New()
	_, err = io.Copy(io.MultiWriter(output, hash), contextReader{ctx, input})
	if err != nil {
		_ = output.Close()
		return result, err
	}
	if err := errors.Join(output.Sync(), output.Close()); err != nil {
		return result, err
	}
	result.SHA256 = hex.EncodeToString(hash.Sum(nil))
	result.Path = target
	return result, to.Rename(temp, target)
}

type contextReader struct {
	ctx context.Context
	r   io.Reader
}

func (r contextReader) Read(p []byte) (int, error) {
	if err := r.ctx.Err(); err != nil {
		return 0, err
	}
	return r.r.Read(p)
}
