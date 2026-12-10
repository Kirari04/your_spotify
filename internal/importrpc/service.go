package importrpc

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"mime"
	"net/http"
	"strconv"
	"strings"
	"time"

	"connectrpc.com/connect/v2"
	"github.com/Kirari04/your_spotify/internal/gen/yourspotify/v1"
	"github.com/Kirari04/your_spotify/internal/gen/yourspotify/v1/yourspotifyv1connect"
	"github.com/Kirari04/your_spotify/internal/historyimport"
	"github.com/Kirari04/your_spotify/internal/importservice"
	"github.com/Kirari04/your_spotify/internal/storage/storedb"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/types/known/timestamppb"
)

type Service struct {
	imports     *importservice.Service
	requireUser func(context.Context) (int64, error)
	logger      *slog.Logger
}

func New(imports *importservice.Service, logger *slog.Logger) *Service {
	return &Service{imports: imports, logger: logger}
}

func (s *Service) Register(rpc *connect.Server, requireUser func(context.Context) (int64, error)) {
	s.requireUser = requireUser
	yourspotifyv1connect.RegisterImportServiceHandler(rpc, s)
}

func (s *Service) ListImports(ctx context.Context, req *yourspotifyv1.ListImportsRequest) (*yourspotifyv1.ListImportsResponse, error) {
	owner, err := s.requireUser(ctx)
	if err != nil {
		return nil, err
	}
	var before int64
	if req.BeforeId != "" {
		before, err = parseID(req.BeforeId)
		if err != nil {
			return nil, err
		}
	}
	limit := int(req.Limit)
	if limit == 0 {
		limit = 50
	}
	if req.Limit > 100 {
		return nil, connect.NewError(connect.CodeInvalidArgument, "limit must be at most 100")
	}
	rows, err := s.imports.ListJobs(ctx, owner, before, min(limit+1, 100))
	if err != nil {
		return nil, s.rpcError(ctx, err)
	}
	response := &yourspotifyv1.ListImportsResponse{}
	hasMore := len(rows) > limit
	if hasMore {
		rows = rows[:limit]
	} else if limit == 100 && len(rows) == limit {
		more, err := s.imports.ListJobs(ctx, owner, rows[limit-1].ID, 1)
		if err != nil {
			return nil, s.rpcError(ctx, err)
		}
		hasMore = len(more) != 0
	}
	for _, row := range rows {
		response.Imports = append(response.Imports, jobMessage(row))
	}
	if hasMore {
		response.NextBeforeId = response.Imports[len(response.Imports)-1].Id
	}
	return response, nil
}

func (s *Service) PauseImport(ctx context.Context, req *yourspotifyv1.PauseImportRequest) (*yourspotifyv1.PauseImportResponse, error) {
	job, err := s.change(ctx, req.Id, s.imports.Pause)
	if err != nil {
		return nil, err
	}
	return &yourspotifyv1.PauseImportResponse{Job: job}, nil
}

func (s *Service) RetryImport(ctx context.Context, req *yourspotifyv1.RetryImportRequest) (*yourspotifyv1.RetryImportResponse, error) {
	job, err := s.change(ctx, req.Id, s.imports.Retry)
	if err != nil {
		return nil, err
	}
	return &yourspotifyv1.RetryImportResponse{Job: job}, nil
}

func (s *Service) DeleteImport(ctx context.Context, req *yourspotifyv1.DeleteImportRequest) (*yourspotifyv1.DeleteImportResponse, error) {
	if _, err := s.change(ctx, req.Id, s.imports.Cleanup); err != nil {
		return nil, err
	}
	return &yourspotifyv1.DeleteImportResponse{}, nil
}

func (s *Service) change(ctx context.Context, rawID string, action func(context.Context, int64, int64) (storedb.ImportJob, error)) (*yourspotifyv1.HistoryImport, error) {
	owner, err := s.requireUser(ctx)
	if err != nil {
		return nil, err
	}
	id, err := parseID(rawID)
	if err != nil {
		return nil, err
	}
	job, err := action(ctx, owner, id)
	if err != nil {
		return nil, s.rpcError(ctx, err)
	}
	return jobMessage(job), nil
}

func parseID(value string) (int64, error) {
	id, err := strconv.ParseInt(value, 10, 64)
	if err != nil || id < 1 || strconv.FormatInt(id, 10) != value {
		return 0, connect.NewError(connect.CodeInvalidArgument, "invalid import ID")
	}
	return id, nil
}

func jobMessage(row storedb.ImportJob) *yourspotifyv1.HistoryImport {
	job := &yourspotifyv1.HistoryImport{
		Id: strconv.FormatInt(row.ID, 10), Format: row.Kind, Status: row.Status,
		Position: uint64(max(0, row.Position)), PauseReason: string(importservice.JobPauseReason(row)),
		CreatedAt:     timestamppb.New(time.UnixMilli(row.CreatedAtMS)),
		FailureReason: importservice.JobFailureReason(row),
	}
	files, expected := importservice.JobFiles(row)
	job.Files, job.ExpectedFiles = uint32(files), uint32(expected)
	if row.Total.Valid && row.Total.Int64 >= 0 {
		total := uint64(row.Total.Int64)
		job.Total = &total
	}
	if row.RetryAtMS.Valid {
		job.RetryAt = timestamppb.New(time.UnixMilli(row.RetryAtMS.Int64))
	}
	return job
}

// Upload serves the import manifest and tus resources. Existing multipart
// clients can still start an import or finish sending a previously started one.
func (s *Service) Upload(w http.ResponseWriter, r *http.Request, owner int64) {
	if r.Method == http.MethodHead || r.Method == http.MethodPatch {
		path := strings.TrimPrefix(r.URL.Path, "/api/history-import/upload/tus/")
		rawID, rawIndex, _ := strings.Cut(path, "/")
		id, err := parseID(rawID)
		index, indexErr := strconv.Atoi(rawIndex)
		if err != nil || indexErr != nil || index < 0 || strconv.Itoa(index) != rawIndex {
			http.NotFound(w, r)
			return
		}
		s.imports.ServeTus(w, r, owner, id, index)
		return
	}
	if r.Method == http.MethodGet {
		id, err := parseID(r.URL.Query().Get("import"))
		if err != nil {
			http.NotFound(w, r)
			return
		}
		row, err := s.imports.GetJob(r.Context(), owner, id)
		s.writeUploadResult(w, r, http.StatusOK, row, err)
		return
	}
	mediaType, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if mediaType == "application/json" {
		s.startTus(w, r, owner)
		return
	}
	target, ok := uploadTarget(r)
	if !ok {
		http.Error(w, "invalid history import upload", http.StatusBadRequest)
		return
	}
	row, err := s.imports.Upload(r.Context(), owner, target, r)
	status := http.StatusOK
	if target.ImportID == 0 {
		status = http.StatusCreated
	}
	s.writeUploadResult(w, r, status, row, err)
}

func (s *Service) startTus(w http.ResponseWriter, r *http.Request, owner int64) {
	var manifest struct {
		Format historyimport.Format `json:"format"`
		Files  []int64              `json:"files"`
	}
	decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4<<10))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&manifest); err != nil || decoder.Decode(new(any)) != io.EOF {
		http.Error(w, "invalid history import manifest", http.StatusBadRequest)
		return
	}
	row, err := s.imports.StartTus(r.Context(), owner, manifest.Format, r.Header.Get("Idempotency-Key"), manifest.Files)
	s.writeUploadResult(w, r, http.StatusCreated, row, err)
}

func (s *Service) writeUploadResult(w http.ResponseWriter, r *http.Request, status int, row storedb.ImportJob, err error) {
	if err != nil {
		switch {
		case errors.Is(err, importservice.ErrUploadOffset) && row.ID != 0:
			// The client continues from the received file count, if uploading.
			writeJob(w, r, s.logger, http.StatusConflict, row)
		case errors.Is(err, importservice.ErrUploadTooLarge):
			http.Error(w, "upload exceeds the size or file limit", http.StatusRequestEntityTooLarge)
		case errors.Is(err, importservice.ErrUploadSizeChanged):
			http.Error(w, "upload size does not match the declared export size", http.StatusUnprocessableEntity)
		case errors.Is(err, importservice.ErrInvalidFormat), errors.Is(err, importservice.ErrInvalidUpload):
			http.Error(w, "invalid history import upload", http.StatusBadRequest)
		case errors.Is(err, importservice.ErrNotFound):
			http.Error(w, "history import not found", http.StatusNotFound)
		case errors.Is(err, importservice.ErrUploadOpen), errors.Is(err, importservice.ErrUploadOffset):
			http.Error(w, "another history upload is unfinished", http.StatusConflict)
		case errors.Is(err, importservice.ErrUploadBusy):
			http.Error(w, "other history uploads are in progress", http.StatusTooManyRequests)
		case errors.Is(err, importservice.ErrUploadCapacity):
			http.Error(w, "history upload storage is full", http.StatusInsufficientStorage)
		case r.Context().Err() == nil:
			s.logger.ErrorContext(r.Context(), "accept history import upload", "error", err)
			http.Error(w, "could not accept history import", http.StatusInternalServerError)
		}
		return
	}
	writeJob(w, r, s.logger, status, row)
}

func uploadTarget(r *http.Request) (importservice.UploadTarget, bool) {
	query := r.URL.Query()
	number := func(name string) (int64, bool) {
		value := query.Get(name)
		if value == "" {
			return 0, true
		}
		n, err := strconv.ParseInt(value, 10, 64)
		return n, err == nil && n >= 0 && strconv.FormatInt(n, 10) == value
	}
	files, okFiles := number("files")
	bytes, okBytes := number("bytes")
	offset, okOffset := number("offset")
	target := importservice.UploadTarget{
		Format: historyimport.Format(query.Get("format")),
		Files:  int(min(files, importservice.MaxFiles+1)), Bytes: bytes, Offset: int(min(offset, importservice.MaxFiles+1)),
		Key: r.Header.Get("Idempotency-Key"),
	}
	if raw := query.Get("import"); raw != "" {
		id, err := parseID(raw)
		if err != nil || !query.Has("offset") {
			return target, false
		}
		target.ImportID = id
	}
	return target, okFiles && okBytes && okOffset
}

func writeJob(w http.ResponseWriter, r *http.Request, logger *slog.Logger, status int, row storedb.ImportJob) {
	body, err := protojson.Marshal(jobMessage(row))
	if err != nil {
		logger.ErrorContext(r.Context(), "encode history import", "error", err)
		http.Error(w, "could not encode history import", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_, _ = w.Write(body)
}

func (s *Service) rpcError(ctx context.Context, err error) error {
	switch {
	case errors.Is(err, context.Canceled):
		return connect.NewError(connect.CodeCanceled, "request canceled")
	case errors.Is(err, context.DeadlineExceeded):
		return connect.NewError(connect.CodeDeadlineExceeded, "request timed out")
	case errors.Is(err, importservice.ErrNotFound):
		return connect.NewError(connect.CodeNotFound, "history import not found")
	case errors.Is(err, importservice.ErrConflict):
		return connect.NewError(connect.CodeAborted, "history import state changed")
	default:
		s.logger.ErrorContext(ctx, "update history import", "error", err)
		return connect.NewError(connect.CodeInternal, "could not complete history import request")
	}
}
