package importservice

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/Kirari04/your_spotify/internal/historyimport"
	"github.com/Kirari04/your_spotify/internal/importdb"
	"github.com/Kirari04/your_spotify/internal/spotify"
	"github.com/Kirari04/your_spotify/internal/spotifydb"
	"github.com/Kirari04/your_spotify/internal/storage"
	"github.com/Kirari04/your_spotify/internal/storage/storedb"
)

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(req *http.Request) (*http.Response, error) { return f(req) }

func fixture(t *testing.T, roundTrip roundTripFunc) (*Service, *spotify.Client, storedb.User, storedb.User) {
	t.Helper()
	ctx := t.Context()
	dir := t.TempDir()
	db, err := storage.Open(ctx, filepath.Join(dir, "test.sqlite"))
	must(t, err)
	t.Cleanup(func() { must(t, db.Close()) })
	var alice, bob storedb.User
	must(t, db.Write(ctx, func(tx *storage.Tx) error {
		alice, err = tx.CreateUser(ctx, storedb.CreateUserParams{SpotifyID: "alice"})
		if err != nil {
			return err
		}
		bob, err = tx.CreateUser(ctx, storedb.CreateUserParams{SpotifyID: "bob"})
		return err
	}))
	setCredentials(t, db, alice.ID, "synthetic")
	if roundTrip == nil {
		roundTrip = func(*http.Request) (*http.Response, error) {
			return nil, errors.New("unexpected network request")
		}
	}
	store := spotifydb.New(db)
	queue, err := spotify.NewQueue(ctx, store, roundTrip, time.Nanosecond, nil)
	must(t, err)
	client := spotify.NewClient(queue, store, spotify.OAuthConfig{})
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		must(t, client.Drain(ctx))
	})
	return service(t, db, client, dir), client, alice, bob
}

func service(t *testing.T, db *storage.Store, client *spotify.Client, dir string) *Service {
	t.Helper()
	adapter := importdb.New(db)
	s, err := New(db, adapter, func(ctx context.Context, job historyimport.Job, id string) (spotify.Track, []spotify.Artist, error) {
		row, err := adapter.LoadStagedCatalog(ctx, job, id)
		if row == nil {
			return spotify.Track{}, nil, err
		}
		return row.Track, row.Artists, err
	}, client, dir, nil)
	must(t, err)
	return s
}

func setCredentials(t *testing.T, db *storage.Store, id int64, access string) {
	t.Helper()
	ctx := t.Context()
	must(t, db.Write(ctx, func(tx *storage.Tx) error {
		_, err := tx.PutSpotifyCredentials(ctx, storedb.PutSpotifyCredentialsParams{
			UserID: id, TokenType: "Bearer",
			AccessToken: sql.NullString{String: access, Valid: true},
			ExpiresAtMS: sql.NullInt64{Int64: time.Now().Add(time.Hour).UnixMilli(), Valid: true},
		})
		return err
	}))
}

func setBudget(t *testing.T, db *storage.Store, budget int64) {
	t.Helper()
	must(t, db.Write(t.Context(), func(tx *storage.Tx) error {
		return tx.PutInstanceSettings(t.Context(), storedb.PutInstanceSettingsParams{SpotifyDailyBudget: budget})
	}))
}

func setHourlyBudget(t *testing.T, db *storage.Store, budget int64) {
	t.Helper()
	must(t, db.Write(t.Context(), func(tx *storage.Tx) error {
		return tx.PutSpotifyHourlyBudget(t.Context(), budget)
	}))
}

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func uploadRequest(t *testing.T, field string, files ...string) *http.Request {
	t.Helper()
	var body bytes.Buffer
	writer := multipart.NewWriter(&body)
	for _, data := range files {
		part, err := writer.CreateFormFile(field, "../../untrusted.json")
		must(t, err)
		_, err = io.WriteString(part, data)
		must(t, err)
	}
	must(t, writer.Close())
	req := httptest.NewRequest(http.MethodPost, "/import/privacy", &body)
	req.Header.Set("Content-Type", writer.FormDataContentType())
	return req
}

func upload(t *testing.T, s *Service, id int64, kind historyimport.Format, files ...string) storedb.ImportJob {
	t.Helper()
	row, err := s.Upload(t.Context(), id, UploadTarget{Format: kind}, uploadRequest(t, "imports", files...))
	must(t, err)
	return row
}

func status(t *testing.T, s *Service, owner, job int64, want string) storedb.ImportJob {
	t.Helper()
	row, err := s.GetJob(t.Context(), owner, job)
	must(t, err)
	if row.Status != want {
		t.Fatalf("job status = %q, want %q", row.Status, want)
	}
	return row
}

func runOne(t *testing.T, s *Service) {
	t.Helper()
	ctx := t.Context()
	work, err := s.claimNext(ctx)
	must(t, err)
	if work == nil {
		t.Fatal("no import was claimed")
	}
	s.runClaim(ctx, *work)
}

func verifyIdle(t *testing.T, s *Service) {
	t.Helper()
	work, err := s.claimNext(t.Context())
	must(t, err)
	if work != nil {
		t.Fatal("claimed a job before it was ready")
	}
}

func TestUploadOwnershipAndCleanup(t *testing.T) {
	s, _, alice, bob := fixture(t, nil)
	ctx := t.Context()
	job := upload(t, s, alice.ID, historyimport.Privacy, "[]", "[ ]")
	root := filepath.Join(s.dir, job.UploadPath.String)
	if !managedName(job.UploadPath.String) {
		t.Fatalf("unexpected generated upload directory %q", job.UploadPath.String)
	}
	for i, want := range []string{"[]", "[ ]"} {
		path := filepath.Join(root, uploadName(i))
		got, err := os.ReadFile(path)
		must(t, err)
		if string(got) != want {
			t.Fatalf("part %d = %q, want %q", i, got, want)
		}
		info, err := os.Stat(path)
		must(t, err)
		if info.Mode().Perm() != 0600 {
			t.Fatalf("part %d has mode %v", i, info.Mode())
		}
	}
	for _, action := range []func(context.Context, int64, int64) (storedb.ImportJob, error){
		s.GetJob, s.Pause, s.Retry, s.Cleanup,
	} {
		if _, err := action(ctx, bob.ID, job.ID); !errors.Is(err, ErrNotFound) {
			t.Fatalf("cross-owner action returned %v", err)
		}
	}
	rows, err := s.ListJobs(ctx, bob.ID, 0, 0)
	must(t, err)
	if len(rows) != 0 {
		t.Fatal("other owner can list the import")
	}
	// Another export queues behind the first one.
	upload(t, s, alice.ID, historyimport.Privacy, "[]")
	_, err = s.Pause(ctx, alice.ID, job.ID)
	must(t, err)
	_, err = s.Cleanup(ctx, alice.ID, job.ID)
	must(t, err)
	status(t, s, alice.ID, job.ID, StatusRemoved)
	if _, err := os.Stat(root); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("removed upload stat: %v", err)
	}
}

func TestUploadRejectsLimitsAndRemovesPartialFiles(t *testing.T) {
	s, _, alice, _ := fixture(t, nil)
	tooMany := make([]string, MaxBatchFiles+1)
	for i := range tooMany {
		tooMany[i] = "[]"
	}
	for _, tc := range []struct {
		name, field string
		files       []string
		want        error
	}{
		{"wrong field", "ownerId", []string{"[]"}, ErrInvalidUpload},
		{"empty upload", "imports", nil, ErrInvalidUpload},
		{"too many parts", "imports", tooMany, ErrUploadTooLarge},
		{"too many bytes", "imports", []string{"[]", strings.Repeat("x", MaxFileBytes+1)}, ErrUploadTooLarge},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, err := s.Upload(t.Context(), alice.ID, UploadTarget{Format: historyimport.Privacy}, uploadRequest(t, tc.field, tc.files...))
			if !errors.Is(err, tc.want) {
				t.Fatalf("upload error = %v, want %v", err, tc.want)
			}
			entries, err := os.ReadDir(s.dir)
			must(t, err)
			if len(entries) != 0 {
				t.Fatalf("rejected upload left %d directories", len(entries))
			}
		})
	}
}

func response(code int, body string) *http.Response {
	return &http.Response{StatusCode: code, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(body))}
}

const privacyPlay = `[{"endTime":"2024-01-02 12:45","artistName":"First","trackName":"A & B","msPlayed":40000}]`
const track = `{"id":"returned","type":"track","name":"A & B","duration_ms":90000,"artists":[{"id":"first","name":"First"},{"id":"second","name":"Second"}],"album":{"id":"album","name":"Release","images":[{"url":"https://example.test/cover.png"}],"artists":[{"id":"first","name":"First"}]},"external_ids":{"isrc":"ab-cde-24-00001"}}`

func TestBudgetPauseResumesDurableEnrichmentAfterRestart(t *testing.T) {
	for _, test := range []struct {
		name         string
		limit, raise func(*testing.T, *storage.Store)
		window       time.Duration
	}{
		{
			name:   "daily",
			limit:  func(t *testing.T, db *storage.Store) { setBudget(t, db, 2) },
			raise:  func(t *testing.T, db *storage.Store) { setBudget(t, db, 500) },
			window: 25 * time.Hour,
		},
		{
			name:   "hourly",
			limit:  func(t *testing.T, db *storage.Store) { setHourlyBudget(t, db, 2) },
			raise:  func(t *testing.T, db *storage.Store) { setHourlyBudget(t, db, 300) },
			window: 2 * time.Hour,
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			testBudgetPauseResumes(t, test.limit, test.raise, test.window)
		})
	}
}

func testBudgetPauseResumes(t *testing.T, limit, raise func(*testing.T, *storage.Store), window time.Duration) {
	requests := make(chan string, 8)
	s, client, alice, _ := fixture(t, func(req *http.Request) (*http.Response, error) {
		path := req.URL.Path
		requests <- path
		switch path {
		case "/v1/search":
			if got := req.URL.Query().Get("q"); got != "track:A & B artist:First" {
				return nil, errors.New("unexpected search query")
			}
			return response(http.StatusOK, `{"tracks":{"items":[`+track+`]}}`), nil
		case "/v1/artists/first":
			return response(http.StatusOK, `{"id":"first","name":"First","genres":["synthetic"]}`), nil
		case "/v1/artists/second":
			return response(http.StatusNotFound, "{}"), nil
		default:
			return nil, errors.New("unexpected path")
		}
	})
	limit(t, s.db)
	row := upload(t, s, alice.ID, historyimport.Privacy, privacyPlay)
	runOne(t, s)
	waiting := status(t, s, alice.ID, row.ID, StatusWaiting)
	if waiting.Position != 0 || !waiting.Total.Valid || waiting.Total.Int64 != 1 ||
		JobPauseReason(waiting) != historyimport.BudgetExceeded || waiting.RetryAtMS.Int64 <= time.Now().UnixMilli() ||
		waiting.RetryAtMS.Int64 > time.Now().Add(window).UnixMilli() {
		t.Fatalf("unexpected waiting state %+v", waiting)
	}
	verifyIdle(t, s)

	restarted := service(t, s.db, client, filepath.Dir(s.dir))
	must(t, restarted.recover(t.Context()))
	verifyIdle(t, restarted)
	raise(t, s.db)
	runOne(t, restarted)
	done := status(t, restarted, alice.ID, row.ID, StatusDone)
	if done.Position != 1 || done.RetryAtMS.Valid || JobPauseReason(done) != "" {
		t.Fatalf("unexpected finished state %+v", done)
	}
	var paths []string
	for len(requests) > 0 {
		paths = append(paths, <-requests)
	}
	want := []string{"/v1/search", "/v1/artists/first", "/v1/artists/second"}
	if !reflect.DeepEqual(paths, want) {
		t.Fatalf("Spotify requests = %v, want %v", paths, want)
	}
	stored, err := s.db.Read().GetTrackBySpotifyID(t.Context(), "returned")
	must(t, err)
	if stored.ISRC.String != "ABCDE2400001" || stored.DurationMS != 90_000 {
		t.Fatalf("stored release lost playback metadata: %+v", stored)
	}
}

func TestInterruptedClaimAndReauthorization(t *testing.T) {
	s, client, alice, _ := fixture(t, func(req *http.Request) (*http.Response, error) {
		if strings.HasPrefix(req.URL.Path, "/v1/artists/") {
			return response(http.StatusNotFound, "{}"), nil
		}
		if req.URL.Path != "/v1/tracks/requested" {
			return nil, errors.New("unexpected path")
		}
		if req.Header.Get("Authorization") == "Bearer synthetic" {
			return response(http.StatusUnauthorized, "{}"), nil
		}
		return response(http.StatusOK, strings.TrimSuffix(track, "}")+`,"linked_from":{"id":"requested"}}`), nil
	})
	file := `[{"ts":"2024-01-02T12:45:00Z","spotify_track_uri":"spotify:track:requested","master_metadata_track_name":"A & B","master_metadata_album_artist_name":"First","ms_played":40000}]`
	row := upload(t, s, alice.ID, historyimport.Extended, file)
	abandoned, err := s.claimNext(t.Context())
	must(t, err)
	if abandoned == nil {
		t.Fatal("could not simulate interrupted claim")
	}
	s.active[alice.ID].cancel()
	status(t, s, alice.ID, row.ID, StatusRunning)

	restarted := service(t, s.db, client, filepath.Dir(s.dir))
	must(t, restarted.recover(t.Context()))
	runOne(t, restarted)
	waiting := status(t, restarted, alice.ID, row.ID, StatusWaiting)
	if JobPauseReason(waiting) != historyimport.ReauthRequired || waiting.RetryAtMS.Valid {
		t.Fatalf("unexpected reauthorization state %+v", waiting)
	}
	verifyIdle(t, restarted)
	setCredentials(t, s.db, alice.ID, "new-synthetic")
	runOne(t, restarted)
	status(t, restarted, alice.ID, row.ID, StatusDone)
	stored, err := s.db.Read().GetTrackBySpotifyID(t.Context(), "returned")
	must(t, err)
	if stored.Name != "A & B" {
		t.Fatalf("unexpected relinked recording %+v", stored)
	}
}

func TestManualPauseCancelsInFlightLookup(t *testing.T) {
	started := make(chan struct{}, 1)
	s, _, alice, _ := fixture(t, func(req *http.Request) (*http.Response, error) {
		started <- struct{}{}
		<-req.Context().Done()
		return nil, req.Context().Err()
	})
	row := upload(t, s, alice.ID, historyimport.Privacy, privacyPlay)
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	stopped := make(chan error, 1)
	go func() { stopped <- s.Run(ctx) }()
	defer func() {
		cancel()
		must(t, <-stopped)
	}()
	select {
	case <-started:
	case <-ctx.Done():
		t.Fatal("worker never started the lookup")
	}
	paused, err := s.Pause(ctx, alice.ID, row.ID)
	must(t, err)
	if paused.Status != StatusPaused || paused.Position != 0 {
		t.Fatalf("unexpected paused job %+v", paused)
	}
	_, err = s.Cleanup(ctx, alice.ID, row.ID)
	must(t, err)
	status(t, s, alice.ID, row.ID, StatusRemoved)
}

func TestRateLimitDeadlineSurvivesManualPauseAndRetry(t *testing.T) {
	s, _, alice, _ := fixture(t, func(*http.Request) (*http.Response, error) {
		res := response(http.StatusTooManyRequests, "{}")
		res.Header.Set("Retry-After", "3600")
		return res, nil
	})
	row := upload(t, s, alice.ID, historyimport.Privacy, privacyPlay)
	runOne(t, s)
	waiting := status(t, s, alice.ID, row.ID, StatusWaiting)
	if JobPauseReason(waiting) != historyimport.RateLimited || waiting.RetryAtMS.Int64 < time.Now().Add(59*time.Minute).UnixMilli() {
		t.Fatalf("unexpected rate limit state %+v", waiting)
	}
	_, err := s.Pause(t.Context(), alice.ID, row.ID)
	must(t, err)
	retried, err := s.Retry(t.Context(), alice.ID, row.ID)
	must(t, err)
	if retried.Status != StatusWaiting || retried.RetryAtMS != waiting.RetryAtMS {
		t.Fatalf("retry changed the persisted rate limit deadline: %+v", retried)
	}
	verifyIdle(t, s)
}

func TestInvalidJSONRetiresUpload(t *testing.T) {
	s, _, alice, _ := fixture(t, nil)
	row := upload(t, s, alice.ID, historyimport.Privacy, "[")
	runOne(t, s)
	removed := status(t, s, alice.ID, row.ID, StatusRemoved)
	if got := JobFailureReason(removed); got != "invalid_upload" {
		t.Fatalf("failure reason = %q", got)
	}
	if _, err := s.Retry(t.Context(), alice.ID, row.ID); !errors.Is(err, ErrConflict) {
		t.Fatalf("retry of malformed data returned %v", err)
	}
	if _, err := os.Stat(filepath.Join(s.dir, row.UploadPath.String)); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("invalid upload remains on disk: %v", err)
	}
}

func TestCleanupMigratedImportWithoutAllFiles(t *testing.T) {
	s, _, owner, peer := fixture(t, nil)
	ctx := t.Context()
	name := historyimport.UploadPrefix + strings.Repeat("A", 26)
	dir := filepath.Join(s.dir, name)
	must(t, os.MkdirAll(dir, 0700))
	must(t, os.WriteFile(filepath.Join(dir, "01.json"), []byte("[]"), 0600))
	const legacy = `{"files":0,"legacy_migration":{"Resumable":false}}`
	var job storedb.ImportJob
	must(t, s.db.Write(ctx, func(tx *storage.Tx) error {
		var err error
		job, err = tx.CreateImportJob(ctx, storedb.CreateImportJobParams{
			UserID: owner.ID, Kind: string(historyimport.Privacy), Status: StatusPaused,
			UploadPath: sql.NullString{String: name, Valid: true}, Checkpoint: "{}", MetadataJSON: legacy,
		})
		return err
	}))
	if reason := JobFailureReason(job); reason != "missing_legacy_uploads" {
		t.Fatalf("failure reason = %q", reason)
	}
	if _, err := s.Retry(ctx, owner.ID, job.ID); !errors.Is(err, ErrConflict) {
		t.Fatalf("retry of incomplete export = %v", err)
	}
	if _, err := s.Cleanup(ctx, peer.ID, job.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("peer cleanup = %v", err)
	}
	cleared, err := s.Cleanup(ctx, owner.ID, job.ID)
	must(t, err)
	if cleared.Status != StatusRemoved || !strings.Contains(cleared.MetadataJSON, "legacy_migration") {
		t.Fatalf("cleared migration = %+v", cleared)
	}
	if _, err := os.Stat(dir); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("clearing import left its retained files: %v", err)
	}
	_, err = s.Cleanup(ctx, owner.ID, job.ID)
	must(t, err)
}

func TestBudgetPauseResumesOnceThePausedAllowanceHasRoom(t *testing.T) {
	hour := time.Date(2026, 12, 8, 10, 0, 0, 0, time.UTC)
	now := hour.Add(30 * time.Minute)
	// The daily window is 30 requests short of its 4,500 limit, inside its
	// resume room, but it never paused the job.
	records := func(daily, hourly, hourlyUsed int) spotify.BudgetRecords {
		return spotify.BudgetRecords{
			Limits: spotify.BudgetLimits{Daily: daily, Hourly: hourly},
			Hours:  []spotify.UsageHour{{Hour: hour.Add(-3 * time.Hour), Total: 4470 - hourlyUsed}, {Hour: hour, Total: hourlyUsed}},
			Recent: []spotify.RecentBucket{{Start: hour.Add(5 * time.Minute), Total: hourlyUsed}},
		}
	}
	for _, test := range []struct {
		name    string
		meta    string
		records spotify.BudgetRecords
		want    bool
	}{
		{name: "hourly still exhausted", meta: `{"budget_limit":4500,"budget_window":"hourly"}`, records: records(4500, 300, 300)},
		// Ten requests left the rolling hour, fewer than the resume room of 30.
		{name: "hourly partial expiry", meta: `{"budget_limit":4500,"budget_window":"hourly"}`, records: records(4500, 300, 290)},
		{name: "hourly resume room", meta: `{"budget_limit":4500,"budget_window":"hourly"}`, records: records(4500, 300, 270), want: true},
		// Raising only the hourly limit resumes the job although the daily
		// window, which did not pause it, is inside its resume room.
		{name: "hourly raised", meta: `{"budget_limit":4500,"budget_window":"hourly"}`, records: records(4500, 400, 300), want: true},
		{name: "daily raised for hourly pause", meta: `{"budget_limit":4500,"budget_window":"hourly"}`, records: records(9000, 300, 300)},
		// The daily limit was lowered below the daily usage after the pause.
		{name: "hourly raised daily exhausted", meta: `{"budget_limit":4500,"budget_window":"hourly"}`, records: records(4400, 400, 300)},
		// Pauses recorded without a window need room in both allowances.
		{name: "older daily pause", meta: `{"budget_limit":4500}`, records: records(4500, 300, 0)},
		{name: "older daily pause raised", meta: `{"budget_limit":4500}`, records: records(5000, 300, 0), want: true},
		{name: "older daily pause raised hourly exhausted", meta: `{"budget_limit":4500}`, records: records(5000, 300, 300)},
		{name: "daily raised", meta: `{"budget_limit":4500,"budget_window":"daily"}`, records: records(4800, 300, 100), want: true},
		{name: "hourly raised for daily pause", meta: `{"budget_limit":4500,"budget_window":"daily"}`, records: records(4500, 1000, 100)},
		{name: "older hourly pause raised", meta: `{"budget_limit":4500,"hourly_budget_limit":300}`, records: records(4500, 400, 300)},
		{name: "older pause with room", meta: `{"budget_limit":4500,"hourly_budget_limit":300}`, records: records(4800, 300, 100), want: true},
	} {
		var meta metadata
		must(t, json.Unmarshal([]byte(test.meta), &meta))
		if got := resumeAfterBudgetChange(meta, spotify.CalculateBudget(test.records, now)); got != test.want {
			t.Errorf("%s: resume = %v, want %v", test.name, got, test.want)
		}
	}
}
