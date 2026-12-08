package mongomigrate

import (
	"encoding/json"
	"errors"
	"math"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"
)

var (
	testOwner = bson.ObjectID{11: 1}
	testDate  = time.Date(2024, 10, 27, 1, 23, 45, 678000000, time.UTC)
)

func document(t *testing.T, id byte, fields bson.M) bson.Raw {
	t.Helper()
	fields["_id"] = bson.ObjectID{11: id}
	data, err := bson.Marshal(fields)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func decodeFixture[T Record](t *testing.T, collection Collection, fields bson.M) T {
	t.Helper()
	row, issues, err := Decode(collection, document(t, 10, fields))
	if err != nil || len(issues) != 0 {
		t.Fatalf("decode %s: issues %v, error %v", collection, issues, err)
	}
	return row.(T)
}

func listenFixture() bson.M {
	return bson.M{
		"owner": testOwner, "id": "recording", "albumId": "play-album",
		"primaryArtistId": "play-artist", "artistIds": bson.A{"play-artist", "guest"},
		"played_at": testDate, "durationMs": float64(180250),
	}
}

func TestDecodeListenVisibility(t *testing.T) {
	for _, tt := range []struct {
		name                                string
		value                               any
		present, artist, removed, ambiguous bool
		reasons                             []string
	}{
		{name: "absent"},
		{name: "upstream scalar", value: "artist", present: true, artist: true},
		{name: "upstream array", value: bson.A{"artist"}, present: true, artist: true},
		{name: "removed", value: bson.A{"listen"}, present: true, removed: true},
		{name: "both", value: bson.A{"listen", "artist"}, present: true, artist: true, removed: true},
		{name: "empty", value: bson.A{}, present: true, ambiguous: true},
		{name: "null", present: true, ambiguous: true},
		{name: "unknown flag", value: bson.A{"alien", "listen", "alien"}, present: true, removed: true, ambiguous: true,
			reasons: []string{"alien", "listen", "alien"}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			fields := listenFixture()
			if tt.present {
				fields["blacklistedBy"] = tt.value
			}
			raw := document(t, 10, fields)
			record, issues, err := Decode(Listens, raw)
			if err != nil {
				t.Fatal(err)
			}
			listen := record.(*Listen)
			if listen.OwnerID != SourceID(testOwner.Hex()) || listen.TrackID != "recording" ||
				listen.AlbumID != "play-album" || listen.PrimaryArtistID != "play-artist" ||
				!slices.Equal(listen.ArtistIDs, []string{"play-artist", "guest"}) ||
				listen.PlayedAt == nil || *listen.PlayedAt != testDate ||
				listen.DurationMS == nil || *listen.DurationMS != 180250 {
				t.Fatalf("unexpected playback facts: %+v", listen)
			}
			if listen.OverallHidden != tt.present || listen.ArtistBlacklisted != tt.artist || listen.Removed != tt.removed {
				t.Fatalf("unexpected visibility: hidden=%v artist=%v removed=%v",
					listen.OverallHidden, listen.ArtistBlacklisted, listen.Removed)
			}
			if slices.Contains(issues, AmbiguousVisibility) != tt.ambiguous {
				t.Fatalf("unexpected issues: %v", issues)
			}
			if tt.reasons != nil && !slices.Equal(listen.VisibilityReasons, tt.reasons) {
				t.Fatal("source visibility reasons or order differ")
			}
		})
	}
}

func TestDecodeIncompleteListenPreservesIt(t *testing.T) {
	row, issues, err := Decode(Listens, document(t, 17, bson.M{"id": "recording"}))
	if err != nil {
		t.Fatal(err)
	}
	listen := row.(*Listen)
	if listen.SourceID != "000000000000000000000011" || listen.OwnerID != "" ||
		listen.PlayedAt != nil || listen.DurationMS != nil {
		t.Fatalf("unexpected incomplete listen: %+v", listen)
	}
	if !slices.Equal(issues, []IssueCode{MissingListenOwner, MissingPlaybackFacts}) {
		t.Fatalf("unexpected issues: %v", issues)
	}
}

func TestDecodeUpstreamAccount(t *testing.T) {
	account := decodeFixture[*Account](t, Users, bson.M{
		"username": "Fixture", "admin": true, "spotifyId": "spotify-user",
		"accessToken": "synthetic-access", "refreshToken": "synthetic-refresh",
		"expiresIn": float64(1720000000000), "lastTimestamp": int64(1719999990000),
		"lastImport": "legacy-import", "publicToken": "synthetic-share",
		"firstListenedAt": testDate, "tracks": bson.A{bson.ObjectID{11: 8}},
		"settings": bson.M{
			"historyLine": false, "preferredStatsPeriod": "month", "nbElements": int32(18),
			"metricUsed": "duration", "darkMode": "dark", "timezone": "Europe/Helsinki",
			"dateFormat": "default", "blacklistedArtists": bson.A{"artist-1", "artist-2"},
		},
	})
	if account.MongoID() != "00000000000000000000000a" || account.Username != "Fixture" || !account.Admin ||
		account.SpotifyID == nil || *account.SpotifyID != "spotify-user" ||
		account.ExpiresAtMS != 1720000000000 || account.LastPollAtMS == nil || *account.LastPollAtMS != 1719999990000 ||
		account.SpotifyReauthRequired || account.SpotifyAuthDate != nil ||
		account.FirstListenedAt == nil || *account.FirstListenedAt != testDate {
		t.Fatal("account identity, role or timestamps differ")
	}
	if account.AccessToken == nil || *account.AccessToken != "synthetic-access" ||
		account.RefreshToken == nil || *account.RefreshToken != "synthetic-refresh" ||
		account.PublicToken == nil || *account.PublicToken != "synthetic-share" ||
		account.LastImport == nil || *account.LastImport != "legacy-import" {
		t.Fatal("credential or import state differs")
	}
	want := AccountSettings{
		PreferredStatsPeriod: "month", NBElements: 18, MetricUsed: "duration",
		DarkMode: "dark", Timezone: account.Settings.Timezone, DateFormat: "default",
		WeekStartsOn: 1, BlacklistedArtists: []string{"artist-1", "artist-2"},
	}
	if account.Settings.Timezone == nil || *account.Settings.Timezone != "Europe/Helsinki" ||
		!reflect.DeepEqual(account.Settings, want) {
		t.Fatalf("settings: got %+v, want %+v", account.Settings, want)
	}
	data, err := json.Marshal(account)
	if err != nil || strings.Contains(string(data), "synthetic-") {
		t.Fatal("JSON output contains credentials")
	}
}

func TestDecodeHanutaAccountAndPreferences(t *testing.T) {
	account := decodeFixture[*Account](t, Users, bson.M{
		"username": "Fixture", "spotifyId": "spotify-user", "accessToken": nil,
		"refreshToken": "", "spotifyAuthDate": testDate, "spotifyReauthRequired": true,
		"settings": bson.M{"weekStartsOn": int32(0), "timezone": nil},
	})
	if account.AccessToken != nil || account.RefreshToken == nil || *account.RefreshToken != "" ||
		!account.SpotifyReauthRequired || account.SpotifyAuthDate == nil || *account.SpotifyAuthDate != testDate ||
		account.Settings.WeekStartsOn != 0 || !account.Settings.HistoryLine ||
		account.Settings.Timezone != nil || account.LastPollAtMS != nil {
		t.Fatal("Hanuta account state differs")
	}
	old := decodeFixture[*Preferences](t, GlobalPreferences, bson.M{"allowRegistrations": false})
	if old.AllowRegistrations || !old.AllowAffinity || old.SpotifyDailyBudget != 4500 || old.SpotifyBlock != nil {
		t.Fatalf("upstream preferences: %+v", old)
	}
	current := decodeFixture[*Preferences](t, GlobalPreferences, bson.M{
		"allowRegistrations": false, "allowAffinity": false, "spotifyDailyBudget": int32(2750),
		"spotifyBlock": bson.M{"until": testDate, "kind": "quota"},
	})
	if current.AllowRegistrations || current.AllowAffinity || current.SpotifyDailyBudget != 2750 ||
		current.SpotifyBlock == nil || *current.SpotifyBlock != (SpotifyBlock{Until: testDate, Kind: "quota"}) {
		t.Fatalf("current preferences: %+v", current)
	}
}

func TestDecodeCatalog(t *testing.T) {
	artist := decodeFixture[*Artist](t, Artists, bson.M{
		"id": "spotify-artist", "name": "Artist", "external_urls": bson.M{"spotify": "https://example.test/artist"},
		"genres": bson.A{"genre"}, "images": bson.A{bson.M{"url": "https://example.test/artist.jpg", "width": 64, "height": nil}},
		"mbGenres": bson.A{"mbGenre"}, "mbGenresFetchedAt": testDate,
	})
	if artist.SpotifyID != "spotify-artist" || artist.ExternalURLs["spotify"] == "" ||
		len(artist.Images) != 1 || artist.Images[0].Width == nil || *artist.Images[0].Width != 64 ||
		artist.Images[0].Height != nil || !slices.Equal(artist.MBGenres, []string{"mbGenre"}) ||
		artist.MBGenresFetchedAt == nil || *artist.MBGenresFetchedAt != testDate {
		t.Fatalf("artist state differs: %+v", artist)
	}

	album := decodeFixture[*Album](t, Albums, bson.M{
		"id": "spotify-album", "artists": bson.A{"spotify-artist", "guest"},
		"album_type": "single", "release_date": "2023", "release_date_precision": "year",
		"copyrights": bson.A{bson.M{"text": "Fixture", "type": "C"}},
	})
	if album.AlbumType != "single" || album.ReleaseDate != "2023" || album.ReleaseDatePrecision != "year" ||
		!slices.Equal(album.ArtistIDs, []string{"spotify-artist", "guest"}) ||
		!slices.Equal(album.Copyrights, []Copyright{{Text: "Fixture", Type: "C"}}) {
		t.Fatalf("album state differs: %+v", album)
	}

	track := decodeFixture[*Track](t, Tracks, bson.M{
		"id": "spotify-track", "album": "spotify-album", "artists": bson.A{"spotify-artist"},
		"duration_ms": float64(180500), "isrc": "USABC1200001", "mergedInto": "canonical-track", "preview_url": nil,
	})
	if track.SpotifyID != "spotify-track" || track.AlbumID != "spotify-album" ||
		track.DurationMS == nil || *track.DurationMS != 180500 || track.PreviewURL != nil ||
		track.MergedInto == nil || *track.MergedInto != "canonical-track" ||
		track.ISRC == nil || *track.ISRC != "USABC1200001" {
		t.Fatalf("track state differs: %+v", track)
	}
}

func TestDecodeJobsAndSpotifyState(t *testing.T) {
	tracklist := decodeFixture[*AlbumTracklist](t, AlbumTracklists, bson.M{
		"albumId": "spotify-album", "fetchedAt": testDate,
		"entries": bson.A{bson.M{"id": "unlooked"}, bson.M{"id": "missing", "isrc": nil}, bson.M{"id": "found", "isrc": "USABC1200001"}},
	})
	if tracklist.FetchedAt != testDate || len(tracklist.Entries) != 3 ||
		tracklist.Entries[0].ISRCLookedUp || tracklist.Entries[0].ISRC != nil ||
		!tracklist.Entries[1].ISRCLookedUp || tracklist.Entries[1].ISRC != nil ||
		!tracklist.Entries[2].ISRCLookedUp || tracklist.Entries[2].ISRC == nil ||
		*tracklist.Entries[2].ISRC != "USABC1200001" {
		t.Fatalf("album tracklist: %+v", tracklist)
	}
	lookup := decodeFixture[*ISRCLookup](t, ISRCLookups, bson.M{
		"trackId": "missing-isrc", "isrc": nil, "fetchedAt": testDate,
	})
	if lookup.TrackID != "missing-isrc" || lookup.ISRC != nil || lookup.FetchedAt != testDate {
		t.Fatalf("ISRC lookup: %+v", lookup)
	}
	job := decodeFixture[*ISRCMergeJob](t, ISRCMergeJobs, bson.M{
		"startedBy": testOwner, "slowdownMs": 5062.5, "rateLimitedUntil": testDate,
		"budgetWait": true, "stoppedReason": "paused", "applying": true,
		"lastApply": bson.M{"at": testDate, "tracksMerged": 1, "listensRepointed": 8},
	})
	if job.Key != "job" || job.StartedBy != SourceID(testOwner.Hex()) || !job.Applying || !job.BudgetWait ||
		job.SlowdownMS == nil || *job.SlowdownMS != 5062.5 || job.StoppedReason == nil || *job.StoppedReason != "paused" ||
		job.RateLimitedUntil == nil || *job.RateLimitedUntil != testDate ||
		job.LastApply == nil || *job.LastApply != (MergeApply{At: testDate, TracksMerged: 1, ListensRepointed: 8}) {
		t.Fatalf("merge job: %+v", job)
	}
	usage := decodeFixture[*SpotifyUsage](t, SpotifyUsages, bson.M{
		"hour": testDate, "sources": bson.M{"import": int32(42)}, "outcomes": bson.M{"ok": float64(40)},
	})
	if usage.Hour != testDate || usage.Sources["import"] != 42 || usage.Outcomes["ok"] != 40 {
		t.Fatalf("usage: %+v", usage)
	}
	event := decodeFixture[*SpotifyLimitEvent](t, SpotifyLimitEvents, bson.M{
		"at": testDate, "lastAt": testDate, "kind": "quota", "source": "import", "endpoint": "/tracks",
		"until": testDate, "retryAfter": "600", "body": "synthetic response", "gaveUp": int32(1),
		"requests24h": bson.M{"import": float64(1500)}, "sinceBan": nil,
	})
	if event.At != testDate || event.LastAt != testDate || event.Count != 1 || event.GaveUp != 1 ||
		event.Kind != "quota" || event.Source != "import" || event.Requests24h["import"] != 1500 ||
		event.SinceBan != nil || event.Until == nil || *event.Until != testDate ||
		event.RetryAfter == nil || *event.RetryAfter != "600" || event.Body != "synthetic response" {
		t.Fatalf("limit event: %+v", event)
	}
}

func TestDecodeImportCheckpoints(t *testing.T) {
	for _, status := range []ImportStatus{ImportProgress, ImportFailure, ImportSuccess, ImportFailureRemoved, ImportWaiting, ImportPaused} {
		t.Run(string(status), func(t *testing.T) {
			importState := decodeFixture[*Import](t, Imports, bson.M{
				"user": testOwner, "type": "full-privacy", "status": status, "current": 3, "total": 20,
				"metadata":  bson.A{"/tmp/imports/second-by-name", "/tmp/imports/first-by-name"},
				"createdAt": testDate, "updatedAt": testDate, "rateLimitedUntil": testDate,
				"budgetWait": status == ImportWaiting, "lookups": bson.M{"done": 4, "total": 5}, "slowdownMs": 15187.5,
			})
			if importState.Kind != FullPrivacy || importState.Status != status ||
				importState.Current != 3 || importState.Total != 20 || importState.OwnerID != SourceID(testOwner.Hex()) ||
				!slices.Equal(importState.UploadPaths, []string{"/tmp/imports/second-by-name", "/tmp/imports/first-by-name"}) ||
				importState.CreatedAt == nil || *importState.CreatedAt != testDate ||
				importState.RateLimitedUntil == nil || *importState.RateLimitedUntil != testDate ||
				importState.SlowdownMS == nil || *importState.SlowdownMS != 15187.5 ||
				importState.Lookups == nil || *importState.Lookups != (LookupProgress{Done: 4, Total: 5}) ||
				importState.BudgetWait != (status == ImportWaiting) {
				t.Fatal("import state differs")
			}
			if importState.NeedsUploads() != (status != ImportSuccess && status != ImportFailureRemoved) {
				t.Fatal("incorrect upload requirement")
			}
		})
	}
}

func TestDecodeSlowdownShapes(t *testing.T) {
	nilFields := bson.M{"slowdownMs": nil}
	if row := decodeFixture[*ISRCMergeJob](t, ISRCMergeJobs, nilFields); row.SlowdownMS != nil {
		t.Fatal("null slowdown did not remain unset")
	}
	if row := decodeFixture[*ISRCMergeJob](t, ISRCMergeJobs, bson.M{}); row.SlowdownMS != nil {
		t.Fatal("absent slowdown did not remain unset")
	}
	if row := decodeFixture[*ISRCMergeJob](t, ISRCMergeJobs, bson.M{"slowdownMs": int32(0)}); row.SlowdownMS == nil || *row.SlowdownMS != 0 {
		t.Fatal("explicit integer zero did not survive")
	}
	for _, invalid := range []any{true, -1.5, math.NaN(), math.Inf(1), "private"} {
		for _, collection := range []Collection{Imports, ISRCMergeJobs} {
			_, _, err := Decode(collection, document(t, 11, bson.M{"slowdownMs": invalid}))
			var rowErr *RowError
			if !errors.As(err, &rowErr) || !strings.Contains(rowErr.Problem, "slowdownMs") ||
				strings.Contains(rowErr.Problem, "private") {
				t.Fatalf("invalid slowdown must produce a safe %s row error", collection)
			}
		}
	}
}

func TestDecodeReportsQuestionableSourceRows(t *testing.T) {
	record, issues, err := Decode(Users, document(t, 11, bson.M{
		"accessToken": "synthetic-token", "settings": bson.M{"weekStartsOn": 7},
	}))
	if err != nil || !slices.Equal(issues, []IssueCode{MissingSpotifyID, IncompleteSpotifyGrant, InvalidAccountSettings}) {
		t.Fatalf("account issues: %v, error: %v", issues, err)
	}
	if row := record.(*Account); row.Settings.WeekStartsOn != 7 || !nonempty(row.AccessToken) {
		t.Fatal("source account values were overwritten")
	}
	record, issues, err = Decode(Tracks, document(t, 12, bson.M{"album": "retained-album"}))
	if err != nil || !slices.Equal(issues, []IssueCode{MissingCatalogID}) {
		t.Fatalf("catalog issues: %v, error: %v", issues, err)
	}
	if row := record.(*Track); row.AlbumID != "retained-album" {
		t.Fatal("source album link was overwritten")
	}
	record, issues, err = Decode(Imports, document(t, 13, bson.M{
		"user": testOwner, "type": "privacy", "status": "waiting", "current": 3, "total": 2,
		"lookups": bson.M{"done": 4, "total": 3}, "metadata": bson.A{"/tmp/imports/retained"},
	}))
	if err != nil || !slices.Equal(issues, []IssueCode{InvalidImportProgress, InvalidLookupProgress}) {
		t.Fatalf("import issues: %v, error: %v", issues, err)
	}
	if row := record.(*Import); row.Current != 3 || row.Lookups.Done != 4 {
		t.Fatal("source checkpoints were overwritten")
	}
}

func TestUploadName(t *testing.T) {
	name, err := UploadName("/tmp/imports/e28752d2")
	if err != nil || name != "e28752d2" {
		t.Fatalf("valid legacy path: %q, %v", name, err)
	}
	for _, bad := range []string{
		"relative", "/tmp/imports", "/tmp/imports/", "/tmp/imports/.", "/tmp/imports/..",
		"/tmp/imports/../x", "/tmp/imports/path/name", `/tmp/imports/bad\name`, "/tmp/imports/\x00",
	} {
		if _, err := UploadName(bad); err == nil {
			t.Fatalf("invalid path accepted: %q", bad)
		}
	}
}

func TestDecodeMalformedDocumentRedactsValues(t *testing.T) {
	malformed := document(t, 6, bson.M{"expiresIn": "synthetic-private-value"})
	_, _, err := Decode(Users, malformed)
	var rowErr *RowError
	if !errors.As(err, &rowErr) || rowErr.SourceID != "000000000000000000000006" ||
		!strings.Contains(err.Error(), "expiresIn") || strings.Contains(err.Error(), "synthetic-private-value") {
		t.Fatal("expected a safe row error for expiresIn")
	}
	malformed = document(t, 7, bson.M{"owner": "wrong-id-type"})
	if _, _, err := Decode(Listens, malformed); !errors.As(err, &rowErr) {
		t.Fatal("non-ObjectID owner should fail closed")
	}
	malformed = document(t, 8, bson.M{"sources": bson.M{"synthetic-private-key": "synthetic-private-value"}})
	if _, _, err := Decode(SpotifyUsages, malformed); !errors.As(err, &rowErr) ||
		!strings.Contains(rowErr.Problem, "sources") || strings.Contains(rowErr.Problem, "synthetic-private") {
		t.Fatal("expected a safe row error for a malformed map entry")
	}
}
