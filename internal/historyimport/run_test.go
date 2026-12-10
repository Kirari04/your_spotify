package historyimport

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"slices"
	"strings"
	"testing"
	"testing/fstest"
	"time"
)

func TestScanArrayBoundsOneEntryRatherThanTheWholeFile(t *testing.T) {
	field := strings.Repeat("x", 1<<20)
	entries := make([]io.Reader, 0, 43)
	entries = append(entries, strings.NewReader(`["`))
	for i := range 21 {
		if i > 0 {
			entries = append(entries, strings.NewReader(`","`))
		}
		entries = append(entries, strings.NewReader(field))
	}
	entries = append(entries, strings.NewReader(`"]`))
	rows := 0
	err := scanArray(t.Context(), io.MultiReader(entries...), func(value string) error {
		rows++
		if value != field {
			t.Fatal("decoded value differs from input")
		}
		return nil
	})
	if err != nil || rows != 21 {
		t.Fatalf("scan large file = %d rows, %v", rows, err)
	}
	bigEntry := strings.NewReader(`["` + strings.Repeat("x", 20<<20) + `"]`)
	if err := scanArray(t.Context(), bigEntry, func(string) error {
		t.Fatal("decoded an oversized entry")
		return nil
	}); !errors.Is(err, ErrInvalidImport) {
		t.Fatalf("scan large entry = %v", err)
	}
}

type memoryListen struct {
	StoredListen
	track   Track
	removed bool
}

type memoryStore struct {
	progress    Checkpoint
	commits     []Batch
	listens     []memoryListen
	canonical   map[string]string
	resolutions map[Lookup]Resolution
	plan        *Plan
	state       PlanningState
	queries     []PlanningQuery
	failCommit  func(Batch, bool) error
}

func (s *memoryStore) Checkpoint(_ context.Context, _ Job) (Checkpoint, error) {
	return s.progress, nil
}

func (s *memoryStore) Commit(_ context.Context, job Job, batch Batch) error {
	if s.progress != batch.Before {
		return errors.New("stale checkpoint")
	}
	if s.failCommit != nil {
		if err := s.failCommit(batch, false); err != nil {
			return err
		}
	}
	for _, move := range batch.Moves {
		for i, l := range s.listens {
			if l.ID == move.ID && l.PlayedAtMS == move.FromMS {
				s.listens[i].PlayedAtMS = move.ToMS
			}
		}
	}
	for _, candidate := range batch.Candidates {
		id := candidate.Track.ID
		if canonical, ok := s.canonical[id]; ok {
			id = canonical
		}
		duplicate := slices.ContainsFunc(s.listens, func(existing memoryListen) bool {
			return candidate.Duplicates(existing.StoredListen, id, job.Format)
		})
		if !duplicate {
			l := StoredListen{fmt.Sprint(len(s.listens) + 1), id, candidate.PlayedAtMS}
			s.listens = append(s.listens, memoryListen{StoredListen: l, track: candidate.Track})
		}
	}
	s.progress = batch.After
	s.commits = append(s.commits, batch)
	if s.failCommit != nil {
		return s.failCommit(batch, true)
	}
	return nil
}

func (s *memoryStore) ReadPlanningState(_ context.Context, _ Job, query PlanningQuery) (PlanningState, error) {
	s.queries = append(s.queries, query)
	return s.state, nil
}

func (s *memoryStore) LoadPlan(_ context.Context, _ Job) (*Plan, error) { return s.plan, nil }

func (s *memoryStore) SavePlan(_ context.Context, _ Job, plan Plan) (Plan, error) {
	if s.plan == nil {
		s.plan = &plan
	}
	return *s.plan, nil
}

func (s *memoryStore) LoadResolution(_ context.Context, _ Job, key Lookup) (Resolution, bool, error) {
	result, ok := s.resolutions[key]
	return result, ok, nil
}

func (s *memoryStore) SaveResolution(_ context.Context, _ Job, key Lookup, result Resolution) error {
	if s.resolutions == nil {
		s.resolutions = make(map[Lookup]Resolution)
	}
	if !s.resolutions[key].Prepared {
		s.resolutions[key] = result
	}
	return nil
}

type fakeSpotify struct {
	tracks       map[Lookup]*Track
	calls        []Lookup
	preparations []string
	onResolve    func(Lookup) error
	onPrepare    func(Track) error
}

func (s *fakeSpotify) Resolve(_ context.Context, _ Job, key Lookup) (*Track, error) {
	s.calls = append(s.calls, key)
	if s.onResolve != nil {
		if err := s.onResolve(key); err != nil {
			return nil, err
		}
	}
	return s.tracks[key], nil
}

func (s *fakeSpotify) Prepare(_ context.Context, _ Job, track Track) error {
	s.preparations = append(s.preparations, track.ID)
	if s.onPrepare != nil {
		return s.onPrepare(track)
	}
	return nil
}

func track(id string) *Track {
	return &Track{ID: id, AlbumID: id + "-album", ArtistIDs: []string{"lead", "guest"}, DurationMS: 183_725}
}

func files(first, second string) fstest.MapFS {
	return fstest.MapFS{"first": {Data: []byte(first)}, "second": {Data: []byte(second)}}
}

func TestPrivacyRatePauseAndResume(t *testing.T) {
	uploads := files(`[
		{"endTime":"2024-01-03 04:00","artistName":"Björk","trackName":"Skipped","msPlayed":29999.9},
		{"endTime":"2024-01-03 04:20","artistName":"Björk","trackName":"Début (live)","msPlayed":30000}
	]`, `[
		{"endTime":"2024-01-03 04:21","artistName":"Björk","trackName":"Début (live)","msPlayed":40000},
		{"endTime":"2024-01-03 04:23","artistName":"Björk","trackName":"Début (live)","msPlayed":40000},
		{"endTime":"2024-01-03 04:22","artistName":"Æra [UK]","trackName":"Miss","msPlayed":50000}
	]`)
	// The supplied file order and the exact boundary control the winner.
	job := Job{ID: "test", UserID: "user", Format: Privacy}
	var store memoryStore
	store.canonical = map[string]string{"release": "canonical"}
	store.listens = []memoryListen{{
		StoredListen: StoredListen{"removed", "canonical", at("2024-01-03T04:23:59Z")},
		removed:      true,
	}}
	search := Lookup{Title: "Debut (live)", Artist: "Bjork"}
	fallback := Lookup{Title: "Debut ", Artist: "Bjork"}
	miss := Lookup{Title: "Miss", Artist: "AEra [UK]"}
	missFallback := Lookup{Title: "Miss", Artist: "AEra "}
	until := time.Unix(100, 0).UTC()
	spotify := fakeSpotify{
		tracks: map[Lookup]*Track{fallback: track("release")},
		onResolve: func(key Lookup) error {
			if key == miss {
				return &Pause{Reason: RateLimited, Until: until}
			}
			return nil
		},
	}
	engine := Engine{Sink: &store, Cache: &store, Resolver: &spotify, BatchSize: 10}
	err := engine.Run(t.Context(), job, uploads, []string{"first", "second"})
	pause, ok := errors.AsType[*Pause](err)
	if !ok || pause.Reason != RateLimited || !pause.Until.Equal(until) {
		t.Fatalf("got %v, want rate pause until %v", err, until)
	}
	if got, want := store.progress, (Checkpoint{Validated: true, TotalRows: 5, NextRow: 4}); got != want {
		t.Fatalf("checkpoint = %+v, want %+v", got, want)
	}
	if len(store.listens) != 3 || !store.listens[0].removed {
		t.Fatalf("expected removed listen and two exact-boundary plays, got %+v", store.listens)
	}
	for i, minute := range []string{"20", "21"} {
		l := store.listens[i+1]
		if l.TrackID != "canonical" || l.PlayedAtMS != at("2024-01-03T04:"+minute+":00Z") ||
			l.track.DurationMS != 183_725 || l.track.AlbumID != "release-album" ||
			!slices.Equal(l.track.ArtistIDs, []string{"lead", "guest"}) {
			t.Fatalf("listen lost release facts: %+v", l)
		}
	}
	spotify.onResolve = nil
	if err := engine.Run(t.Context(), job, uploads, []string{"first", "second"}); err != nil {
		t.Fatal(err)
	}
	if !store.progress.Done || store.progress.NextRow != 5 {
		t.Fatalf("wrong completion checkpoint: %+v", store.progress)
	}
	if want := []Lookup{search, fallback, miss, miss, missFallback}; !slices.Equal(spotify.calls, want) {
		t.Fatalf("calls = %v, want %v", spotify.calls, want)
	}
	if want := []string{"release"}; !slices.Equal(spotify.preparations, want) {
		t.Fatalf("preparations = %v, want %v", spotify.preparations, want)
	}
}

func extendedFixture(ts, id string, ms int) string {
	return fmt.Sprintf(`{"ts":%q,"spotify_track_uri":"spotify:track:%s","master_metadata_track_name":null,"master_metadata_album_artist_name":null,"ms_played":%d,"reason_end":"trackdone"}`, ts, id, ms)
}

func TestExtendedPlanningBudgetAndMoveResume(t *testing.T) {
	uploads := files("["+strings.Join([]string{
		extendedFixture("2024-01-03T00:00:00Z", "other-release", 80_000),
		extendedFixture("2024-01-03T01:00:00Z", "another", 80_000),
		extendedFixture("2024-01-03T02:00:00Z", "short", 29_999),
		`{"ts":"2024-01-03T02:01:00Z","spotify_track_uri":null,"master_metadata_track_name":null,"master_metadata_album_artist_name":null,"ms_played":90000}`,
	}, ",")+"]", "["+extendedFixture("2024-01-06T04:00:00+02:00", "far", 30_000)+"]")
	job := Job{ID: "test", UserID: "user", Format: Extended}
	original := StoredListen{"old", "canonical", at("2024-01-03T00:06:00Z")}
	store := memoryStore{
		listens: []memoryListen{{StoredListen: original, removed: true}},
		state: PlanningState{
			Listens: []StoredListen{original},
			Tracks:  map[string]StoredTrack{"canonical": {ISRC: "ZZABC1234567"}},
		},
	}
	first, second, far := Lookup{ID: "other-release"}, Lookup{ID: "another"}, Lookup{ID: "far"}
	rel := track("relinked")
	rel.ISRC = "ZZABC1234567"
	allowance := 1
	spotify := fakeSpotify{
		tracks: map[Lookup]*Track{first: rel, second: track("another"), far: track("far")},
		onResolve: func(Lookup) error {
			if allowance == 0 {
				return &Pause{Reason: BudgetExceeded}
			}
			allowance--
			return nil
		},
	}
	engine := Engine{Sink: &store, Planner: &store, Cache: &store, Resolver: &spotify, BatchSize: 1}
	for attempt := 0; attempt < 2; attempt++ {
		err := engine.Run(t.Context(), job, uploads, []string{"first", "second"})
		if p, ok := errors.AsType[*Pause](err); !ok || p.Reason != BudgetExceeded {
			t.Fatalf("attempt %d: want budget pause, got %v", attempt, err)
		}
		if attempt == 0 && (store.plan != nil || len(store.commits) != 0 || store.listens[0].StoredListen != original) {
			t.Fatalf("partial planning changed storage: %+v", store)
		}
		allowance++
	}
	if store.progress != (Checkpoint{Validated: true, TotalRows: 5, NextMove: 1, NextRow: 4}) {
		t.Fatalf("checkpoint should retain the move and first accepted candidate: %+v", store.progress)
	}
	if ranges := store.commits[0].SourceRanges; len(ranges) != 2 || ranges[0].FirstMS >= ranges[1].LastMS {
		t.Fatalf("extended validation did not retain both file ranges: %+v", ranges)
	}
	if store.listens[0].PlayedAtMS != at("2024-01-03T00:00:00Z") || !store.listens[0].removed {
		t.Fatalf("move should preserve visibility: %+v", store.listens[0])
	}
	// The retained plan has every remaining selected row and is reused
	// without rereading uploads or matching against the changed database.
	if err := engine.Run(t.Context(), job, nil, nil); err != nil {
		t.Fatal(err)
	}
	if !store.progress.Done || len(store.queries) != 2 || len(store.listens) != 3 {
		t.Fatalf("unexpected resumed result: %+v", store)
	}
	if store.listens[2].PlayedAtMS != at("2024-01-06T02:00:00Z") ||
		store.listens[2].track.DurationMS != 183_725 {
		t.Fatalf("wrong live play facts: %+v", store.listens[2])
	}
	if want := []Lookup{first, second, second, far, far}; !slices.Equal(spotify.calls, want) {
		t.Fatalf("calls = %v, want %v", spotify.calls, want)
	}
	if want := []string{"another", "far"}; !slices.Equal(spotify.preparations, want) {
		t.Fatalf("preparations = %v, want %v", spotify.preparations, want)
	}
}

func TestCommitFailureAndLostAcknowledgment(t *testing.T) {
	job := Job{ID: "test", Format: Privacy}
	uploads := files(`[
		{"endTime":"2024-01-03 04:20","artistName":"Fake","trackName":"A","msPlayed":30000},
		{"endTime":"2024-01-03 04:30","artistName":"Fake","trackName":"A","msPlayed":30000}
	]`, "")
	for _, committed := range []bool{false, true} {
		t.Run(fmt.Sprint("committed=", committed), func(t *testing.T) {
			failure := errors.New("commit failed")
			var store memoryStore
			store.failCommit = func(batch Batch, after bool) error {
				if after == committed && len(batch.Candidates) > 0 {
					return failure
				}
				return nil
			}
			spotify := fakeSpotify{tracks: map[Lookup]*Track{{Title: "A", Artist: "Fake"}: track("a")}}
			engine := Engine{Sink: &store, Cache: &store, Resolver: &spotify, BatchSize: 1}
			if err := engine.Run(t.Context(), job, uploads, []string{"first"}); !errors.Is(err, failure) {
				t.Fatalf("got %v, want commit failure", err)
			}
			want := 0
			if committed {
				want = 1
			}
			if len(store.listens) != want || store.progress.NextRow != int64(want) {
				t.Fatalf("listen and checkpoint disagree: %+v", store)
			}
			store.failCommit = nil
			if err := engine.Run(t.Context(), job, uploads, []string{"first"}); err != nil {
				t.Fatal(err)
			}
			if len(store.listens) != 2 || !store.progress.Done || len(spotify.calls) != 1 || len(spotify.preparations) != 1 {
				t.Fatalf("retry repeated or lost work: %+v, %+v", store, spotify)
			}
		})
	}
}

func TestPauseRetainsDeadlineWhenPrefixCommitFails(t *testing.T) {
	job := Job{ID: "test", Format: Privacy}
	uploads := files(`[
		{"endTime":"2024-01-03 04:20","artistName":"Fake","trackName":"A","msPlayed":30000},
		{"endTime":"2024-01-03 04:30","artistName":"Fake","trackName":"B","msPlayed":30000}
	]`, "")
	retryAt := time.Date(2024, 1, 4, 0, 0, 0, 0, time.UTC)
	pause := &Pause{Reason: RateLimited, Until: retryAt}
	failure := errors.New("prefix commit failed")
	store := memoryStore{failCommit: func(batch Batch, after bool) error {
		if !after && len(batch.Candidates) != 0 {
			return failure
		}
		return nil
	}}
	spotify := fakeSpotify{
		tracks: map[Lookup]*Track{{Title: "A", Artist: "Fake"}: track("a")},
		onResolve: func(key Lookup) error {
			if key.Title == "B" {
				return pause
			}
			return nil
		},
	}
	engine := Engine{Sink: &store, Cache: &store, Resolver: &spotify}
	err := engine.Run(t.Context(), job, uploads, []string{"first"})
	if got, ok := errors.AsType[*Pause](err); !ok || got.Reason != RateLimited || !got.Until.Equal(retryAt) || !errors.Is(err, failure) {
		t.Fatalf("expected the pause deadline and the prefix write error, got %v", err)
	}
	if store.progress != (Checkpoint{Validated: true, TotalRows: 2}) || len(store.listens) != 0 {
		t.Fatalf("failed prefix commit advanced progress: %+v", store.progress)
	}
}

func TestReauthorizationAndCancellationInMetadata(t *testing.T) {
	job := Job{ID: "test", Format: Privacy}
	uploads := files(`[{"endTime":"2024-01-03 04:20","artistName":"Fake","trackName":"A","msPlayed":30000}]`, "")
	for _, cancel := range []bool{false, true} {
		t.Run(fmt.Sprint("cancel=", cancel), func(t *testing.T) {
			ctx, stop := context.WithCancel(t.Context())
			defer stop()
			var store memoryStore
			spotify := fakeSpotify{
				tracks: map[Lookup]*Track{{Title: "A", Artist: "Fake"}: track("a")},
				onPrepare: func(Track) error {
					if cancel {
						stop()
						return nil
					}
					return &Pause{Reason: ReauthRequired}
				},
			}
			engine := Engine{Sink: &store, Cache: &store, Resolver: &spotify}
			err := engine.Run(ctx, job, uploads, []string{"first"})
			if cancel && !errors.Is(err, context.Canceled) {
				t.Fatalf("got %v, want cancellation", err)
			}
			if !cancel {
				if p, ok := errors.AsType[*Pause](err); !ok || p.Reason != ReauthRequired {
					t.Fatalf("got %v, want reauthorization pause", err)
				}
			}
			if store.progress.NextRow != 0 || len(store.listens) != 0 {
				t.Fatalf("interrupted candidate was committed: %+v", store)
			}
			spotify.onPrepare = nil
			if err := engine.Run(t.Context(), job, uploads, []string{"first"}); err != nil {
				t.Fatal(err)
			}
			if len(spotify.calls) != 1 || len(store.listens) != 1 || !store.progress.Done {
				t.Fatalf("retry after interruption failed: %+v, %+v", spotify, store)
			}
		})
	}
}

func TestMixedExportsImportMusicAndSkipOtherMedia(t *testing.T) {
	for _, test := range []struct {
		format Format
		rows   string
		total  int64
		lookup Lookup
	}{
		{
			Privacy,
			`[
				{"endTime":"2024-01-03 04:20","podcastName":"Show","episodeName":"Episode","msPlayed":40000},
				{"endTime":"2024-01-03 04:21","artistName":"Artist","trackName":"Song","msPlayed":40000}
			]`,
			2, Lookup{Title: "Song", Artist: "Artist"},
		},
		{
			Extended,
			`[
				{"ts":"2024-01-03T04:20:00Z","spotify_episode_uri":"spotify:episode:b","ms_played":40000},
				{"ts":"2024-01-03T04:21:00Z","spotify_track_uri":"spotify:track:a","ms_played":40000},
				{"ts":"2024-01-03T04:22:00Z","spotify_track_uri":null,"audiobook_chapter_title":"Chapter","ms_played":40000},
				{"ts":"2024-01-03T04:23:00Z","spotify_track_uri":"spotify:episode:c","ms_played":40000}
			]`,
			4, Lookup{ID: "a"},
		},
	} {
		t.Run(string(test.format), func(t *testing.T) {
			var store memoryStore
			spotify := fakeSpotify{tracks: map[Lookup]*Track{test.lookup: track("a")}}
			engine := Engine{Sink: &store, Planner: &store, Cache: &store, Resolver: &spotify}
			if err := engine.Run(t.Context(), Job{Format: test.format}, files(test.rows, "[]"), []string{"first", "second"}); err != nil {
				t.Fatal(err)
			}
			if want := (Checkpoint{Validated: true, TotalRows: test.total, NextRow: test.total, Done: true}); store.progress != want {
				t.Fatalf("checkpoint = %+v, want %+v", store.progress, want)
			}
			if !slices.Equal(spotify.calls, []Lookup{test.lookup}) || len(store.listens) != 1 ||
				store.listens[0].PlayedAtMS != at("2024-01-03T04:21:00Z") {
				t.Fatalf("lookups = %v, listens = %+v", spotify.calls, store.listens)
			}
		})
	}
}

func TestInvalidInputNeverStartsIngestion(t *testing.T) {
	for _, test := range []struct {
		format Format
		first  string
		bad    string
	}{
		{Privacy, `[{"endTime":"2024-01-03 04:20","artistName":"Fake","trackName":"A","msPlayed":30000}]`, `[] [1]`},
		{Privacy, `[]`, `[{"endTime":"2024-01-03 04:20","artistName":"Fake","msPlayed":30000}]`},
		{Privacy, `[]`, `[{"endTime":"2024-01-03 04:20","podcastName":"Show"}]`},
		{Privacy, `[]`, `[{"endTime":"2024-01-03 04:20","podcastName":" ","msPlayed":30000}]`},
		{Extended, "[" + extendedFixture("2024-01-03T00:00:00Z", "a", 30_000) + "]", "[null]"},
		{Extended, `[]`, `[{"ts":"2024-01-03T00:00:00Z","spotify_track_uri":null,"ms_played":100}]`},
		{Extended, `[]`, `[{"ts":"2024-01-03T00:00:00Z","spotify_track_uri":"spotify:track:","ms_played":30000}]`},
		{Extended, `[]`, `[{"ts":"2024-01-03T00:00:00Z","spotify_episode_uri":"spotify:episode:b"}]`},
		{Extended, `[]`, `[{"ts":"2024-01-03T00:00:00Z","episode_name":" ","ms_played":30000}]`},
	} {
		var store memoryStore
		var spotify fakeSpotify
		engine := Engine{Sink: &store, Planner: &store, Cache: &store, Resolver: &spotify}
		err := engine.Run(t.Context(), Job{Format: test.format}, files(test.first, test.bad), []string{"first", "second"})
		if !errors.Is(err, ErrInvalidImport) || !strings.Contains(err.Error(), "second") || len(spotify.calls) != 0 || len(store.commits) != 0 {
			t.Fatalf("bad upload progressed for %s: %v, %+v, %+v", test.format, err, spotify, store)
		}
	}
}

func TestMissingUploadIsPermanent(t *testing.T) {
	var store memoryStore
	var spotify fakeSpotify
	engine := Engine{Sink: &store, Cache: &store, Resolver: &spotify}
	err := engine.Run(t.Context(), Job{Format: Privacy}, fstest.MapFS{}, []string{"missing"})
	if !errors.Is(err, ErrInvalidImport) || !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("expected permanent missing upload, got %v", err)
	}
	if len(store.commits) != 0 || len(spotify.calls) != 0 {
		t.Fatalf("missing upload progressed: %+v, %+v", store, spotify)
	}
}

func TestExtendedStopsOfflineAndUsesExportOrder(t *testing.T) {
	offline := `{"ts":"2022-06-06T17:03:58Z","spotify_track_uri":"spotify:track:source","master_metadata_track_name":null,"master_metadata_album_artist_name":null,"ms_played":180220,"offline":true,"offline_timestamp":1654345312029}`
	later := extendedFixture("2024-01-03T00:00:00Z", "later", 30_000)
	uploads := files("["+offline+"]", "["+later+"]")
	offlineKey, laterKey := Lookup{ID: "source"}, Lookup{ID: "later"}
	store := memoryStore{}
	spotify := fakeSpotify{tracks: map[Lookup]*Track{offlineKey: track("relinked"), laterKey: track("later")}}
	engine := Engine{Sink: &store, Planner: &store, Cache: &store, Resolver: &spotify}
	if err := engine.Run(t.Context(), Job{Format: Extended}, uploads, []string{"second", "first"}); err != nil {
		t.Fatal(err)
	}
	if len(store.listens) != 2 || store.listens[0].TrackID != "later" ||
		store.listens[1].TrackID != "relinked" || store.listens[1].PlayedAtMS != at("2022-06-04T12:24:52.249Z") {
		t.Fatalf("wrong upload order or offline timestamp: %+v", store.listens)
	}
	wantTimes := []int64{
		at("2022-06-04T12:24:52.249Z"),
		at("2022-06-06T17:03:58Z"),
		at("2024-01-03T00:00:00Z"),
	}
	if len(store.queries) != 1 || !slices.Equal(store.queries[0].ExportTimes, wantTimes) {
		t.Fatalf("query does not protect all exact export timestamps: %+v", store.queries)
	}
}

func TestDuplicateIDsAndWindows(t *testing.T) {
	c := Candidate{Track: Track{ID: "relinked"}, RequestedID: "export-id", PlayedAtMS: 100_000}
	for _, id := range []string{"canonical", "export-id", "relinked"} {
		for _, format := range []Format{Privacy, Extended} {
			window := DuplicateWindow(format).Milliseconds()
			if !c.Duplicates(StoredListen{TrackID: id, PlayedAtMS: 100_000 - window + 1}, "canonical", format) {
				t.Fatalf("did not match %s %s listen just inside cutoff", format, id)
			}
			if c.Duplicates(StoredListen{TrackID: id, PlayedAtMS: 100_000 + window}, "canonical", format) {
				t.Fatalf("matched %s %s listen on cutoff", format, id)
			}
		}
	}
	if c.Duplicates(StoredListen{TrackID: "different", PlayedAtMS: 100_000}, "canonical", Extended) {
		t.Fatal("matched a listen of a different track")
	}
}
