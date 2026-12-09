package spotifydb

import (
	"database/sql"
	"errors"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"github.com/Kirari04/your_spotify/internal/spotify"
	"github.com/Kirari04/your_spotify/internal/storage"
	"github.com/Kirari04/your_spotify/internal/storage/storedb"
)

func testStore(t *testing.T) (*storage.Store, *Store, string) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "spotify.sqlite")
	db, err := storage.Open(t.Context(), path)
	check(t, err)
	t.Cleanup(func() { _ = db.Close() })
	return db, New(db), path
}

func check(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func TestCredentialRevisionAndPollAccounts(t *testing.T) {
	db, store, _ := testStore(t)
	ctx := t.Context()
	at := time.Date(2026, 12, 8, 21, 17, 0, 789_000_000, time.FixedZone("east", 7200))
	var user storedb.User
	var grant storedb.PutSpotifyCredentialsParams
	check(t, db.Write(ctx, func(tx *storage.Tx) error {
		var err error
		user, err = tx.CreateUser(ctx, storedb.CreateUserParams{
			SpotifyID: "original", DisplayName: "Original account", Admin: true,
			ShareToken: optionalText("shared"), LastImport: optionalText("completed"),
			FirstListenedAtMS: optionalTime(at.Add(-time.Hour)),
		})
		if err != nil {
			return err
		}
		grant = storedb.PutSpotifyCredentialsParams{
			UserID: user.ID, AccessToken: optionalText("access"), RefreshToken: optionalText("old-refresh"),
			TokenType: "Bearer", ExpiresAtMS: optionalTime(at), AuthorizedAtMS: optionalTime(at.Add(-time.Minute)),
		}
		if _, err := tx.PutSpotifyCredentials(ctx, grant); err != nil {
			return err
		}
		for _, params := range []storedb.CreateUserParams{
			{SpotifyID: "flagged", SpotifyReauthRequired: true}, {SpotifyID: "refresh-only"}, {SpotifyID: "no-credentials"},
		} {
			account, err := tx.CreateUser(ctx, params)
			if err != nil {
				return err
			}
			if params.SpotifyID == "refresh-only" {
				_, err := tx.PutSpotifyCredentials(ctx, storedb.PutSpotifyCredentialsParams{
					UserID: account.ID, RefreshToken: optionalText("usable"), TokenType: "Bearer",
				})
				if err != nil {
					return err
				}
			}
		}
		return nil
	}))
	asLoaded, err := store.LoadCredentials(ctx, user.SpotifyID)
	check(t, err)
	if asLoaded.Revision != 1 || asLoaded.ExpiresAt != at.UTC() || asLoaded.ReauthRequired {
		t.Fatalf("unexpected credential state at revision %d with expiration %s", asLoaded.Revision, asLoaded.ExpiresAt)
	}

	// A browser login updates the revision even when Spotify returns the
	// same grant. Neither a stale refresh nor a stale invalid_grant can win.
	check(t, db.Write(ctx, func(tx *storage.Tx) error {
		_, err := tx.PutSpotifyCredentials(ctx, grant)
		return err
	}))
	rotated := spotify.Credentials{AccessToken: "rotated", RefreshToken: "new-refresh", ExpiresAt: at.Add(time.Hour)}
	revoke := spotify.Credentials{ReauthRequired: true}
	swap := func(id string, previous, next spotify.Credentials, want bool) {
		t.Helper()
		saved, err := store.CompareAndSwapCredentials(ctx, id, previous, next)
		check(t, err)
		if saved != want {
			t.Fatalf("CAS on %s at revision %d saved=%v, want %v", id, previous.Revision, saved, want)
		}
	}
	swap(user.SpotifyID, asLoaded, rotated, false)
	swap(user.SpotifyID, asLoaded, revoke, false)
	current, err := store.LoadCredentials(ctx, user.SpotifyID)
	check(t, err)
	swap(user.SpotifyID, current, rotated, true)
	current, err = store.LoadCredentials(ctx, user.SpotifyID)
	check(t, err)
	rotated.Revision = 3
	rotated.ExpiresAt = rotated.ExpiresAt.UTC()
	if current != rotated {
		t.Fatal("rotated credentials did not round-trip exactly")
	}
	swap(user.SpotifyID, current, spotify.Credentials{AccessToken: "access-only", ExpiresAt: at}, true)
	current, err = store.LoadCredentials(ctx, user.SpotifyID)
	check(t, err)
	if current.RefreshToken != rotated.RefreshToken {
		t.Fatal("refresh without a rotated refresh token lost the existing token")
	}

	accounts, err := store.ListPollAccounts(ctx)
	check(t, err)
	want := []spotify.PollAccount{{UserID: "original"}, {UserID: "refresh-only"}, {UserID: "no-credentials"}}
	if !reflect.DeepEqual(accounts, want) {
		t.Fatalf("poll accounts = %v, want %v", accounts, want)
	}
	swap(user.SpotifyID, current, revoke, true)
	swap(user.SpotifyID, current, rotated, false)
	empty, err := store.LoadCredentials(ctx, "no-credentials")
	check(t, err)
	if empty != (spotify.Credentials{}) {
		t.Fatal("an existing account without a credential row should load a missing grant")
	}
	swap("no-credentials", empty, revoke, true)
	accounts, err = store.ListPollAccounts(ctx)
	check(t, err)
	if !reflect.DeepEqual(accounts, []spotify.PollAccount{{UserID: "refresh-only"}}) {
		t.Fatalf("poll accounts after revocation = %v", accounts)
	}
	savedUser, err := db.Read().GetUser(ctx, user.ID)
	check(t, err)
	user.SpotifyReauthRequired = true
	if savedUser != user {
		t.Fatalf("credential updates changed other account fields: %+v", savedUser)
	}
	stored, err := db.Read().GetSpotifyCredentials(ctx, user.ID)
	check(t, err)
	if stored.Revision != 5 || stored.AccessToken.Valid || stored.RefreshToken.Valid ||
		stored.ExpiresAtMS.Valid || stored.AuthorizedAtMS != grant.AuthorizedAtMS {
		t.Fatalf("revoked credential state at revision %d did not preserve authorization time and clear tokens", stored.Revision)
	}
	if _, err := store.LoadCredentials(ctx, "unknown"); !errors.Is(err, spotify.ErrReauthRequired) {
		t.Fatalf("loading unknown account: %v", err)
	}
}

func TestRequestBudgetAndBlockPersistence(t *testing.T) {
	db, store, path := testStore(t)
	ctx := t.Context()
	now := time.Date(2032, 1, 7, 9, 0, 0, 0, time.FixedZone("half-hour", 9000))
	current := now.UTC().Truncate(time.Hour)
	from := current.Add(-24 * time.Hour)
	check(t, db.Write(ctx, func(tx *storage.Tx) error {
		return tx.PutInstanceSettings(ctx, storedb.PutInstanceSettingsParams{SpotifyDailyBudget: 3})
	}))
	block, err := store.LoadBlock(ctx)
	check(t, err)
	if block != (spotify.Block{}) {
		t.Fatalf("empty database block = %+v", block)
	}
	for _, event := range []spotify.RequestEvent{
		{SentAt: from.Add(-time.Millisecond), Source: spotify.SourceImport, Outcome: spotify.OutcomeOK},
		{SentAt: from.Add(time.Millisecond), Source: spotify.SourcePolling, Outcome: spotify.OutcomeOK},
		{SentAt: now, Source: spotify.SourceCatalog, Outcome: spotify.OutcomeOK},
		{SentAt: current.Add(time.Hour), Source: spotify.SourceISRC, Outcome: spotify.OutcomeOK},
	} {
		check(t, store.RecordRequest(ctx, event))
	}
	at := now.Add(123 * time.Millisecond)
	ban := spotify.Block{Kind: spotify.OutcomeBan, Until: at.Add(3 * time.Hour)}
	quota := spotify.Block{Kind: spotify.OutcomeQuota, Until: at.Add(time.Hour)}
	check(t, store.RecordRequest(ctx, spotify.RequestEvent{
		SentAt: at, Source: spotify.SourceISRC, Outcome: spotify.OutcomeBan, Endpoint: "/track/{id}",
		Limit: &spotify.LimitDetails{RetryAfter: "10800", Block: ban},
	}))
	check(t, store.RecordRequest(ctx, spotify.RequestEvent{
		SentAt: at.Add(time.Millisecond), Source: spotify.SourcePolling, Outcome: spotify.OutcomeQuota,
		Limit: &spotify.LimitDetails{Block: quota},
	}))
	check(t, store.RecordRequest(ctx, spotify.RequestEvent{
		SentAt: at.Add(2 * time.Millisecond), Source: spotify.SourceOther, Outcome: spotify.OutcomeRetried429, Endpoint: "/albums",
		Limit: &spotify.LimitDetails{RetryAfter: "2", Body: "rate limited", GaveUp: true},
	}))
	// The rate event cannot be inserted with this kind, even though its block
	// and usage writes would succeed on their own.
	err = store.RecordRequest(ctx, spotify.RequestEvent{
		SentAt: at, Source: spotify.SourceISRC, Outcome: spotify.OutcomeError,
		Limit: &spotify.LimitDetails{Block: spotify.Block{Kind: spotify.OutcomeBan, Until: ban.Until.Add(time.Hour)}},
	})
	if err == nil {
		t.Fatal("recording an invalid limit event succeeded")
	}
	check(t, db.Close())

	reopened, err := storage.Open(ctx, path)
	check(t, err)
	t.Cleanup(func() { check(t, reopened.Close()) })
	store = New(reopened)
	block, err = store.LoadBlock(ctx)
	check(t, err)
	ban.Until = ban.Until.UTC()
	if block != ban {
		t.Fatalf("restored block = %+v, want %+v", block, ban)
	}
	records, err := store.ReadBudget(ctx, now)
	check(t, err)
	want := spotify.BudgetRecords{
		Limits: spotify.BudgetLimits{Daily: 3, Hourly: spotify.DefaultHourlyBudget},
		Hours:  []spotify.UsageHour{{Hour: from, Total: 1}, {Hour: current, Total: 4, Background: 2}},
		// The failed write is rolled back with its counts. An attempt with a
		// later clock still counts toward the rolling hour.
		Recent: []spotify.RecentBucket{{Start: now.UTC(), Total: 4}, {Start: current.Add(time.Hour), Total: 1}},
	}
	if !reflect.DeepEqual(records, want) {
		t.Fatalf("budget = %+v, want %+v", records, want)
	}
	usage := spotify.CalculateBudget(records, now)
	if usage.Used != 5 || usage.HourlyUsed != 5 || !usage.Until.Equal(current.Add(25*time.Hour)) {
		t.Fatalf("rolling usage = %+v", usage)
	}
	events, err := reopened.Read().ListRecentSpotifyLimitEvents(ctx, 10)
	check(t, err)
	if len(events) != 3 || events[0].Kind != "retried" || events[0].GaveUp != 1 || events[0].UntilMS.Valid ||
		events[0].Endpoint != "/albums" || events[0].Body != "rate limited" || events[0].RetryAfter != optionalText("2") ||
		events[2].StartedAtMS != at.UnixMilli() || events[2].UntilMS != optionalTime(ban.Until) {
		t.Fatalf("persisted rate events = %+v", events)
	}
}

func TestIngestionPreservesPlaybackProvenanceAndVisibility(t *testing.T) {
	db, store, _ := testStore(t)
	ctx := t.Context()
	at := time.Date(1969, 12, 31, 23, 58, 0, 123_789_000, time.FixedZone("west", -3600))
	var user storedb.User
	check(t, db.Write(ctx, func(tx *storage.Tx) (err error) {
		user, err = tx.CreateUser(ctx, storedb.CreateUserParams{SpotifyID: "listener"})
		return err
	}))

	original := spotify.Track{ID: "root", Name: "Original", ISRC: "gb-abc-25-12345", DurationMS: 10000,
		Album: spotify.Album{ID: "root-album"}, Artists: []spotify.ArtistCredit{{ID: "root-artist"}}}
	guest := spotify.ArtistCredit{ID: "guest", Name: "Guest"}
	primary := spotify.ArtistCredit{ID: "primary", Name: "Primary"}
	edition := spotify.Track{ID: "edition", Name: "Edition", ISRC: "gb-abc 25-12345", DurationMS: 15000,
		Album: spotify.Album{ID: "edition-album", Name: "Edition album", Artists: []spotify.ArtistCredit{guest, primary},
			Images: []spotify.Image{{URL: "https://example.test/cover"}}},
		Artists: []spotify.ArtistCredit{primary, guest}}
	check(t, store.WithIngestion(ctx, func(tx spotify.IngestionTx) error {
		if _, err := tx.UpsertTrack(ctx, original); err != nil {
			return err
		}
		canonical, err := tx.UpsertTrack(ctx, edition)
		if err == nil && canonical != original.ID {
			t.Errorf("edition canonical ID = %q, want %q", canonical, original.ID)
		}
		return err
	}))
	canonical, err := db.Read().GetTrackBySpotifyID(ctx, original.ID)
	check(t, err)
	alias, err := db.Read().GetTrackBySpotifyID(ctx, edition.ID)
	check(t, err)
	if alias.MergedInto != catalogID(canonical.ID) || alias.ISRC != optionalText("GBABC2512345") {
		t.Fatalf("stored edition = %+v", alias)
	}
	album, err := db.Read().GetAlbumBySpotifyID(ctx, edition.Album.ID)
	check(t, err)
	albumArtists, err := db.Read().ListAlbumArtists(ctx, album.ID)
	check(t, err)
	trackArtists, err := db.Read().ListTrackArtists(ctx, alias.ID)
	check(t, err)
	if album.CoverURL != edition.Album.Images[0].URL || len(albumArtists) != 2 || albumArtists[0].SpotifyID != guest.ID ||
		albumArtists[1].SpotifyID != primary.ID || len(trackArtists) != 2 || trackArtists[0].SpotifyID != primary.ID ||
		trackArtists[1].SpotifyID != guest.ID {
		t.Fatalf("album = %+v, album credits = %+v, track credits = %+v", album, albumArtists, trackArtists)
	}
	check(t, db.Write(ctx, func(tx *storage.Tx) error {
		return tx.SetArtistBlacklisted(ctx, user.ID, trackArtists[0].ID, true)
	}))
	play := spotify.Listen{
		UserID: user.SpotifyID, TrackID: original.ID, OriginalTrackID: edition.ID, AlbumID: edition.Album.ID,
		PrimaryArtistID: primary.ID, ArtistIDs: []string{primary.ID, guest.ID}, DurationMS: 14999, PlayedAt: at,
	}
	check(t, store.WithIngestion(ctx, func(tx spotify.IngestionTx) error {
		return tx.InsertListen(ctx, play)
	}))
	storedAt := time.UnixMilli(at.UnixMilli())
	verifyDedup := func(after, before time.Time, want bool) {
		t.Helper()
		check(t, store.WithIngestion(ctx, func(tx spotify.IngestionTx) error {
			got, err := tx.HasListen(ctx, user.SpotifyID, []string{"unknown", edition.ID}, after, before)
			if err == nil && got != want {
				t.Errorf("HasListen(%s, %s) = %v, want %v", after, before, got, want)
			}
			return err
		}))
	}
	verifyDedup(storedAt.Add(-time.Nanosecond), storedAt.Add(time.Nanosecond), true)
	verifyDedup(storedAt, storedAt.Add(time.Second), false)
	verifyDedup(storedAt.Add(-time.Second), storedAt, false)
	listenID, err := db.Read().FindDuplicateListen(ctx, storedb.FindDuplicateListenParams{
		UserID: user.ID, TrackID: canonical.ID, FirstMS: at.UnixMilli(), LastMS: at.UnixMilli(),
	})
	check(t, err)
	listen, err := db.Read().GetListen(ctx, storedb.GetListenParams{ID: listenID, UserID: user.ID})
	check(t, err)
	credits, err := db.Read().ListListenArtists(ctx, []int64{listenID})
	check(t, err)
	if listen.OriginalTrackID != alias.ID || listen.AlbumID != catalogID(album.ID) || listen.PlayedAtMS != at.UnixMilli() ||
		listen.PrimaryArtistID != catalogID(trackArtists[0].ID) || listen.DurationMS != int64(play.DurationMS) ||
		!listen.ArtistBlacklisted || listen.Removed || len(credits) != 2 || credits[0].SpotifyID != primary.ID ||
		credits[1].SpotifyID != guest.ID {
		t.Fatalf("stored listen = %+v, credits = %+v", listen, credits)
	}
	check(t, db.Write(ctx, func(tx *storage.Tx) error {
		return tx.SetArtistBlacklisted(ctx, user.ID, trackArtists[0].ID, false)
	}))
	_, err = db.SetListensRemoved(ctx, user.ID, []int64{listenID}, true)
	check(t, err)
	verifyDedup(storedAt.Add(-time.Second), storedAt.Add(time.Second), true)

	// The first insert in the failed page updates the account timestamp.
	// The failed second insert must roll back that update and the catalog.
	err = store.WithIngestion(ctx, func(tx spotify.IngestionTx) error {
		edition.ID = "rolled-back"
		if _, err := tx.UpsertTrack(ctx, edition); err != nil {
			return err
		}
		play.OriginalTrackID = edition.ID
		play.PlayedAt = at.Add(-time.Hour)
		if err := tx.InsertListen(ctx, play); err != nil {
			return err
		}
		play.AlbumID = "missing-album"
		return tx.InsertListen(ctx, play)
	})
	if !errors.Is(err, sql.ErrNoRows) {
		t.Fatalf("failed ingestion error = %v", err)
	}
	if _, err := db.Read().GetTrackBySpotifyID(ctx, edition.ID); !errors.Is(err, sql.ErrNoRows) {
		t.Fatalf("rolled-back track lookup error = %v", err)
	}
	account, err := db.Read().GetUser(ctx, user.ID)
	check(t, err)
	if account.FirstListenedAtMS != optionalTime(at) {
		t.Fatalf("first listen timestamp = %v, want %v", account.FirstListenedAtMS, optionalTime(at))
	}
	counts, err := db.Read().CountUserListensByVisibility(ctx, user.ID)
	check(t, err)
	if len(counts) != 1 || counts[0].Count != 1 || !counts[0].Removed {
		t.Fatalf("listens after rollback = %+v", counts)
	}
}

func TestMissingCatalogAndEnrichedArtist(t *testing.T) {
	db, store, _ := testStore(t)
	ctx := t.Context()
	candidates := spotify.CatalogIDs{
		Tracks: []string{"track-present", "track-missing"}, Artists: []string{"artist-missing", "artist-present"},
	}
	missing, err := store.MissingCatalog(ctx, candidates)
	check(t, err)
	if !reflect.DeepEqual(missing, candidates) {
		t.Fatalf("empty database missing catalog = %+v, want %+v", missing, candidates)
	}

	credit := spotify.ArtistCredit{ID: "artist-present", Name: "Simplified artist"}
	enriched := spotify.Artist{
		ArtistCredit: spotify.ArtistCredit{ID: credit.ID, Name: "Enriched artist"},
		Images:       []spotify.Image{{URL: "https://example.test/artist", Width: 100, Height: 100}},
		Genres:       []string{"classical", "piano"},
		Popularity:   new(0),
		Followers:    &spotify.ArtistFollowers{Total: 7},
	}
	track := spotify.Track{ID: "track-present", ISRC: "GBA1B1912345", Album: spotify.Album{ID: "album"}, Artists: []spotify.ArtistCredit{credit}}
	check(t, store.WithIngestion(ctx, func(tx spotify.IngestionTx) error {
		if err := tx.UpsertArtist(ctx, enriched); err != nil {
			return err
		}
		_, err := tx.UpsertTrack(ctx, track)
		return err
	}))
	missing, err = store.MissingCatalog(ctx, candidates)
	check(t, err)
	want := spotify.CatalogIDs{Tracks: []string{"track-missing"}, Artists: []string{"artist-missing"}}
	if !reflect.DeepEqual(missing, want) {
		t.Fatalf("missing catalog = %+v, want %+v", missing, want)
	}
	row, err := db.Read().GetArtistBySpotifyID(ctx, credit.ID)
	check(t, err)
	const metadata = `{"images":[{"url":"https://example.test/artist","width":100,"height":100}],"genres":["classical","piano"],"popularity":0,"followers":{"total":7}}`
	if row.Name != enriched.Name || row.MetadataJSON != metadata {
		t.Fatalf("simplified track credits changed enriched artist = %+v", row)
	}
}

func TestPartialCatalogCanRecoverAndDefinitiveMissesStayCached(t *testing.T) {
	db, store, _ := testStore(t)
	ctx := t.Context()
	artist := spotify.ArtistCredit{ID: "artist", Name: "Simplified"}
	absentArtist := spotify.ArtistCredit{ID: "absent-artist", Name: "Simplified guest"}
	track := spotify.Track{ID: "track", Album: spotify.Album{ID: "album"}, Artists: []spotify.ArtistCredit{artist, absentArtist}}
	absentTrack := track
	absentTrack.ID = "absent-track"
	candidates := spotify.CatalogIDs{Tracks: []string{track.ID, absentTrack.ID}, Artists: []string{artist.ID, absentArtist.ID}}
	check(t, store.WithIngestion(ctx, func(tx spotify.IngestionTx) error {
		for _, track := range []spotify.Track{track, absentTrack} {
			if _, err := tx.UpsertTrack(ctx, track); err != nil {
				return err
			}
		}
		return nil
	}))
	missing, err := store.MissingCatalog(ctx, candidates)
	check(t, err)
	if !reflect.DeepEqual(missing, candidates) {
		t.Fatalf("partial catalog needs %+v, want %+v", missing, candidates)
	}

	track.ISRC = "GBA1B1912345"
	absentTrack.ISRCChecked = true
	check(t, store.WithIngestion(ctx, func(tx spotify.IngestionTx) error {
		if err := tx.UpsertArtist(ctx, spotify.Artist{ArtistCredit: artist, Genres: []string{"folk"}}); err != nil {
			return err
		}
		if err := tx.UpsertArtist(ctx, spotify.Artist{ArtistCredit: spotify.ArtistCredit{ID: absentArtist.ID}}); err != nil {
			return err
		}
		for _, track := range []spotify.Track{track, absentTrack} {
			if _, err := tx.UpsertTrack(ctx, track); err != nil {
				return err
			}
		}
		return nil
	}))

	// A later simplified page preserves the results of both lookups.
	track.ISRC = ""
	absentTrack.ISRCChecked = false
	check(t, store.WithIngestion(ctx, func(tx spotify.IngestionTx) error {
		for _, track := range []spotify.Track{track, absentTrack} {
			if _, err := tx.UpsertTrack(ctx, track); err != nil {
				return err
			}
		}
		return nil
	}))
	missing, err = store.MissingCatalog(ctx, candidates)
	check(t, err)
	if len(missing.Tracks) != 0 || len(missing.Artists) != 0 {
		t.Fatalf("completed catalog unexpectedly needs %+v", missing)
	}
	guest, err := db.Read().GetArtistBySpotifyID(ctx, absentArtist.ID)
	check(t, err)
	if guest.Name != absentArtist.Name {
		t.Fatalf("artist lookup miss replaced the simplified name with %q", guest.Name)
	}
	stored, err := db.Read().GetTrackBySpotifyID(ctx, absentTrack.ID)
	check(t, err)
	if stored.ISRC.Valid || stored.MetadataJSON != `{"disc_number":0,"explicit":false,"spotify_catalog_checked":true,"track_number":0}` {
		t.Fatalf("track lookup miss = %+v", stored)
	}
}

func TestProfileImageRoundTripsThroughPollAccounts(t *testing.T) {
	db, store, _ := testStore(t)
	ctx := t.Context()
	check(t, db.Write(ctx, func(tx *storage.Tx) error {
		_, err := tx.CreateUser(ctx, storedb.CreateUserParams{SpotifyID: "listener", DisplayName: "Renamed"})
		return err
	}))
	accounts, err := store.ListPollAccounts(ctx)
	check(t, err)
	if !reflect.DeepEqual(accounts, []spotify.PollAccount{{UserID: "listener"}}) {
		t.Fatalf("unread profile = %+v", accounts)
	}
	at := time.Date(2026, 12, 9, 8, 30, 0, 123_000_000, time.FixedZone("east", 7200))
	check(t, store.SaveProfileImage(ctx, "listener", "https://i.scdn.co/image/large", at))
	accounts, err = store.ListPollAccounts(ctx)
	check(t, err)
	want := []spotify.PollAccount{{UserID: "listener", ImageURL: "https://i.scdn.co/image/large", ProfileCheckedAt: at.UTC()}}
	if !reflect.DeepEqual(accounts, want) {
		t.Fatalf("saved profile = %+v, want %+v", accounts, want)
	}
	// A profile without a picture clears the stored one and keeps the display name.
	check(t, store.SaveProfileImage(ctx, "listener", "", at.Add(time.Hour)))
	user, err := db.Read().GetUserBySpotifyID(ctx, "listener")
	check(t, err)
	if user.SpotifyImageURL != "" || user.DisplayName != "Renamed" || user.SpotifyProfileCheckedAtMS.Int64 != at.Add(time.Hour).UnixMilli() {
		t.Fatalf("cleared profile = %+v", user)
	}
}
