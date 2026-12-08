package mongomigrate

import (
	"context"
	"errors"
	"maps"
	"slices"
	"strings"
	"testing"

	"go.mongodb.org/mongo-driver/v2/bson"
)

type fixtureSource struct {
	info         SourceInfo
	rows         map[Collection][]bson.Raw
	streams      []Collection
	changeOnRead bool
	beforeStream func(Collection)
}

func (s *fixtureSource) Inspect(context.Context) (SourceInfo, error) {
	out := s.info
	out.CollectionUUIDs = maps.Clone(s.info.CollectionUUIDs)
	out.Counts = make(map[Collection]int64)
	for _, collection := range collectionOrder {
		if _, ok := out.CollectionUUIDs[collection]; ok {
			out.Counts[collection] = int64(len(s.rows[collection]))
		}
	}
	if s.changeOnRead && len(s.streams) != 0 {
		out.CollectionUUIDs[Listens] = "changed"
	}
	return out, nil
}

func (s *fixtureSource) Stream(_ context.Context, collection Collection, batchSize int32, visit func(bson.Raw) error) error {
	if batchSize <= 0 {
		return errors.New("batch size must be bounded")
	}
	s.streams = append(s.streams, collection)
	if s.beforeStream != nil {
		s.beforeStream(collection)
	}
	for _, raw := range s.rows[collection] {
		if err := visit(raw); err != nil {
			return err
		}
	}
	return nil
}

var errTestInterrupted = errors.New("interrupted after SQLite commit")

type fixtureSink struct {
	source         SourceInfo
	rows           map[Collection]map[SourceID]Record
	batches        []int
	failAfter      int
	finished       bool
	alterReadback  func(Record) Record
	beforeReadback func()
}

func (s *fixtureSink) Begin(_ context.Context, source SourceInfo, contractVersion int) error {
	if contractVersion != ContractVersion {
		return errors.New("contract changed")
	}
	if s.rows != nil && (source.Database != s.source.Database ||
		!maps.Equal(source.CollectionUUIDs, s.source.CollectionUUIDs) ||
		!maps.Equal(source.Counts, s.source.Counts)) {
		return errors.New("different source")
	}
	if s.rows == nil {
		s.rows = make(map[Collection]map[SourceID]Record)
	}
	s.source = source
	s.finished = false
	return nil
}

func (s *fixtureSink) WriteBatch(_ context.Context, batch Batch) error {
	s.batches = append(s.batches, len(batch.Records))
	if s.rows[batch.Collection] == nil {
		s.rows[batch.Collection] = make(map[SourceID]Record)
	}
	for _, record := range batch.Records {
		s.rows[batch.Collection][record.MongoID()] = record
	}
	if len(s.batches) == s.failAfter {
		return errTestInterrupted
	}
	return nil
}

func (s *fixtureSink) Readback(context.Context) (Validation, error) {
	if s.beforeReadback != nil {
		s.beforeReadback()
	}
	v := NewValidator()
	for collection, rows := range s.rows {
		for _, id := range slices.Sorted(maps.Keys(rows)) {
			row := rows[id]
			if s.alterReadback != nil {
				row = s.alterReadback(row)
			}
			if row != nil {
				if err := v.Add(collection, row); err != nil {
					return Validation{}, err
				}
			}
		}
	}
	return v.Validation(), nil
}

func (s *fixtureSink) Finish(context.Context) error {
	s.finished = true
	return nil
}

func migrationFixture(t *testing.T) *fixtureSource {
	removed := listenFixture()
	removed["blacklistedBy"] = bson.A{"artist", "listen"}
	removed["played_at"] = testDate.Add(-1000000)
	artist := listenFixture()
	artist["blacklistedBy"] = bson.A{"artist"}
	orphan := listenFixture()
	orphan["owner"] = bson.ObjectID{11: 99}
	orphan["blacklistedBy"] = nil
	return &fixtureSource{
		info: SourceInfo{
			Database: "fixture", Edition: Hanuta,
			CollectionUUIDs: map[Collection]string{Users: "users", Listens: "infos"},
		},
		rows: map[Collection][]bson.Raw{
			Users: {
				document(t, 1, bson.M{"username": "Synthetic", "spotifyId": "s1"}),
				document(t, 2, bson.M{"username": "Synthetic", "spotifyId": "s2"}),
			},
			Listens: {
				document(t, 3, listenFixture()),
				document(t, 4, listenFixture()), // same playback facts, distinct source identity
				document(t, 5, removed),
				document(t, 6, artist),
				document(t, 7, orphan),
			},
		},
	}
}

func TestRunReplaysAfterUnknownCommitOutcome(t *testing.T) {
	source := migrationFixture(t)
	sink := &fixtureSink{failAfter: 2}
	report, err := Run(t.Context(), source, sink, Options{BatchRows: 2})
	if !errors.Is(err, errTestInterrupted) || report.Validated || sink.finished {
		t.Fatalf("interrupted migration: validated=%v, finished=%v, err=%v", report.Validated, sink.finished, err)
	}
	if got := len(sink.rows[Listens]); got != 2 {
		t.Fatalf("committed listen rows: got %d, want 2", got)
	}

	sink.batches = nil
	sink.failAfter = 0
	source.streams = nil
	report, err = Run(t.Context(), source, sink, Options{BatchRows: 3})
	if err != nil || !report.Validated || !sink.finished {
		t.Fatalf("resumed migration: validated=%v, finished=%v, err=%v", report.Validated, sink.finished, err)
	}
	if !slices.Equal(source.streams, []Collection{Users, Listens}) ||
		!slices.Equal(sink.batches, []int{2, 3, 2}) ||
		report.Expected.Counts[Users] != 2 || report.Expected.Counts[Listens] != 5 {
		t.Fatalf("streamed collections %v, batches %v, counts %v", source.streams, sink.batches, report.Expected.Counts)
	}
	owner := SourceID(testOwner.Hex())
	want := OwnerTotals{
		Plays: 4, OverallVisiblePlays: 2, DetailVisiblePlays: 3, ArtistBlacklisted: 2, Removed: 1,
		OverallDurationMS: 360500, DatedPlays: 4, FirstPlayMS: testDate.UnixMilli() - 1, LastPlayMS: testDate.UnixMilli(),
	}
	if totals := report.Expected.ListensByOwner[owner]; totals != want {
		t.Fatalf("owner totals: got %+v, want %+v", totals, want)
	}
	if got, ok := report.Expected.ListensByOwner["000000000000000000000002"]; !ok || got != (OwnerTotals{}) {
		t.Fatalf("expected empty owner totals, got %+v", got)
	}
	orphan := report.Expected.ListensByOwner["000000000000000000000063"]
	if orphan.Plays != 1 || orphan.DetailVisiblePlays != 1 || orphan.OverallVisiblePlays != 0 {
		t.Fatalf("orphan listen should remain available for review: %+v", orphan)
	}
	flag := report.Issues[AmbiguousVisibility]
	if flag.Count != 1 || !slices.Equal(flag.Examples, []Issue{{Collection: Listens, SourceID: "000000000000000000000007"}}) {
		t.Fatalf("ambiguous visibility report: %+v", flag)
	}
	if got := report.Issues[UnknownListenOwner].Count; got != 1 {
		t.Fatalf("unresolved owners: got %d listens, want 1", got)
	}
}

func TestRunRejectsReadbackMismatches(t *testing.T) {
	for _, tt := range []struct {
		name, problem string
		alter         func(Record) Record
	}{
		{
			name: "missing listen", problem: "expected 5 rows, found 4",
			alter: func(Record) Record { return nil },
		},
		{
			name: "changed visibility", problem: "listen totals differ",
			alter: func(record Record) Record {
				row := *record.(*Listen)
				row.Removed = true
				return &row
			},
		},
		{
			name: "canonical metadata copied over playback facts", problem: "recorded playback facts or visibility differ",
			alter: func(record Record) Record {
				row := *record.(*Listen)
				row.AlbumID = "canonical-album"
				return &row
			},
		},
		{
			name: "lost unknown visibility reason", problem: "recorded playback facts or visibility differ",
			alter: func(record Record) Record {
				row := *record.(*Listen)
				row.VisibilityReasons = nil
				return &row
			},
		},
	} {
		t.Run(tt.name, func(t *testing.T) {
			source := migrationFixture(t)
			hidden := listenFixture()
			hidden["blacklistedBy"] = bson.A{"legacy-reason"}
			source.rows[Listens][0] = document(t, 3, hidden)
			sink := &fixtureSink{
				alterReadback: func(record Record) Record {
					if record.MongoID() == "000000000000000000000003" {
						return tt.alter(record)
					}
					return record
				},
			}
			report, err := Run(t.Context(), source, sink, Options{})
			if err == nil || !strings.Contains(err.Error(), tt.problem) || report.Validated || sink.finished {
				t.Fatalf("validation must fail: validated=%v, finished=%v, err=%v", report.Validated, sink.finished, err)
			}
		})
	}
}

func TestRunRejectsSourceCountDrift(t *testing.T) {
	for _, when := range []string{"before streaming", "during readback"} {
		t.Run(when, func(t *testing.T) {
			source := migrationFixture(t)
			source.info.CollectionUUIDs[SpotifyUsages] = "spotifyusages"
			source.rows[SpotifyUsages] = []bson.Raw{document(t, 8, bson.M{"hour": testDate})}
			expire := func() { source.rows[SpotifyUsages] = nil }
			sink := &fixtureSink{}
			detail := "initially 1, streamed 0"
			if when == "before streaming" {
				source.beforeStream = func(collection Collection) {
					if collection == SpotifyUsages {
						expire()
					}
				}
			} else {
				sink.beforeReadback = expire
				detail = "initially 1, now 0"
			}
			report, err := Run(t.Context(), source, sink, Options{})
			if err == nil || !strings.Contains(err.Error(), "source count changed for spotifyusages: "+detail) ||
				report.Validated || sink.finished {
				t.Fatalf("changed source: validated=%v, finished=%v, err=%v", report.Validated, sink.finished, err)
			}
			if _, err := Run(t.Context(), source, sink, Options{}); err == nil || !strings.Contains(err.Error(), "different source") {
				t.Fatalf("replay after source expiry: err=%v", err)
			}
		})
	}
}

func TestRunRejectsSourceChanges(t *testing.T) {
	source := migrationFixture(t)
	source.changeOnRead = true
	sink := &fixtureSink{}
	report, err := Run(t.Context(), source, sink, Options{})
	if err == nil || !strings.Contains(err.Error(), "source collection identities") || report.Validated || sink.finished {
		t.Fatalf("changed source: validated=%v, finished=%v, err=%v", report.Validated, sink.finished, err)
	}
	source.changeOnRead = false
	source.info.CollectionUUIDs[Listens] = "another source"
	if _, err := Run(t.Context(), source, sink, Options{}); err == nil || !strings.Contains(err.Error(), "different source") {
		t.Fatalf("replay from another source: err=%v", err)
	}
}

func TestRunRejectsUnorderedSource(t *testing.T) {
	source := migrationFixture(t)
	slices.Reverse(source.rows[Listens])
	sink := &fixtureSink{}
	_, err := Run(t.Context(), source, sink, Options{})
	var rowErr *RowError
	if !errors.As(err, &rowErr) || rowErr.Collection != Listens || sink.finished {
		t.Fatalf("unordered source: finished=%v, err=%v", sink.finished, err)
	}
}

func TestRunBoundsBatchBytes(t *testing.T) {
	source := migrationFixture(t)
	payload := strings.Repeat("x", maxBatchBytes*2/3)
	source.rows[Artists] = []bson.Raw{
		document(t, 9, bson.M{"id": "a", "name": payload}),
		document(t, 10, bson.M{"id": "b", "name": payload}),
	}
	source.info.CollectionUUIDs[Artists] = "artists"
	sink := &fixtureSink{}
	if _, err := Run(t.Context(), source, sink, Options{}); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(sink.batches, []int{2, 1, 1, 5}) {
		t.Fatalf("batches: got %v, want two individual artist batches", sink.batches)
	}
}

func TestRunReportsEveryIssueWithBoundedExamples(t *testing.T) {
	source := migrationFixture(t)
	source.rows[Listens] = nil
	for i := range maxIssueExamples + 3 {
		source.rows[Listens] = append(source.rows[Listens],
			document(t, byte(i+10), bson.M{"owner": testOwner, "id": "incomplete"}))
	}
	var observed []Issue
	opts := Options{OnIssue: func(code IssueCode, issue Issue) error {
		if code != MissingPlaybackFacts {
			t.Fatalf("unexpected issue code %q", code)
		}
		observed = append(observed, issue)
		return nil
	}}
	report, err := Run(t.Context(), source, &fixtureSink{}, opts)
	if err != nil {
		t.Fatal(err)
	}
	summary := report.Issues[MissingPlaybackFacts]
	if len(observed) != maxIssueExamples+3 || summary.Count != int64(len(observed)) ||
		!slices.Equal(summary.Examples, observed[:maxIssueExamples]) {
		t.Fatalf("unexpected issue counts: reported=%d total=%d examples=%d",
			len(observed), summary.Count, len(summary.Examples))
	}
}

func TestDetectEdition(t *testing.T) {
	upstream := "1708973485302-add_language_to_user.js"
	fork := "1795287113610-normalize_isrcs.js"
	core := map[Collection]string{Users: "users", Listens: "infos"}
	for _, tt := range []struct {
		name, marker string
		collections  map[Collection]string
		want         Edition
	}{
		{"upstream 1.20.0", upstream, core, Upstream120},
		{"Hanuta f75b0d3", fork, core, Hanuta},
		{"1.20.2", fork, map[Collection]string{SpotifyUsages: "spotifyusages"}, Hanuta},
		{"Hanuta collections without marker", "", map[Collection]string{ISRCLookups: "isrclookups"}, Hanuta},
		{"shared schema without marker", "", core, Shared},
		{"wrong database", "", nil, ""},
		{"unknown migration", "new.js", core, ""},
	} {
		t.Run(tt.name, func(t *testing.T) {
			got, err := detectEdition(tt.collections, tt.marker)
			if got != tt.want || (err != nil) != (tt.want == "") {
				t.Fatalf("edition: got %q with error %v, want %q", got, err, tt.want)
			}
		})
	}
}
