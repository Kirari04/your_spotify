package importrpc

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"strconv"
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
	if row.Total.Valid && row.Total.Int64 >= 0 {
		total := uint64(row.Total.Int64)
		job.Total = &total
	}
	if row.RetryAtMS.Valid {
		job.RetryAt = timestamppb.New(time.UnixMilli(row.RetryAtMS.Int64))
	}
	return job
}

func (s *Service) Upload(w http.ResponseWriter, r *http.Request, owner int64) {
	row, err := s.imports.Upload(r.Context(), owner, historyimport.Format(r.URL.Query().Get("format")), r)
	if err != nil {
		switch {
		case errors.Is(err, importservice.ErrUploadTooLarge):
			http.Error(w, "upload exceeds the size or file limit", http.StatusRequestEntityTooLarge)
		case errors.Is(err, importservice.ErrInvalidFormat), errors.Is(err, importservice.ErrInvalidUpload):
			http.Error(w, "invalid history import upload", http.StatusBadRequest)
		case errors.Is(err, importservice.ErrNotFound):
			http.Error(w, "account not found", http.StatusNotFound)
		case errors.Is(err, importservice.ErrConflict):
			http.Error(w, "another history import is active", http.StatusConflict)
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
	body, err := protojson.Marshal(jobMessage(row))
	if err != nil {
		s.logger.ErrorContext(r.Context(), "encode new history import", "error", err)
		http.Error(w, "could not encode history import", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusCreated)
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
