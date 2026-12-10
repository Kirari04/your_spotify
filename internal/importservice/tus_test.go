package importservice

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Kirari04/your_spotify/internal/historyimport"
)

func TestTusUploadResumesFromCommittedOffset(t *testing.T) {
	s, client, owner, other := fixture(t, nil)
	ctx := t.Context()
	const key = "1234567890abcdef1234567890abcdef"
	sizes := []int64{4, 21 << 20}
	row, err := s.StartTus(ctx, owner.ID, historyimport.Privacy, key, sizes)
	must(t, err)
	if got := fmtFiles(row); row.Status != StatusUploading || got != "0/2" {
		t.Fatalf("new upload = %q %s", row.Status, got)
	}
	request := func(method string, userID int64, index int, offset, body string) *httptest.ResponseRecorder {
		t.Helper()
		req := httptest.NewRequest(method, fmt.Sprintf("/tus/%d/%d", row.ID, index), strings.NewReader(body)).WithContext(ctx)
		req.Header.Set("Tus-Resumable", "1.0.0")
		req.Header.Set("Idempotency-Key", key)
		req.Header.Set("Content-Type", "application/offset+octet-stream")
		req.Header.Set("Upload-Offset", offset)
		res := httptest.NewRecorder()
		s.ServeTus(res, req, userID, row.ID, index)
		return res
	}
	if res := request(http.MethodHead, other.ID, 0, "", ""); res.Code != http.StatusNotFound {
		t.Fatalf("another account's upload returned %d", res.Code)
	}
	if res := request(http.MethodPatch, owner.ID, 0, "0", "[ "); res.Code != http.StatusNoContent || res.Header().Get("Upload-Offset") != "2" {
		t.Fatalf("first chunk returned %d: %s (%v)", res.Code, res.Body, res.Header())
	}
	path := filepath.Join(s.dir, row.UploadPath.String, uploadName(0))
	// Simulate data written by a chunk that stopped before committing.
	must(t, os.WriteFile(path, []byte("[ tail"), 0600))
	s = service(t, s.db, client, filepath.Dir(s.dir))
	resumed, err := s.StartTus(ctx, owner.ID, historyimport.Privacy, key, sizes)
	must(t, err)
	if resumed.ID != row.ID {
		t.Fatalf("resumed upload ID = %d, want %d", resumed.ID, row.ID)
	}
	if res := request(http.MethodHead, owner.ID, 0, "", ""); res.Code != http.StatusOK || res.Header().Get("Upload-Offset") != "2" {
		t.Fatalf("resumed offset returned %d: %v", res.Code, res.Header())
	}
	if res := request(http.MethodPatch, owner.ID, 0, "2", " ]"); res.Code != http.StatusNoContent || res.Header().Get("Upload-Offset") != "4" {
		t.Fatalf("completing file returned %d: %s (%v)", res.Code, res.Body, res.Header())
	}
	got, err := os.ReadFile(path)
	must(t, err)
	if string(got) != "[  ]" {
		t.Fatalf("resumed file = %q", got)
	}
	if res := request(http.MethodPatch, owner.ID, 1, "0", strings.Repeat("x", maxTusChunk+1)); res.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("oversized chunk returned %d: %s", res.Code, res.Body)
	}
	if res := request(http.MethodHead, owner.ID, 1, "", ""); res.Code != http.StatusOK ||
		res.Header().Get("Upload-Offset") != "0" || res.Header().Get("Upload-Length") != "22020096" {
		t.Fatalf("large file resource returned %d: %v", res.Code, res.Header())
	}
	if _, err := s.Cleanup(ctx, owner.ID, row.ID); err != nil {
		t.Fatal(err)
	}
	if res := request(http.MethodHead, owner.ID, 1, "", ""); res.Code != http.StatusNotFound {
		t.Fatalf("cleared upload returned %d", res.Code)
	}
}

func TestTusUploadCanBeConfirmedAfterWorkerClaimsIt(t *testing.T) {
	s, _, owner, _ := fixture(t, nil)
	ctx := t.Context()
	const key = "1234567890abcdef1234567890abcdef"
	sizes := []int64{3}
	row, err := s.StartTus(ctx, owner.ID, historyimport.Privacy, key, sizes)
	must(t, err)
	request := func(method, body string) *httptest.ResponseRecorder {
		t.Helper()
		req := httptest.NewRequest(method, fmt.Sprintf("/tus/%d/0", row.ID), strings.NewReader(body)).WithContext(ctx)
		req.Header.Set("Tus-Resumable", "1.0.0")
		req.Header.Set("Idempotency-Key", key)
		req.Header.Set("Content-Type", "application/offset+octet-stream")
		req.Header.Set("Upload-Offset", "0")
		res := httptest.NewRecorder()
		s.ServeTus(res, req, owner.ID, row.ID, 0)
		return res
	}
	if res := request(http.MethodPatch, "bad"); res.Code != http.StatusNoContent {
		t.Fatalf("final chunk returned %d: %s", res.Code, res.Body)
	}
	work, err := s.claimNext(ctx)
	must(t, err)
	if work == nil || work.row.ID != row.ID {
		t.Fatalf("worker didn't claim job %d", row.ID)
	}
	verifyReceipt := func(wantStatus string) {
		t.Helper()
		if res := request(http.MethodHead, ""); res.Code != http.StatusOK ||
			res.Header().Get("Upload-Offset") != "3" || res.Header().Get("Upload-Length") != "3" {
			t.Fatalf("completed file returned %d: %v", res.Code, res.Header())
		}
		replayed, err := s.StartTus(ctx, owner.ID, historyimport.Privacy, key, sizes)
		must(t, err)
		if replayed.ID != row.ID || replayed.Status != wantStatus {
			t.Fatalf("replayed upload = %d (%s), want %d (%s)", replayed.ID, replayed.Status, row.ID, wantStatus)
		}
	}
	verifyReceipt(StatusRunning)
	s.runClaim(ctx, *work)
	removed := status(t, s, owner.ID, row.ID, StatusRemoved)
	if reason := JobFailureReason(removed); reason != "invalid_upload" {
		t.Fatalf("removed import reason = %q", reason)
	}
	verifyReceipt(StatusRemoved)
}
