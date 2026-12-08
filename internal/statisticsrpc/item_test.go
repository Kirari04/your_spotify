package statisticsrpc

import (
	"context"
	"database/sql"
	"net/http"
	"testing"
	"time"

	v1 "github.com/Kirari04/your_spotify/internal/gen/yourspotify/v1"
	"github.com/Kirari04/your_spotify/internal/spotify"
	"github.com/Kirari04/your_spotify/internal/storage"
	"github.com/Kirari04/your_spotify/internal/storage/storedb"
	"google.golang.org/protobuf/encoding/protojson"
)

type albumFixtureProvider struct {
	reads, lookups int
}

func (p *albumFixtureProvider) AlbumTracks(_ context.Context, owner, album string) ([]spotify.Track, error) {
	if owner != "spotify-owner" || album != "album" {
		panic("unexpected album provider scope")
	}
	p.reads++
	return []spotify.Track{
		{ID: "album-variant", Name: "Other Song - Remastered", DiscNumber: 1, TrackNumber: 1, Artists: []spotify.ArtistCredit{{ID: "artist"}}},
		{ID: "unplayed", Name: "Never played", DiscNumber: 2, TrackNumber: 1},
	}, nil
}

func (p *albumFixtureProvider) TrackISRC(_ context.Context, owner, track string) (string, error) {
	if owner != "spotify-owner" || track != "album-variant" {
		panic("unexpected ISRC provider scope")
	}
	p.lookups++
	return "US-TEST-0123456", nil
}

func TestAlbumTracklistLoadsForOwnerAndMatchesOtherReleases(t *testing.T) {
	provider := &albumFixtureProvider{}
	f := testFixture(t, WithAlbumProvider(provider))
	ctx := t.Context()
	check(t, f.db.Write(ctx, func(tx *storage.Tx) error {
		artist, err := tx.GetArtistBySpotifyID(ctx, "artist")
		if err != nil {
			return err
		}
		single, err := tx.UpsertAlbum(ctx, storedb.UpsertAlbumParams{SpotifyID: "single", Name: "Single"})
		if err != nil {
			return err
		}
		album := sql.NullInt64{Int64: single.ID, Valid: true}
		track, err := tx.UpsertTrack(ctx, storedb.UpsertTrackParams{
			SpotifyID: "single-track", Name: "Other Song", AlbumID: album,
			ISRC: sql.NullString{String: "USTEST0123456", Valid: true},
		})
		if err != nil {
			return err
		}
		if err := tx.ReplaceTrackArtists(ctx, track.ID, []int64{artist.ID}); err != nil {
			return err
		}
		_, err = tx.InsertListen(ctx, storage.ListenInput{
			UserID: f.owner, OriginalTrackID: track.ID, AlbumID: album, PlayedAt: time.Now(), DurationMS: 1000,
		})
		return err
	}))
	get := func(signed bool, tokens ...string) *v1.GetAlbumTracklistResponse {
		t.Helper()
		w := f.post(t, statsPath+"GetAlbumTracklist", `{"albumId":"album"}`, signed, tokens...)
		if w.Code != http.StatusOK {
			t.Fatalf("album tracklist: %d %s", w.Code, w.Body)
		}
		out := &v1.GetAlbumTracklistResponse{}
		check(t, protojson.Unmarshal(w.Body.Bytes(), out))
		return out
	}
	if list := get(false, shareKey); list.Complete || provider.reads != 0 || provider.lookups != 0 {
		t.Fatalf("share fetched provider metadata: %v", list)
	}
	for range 2 {
		list := get(true)
		if !list.Complete || len(list.Tracks) != 2 || list.Tracks[0].RecordingId != "single-track" ||
			list.Tracks[1].Name != "Never played" || list.Tracks[1].RecordingId != "" {
			t.Fatalf("full tracklist = %v", list)
		}
	}
	if provider.reads != 1 || provider.lookups != 1 {
		t.Fatalf("unsaved provider results: %d album fetches, %d track lookups", provider.reads, provider.lookups)
	}
	w := f.post(t, statsPath+"GetItem", `{"kind":"CATALOG_KIND_ALBUM","id":"album"}`, true)
	if w.Code != http.StatusOK {
		t.Fatalf("album detail: %d %s", w.Code, w.Body)
	}
	out := &v1.GetItemResponse{}
	check(t, protojson.Unmarshal(w.Body.Bytes(), out))
	if out.Rank.GetPosition() != 1 || len(out.Rank.Neighbors) != 2 || len(out.Elsewhere) != 1 ||
		!out.Elsewhere[0].OnlyElsewhere || out.Elsewhere[0].Album.Id != "single" ||
		out.Elsewhere[0].Track.Id != "single-track" {
		t.Fatalf("album detail = %v", out)
	}
}

func TestItemHistoryUsesOwnerAndStableCursor(t *testing.T) {
	f := testFixture(t)
	ctx := t.Context()
	check(t, f.db.Write(ctx, func(tx *storage.Tx) error {
		track, err := tx.GetTrackBySpotifyID(ctx, "shared")
		if err != nil {
			return err
		}
		at := time.Date(2024, 2, 1, 0, 0, 0, 0, time.UTC)
		for range 51 {
			if _, err := tx.InsertListen(ctx, storage.ListenInput{
				UserID: f.owner, OriginalTrackID: track.ID, PlayedAt: at, DurationMS: 1000,
			}); err != nil {
				return err
			}
		}
		return nil
	}))
	req := &v1.ListItemHistoryRequest{Kind: v1.CatalogKind_CATALOG_KIND_TRACK, Id: "shared"}
	request := func(signed bool, tokens ...string) *v1.ListItemHistoryResponse {
		t.Helper()
		payload, err := protojson.Marshal(req)
		check(t, err)
		w := f.post(t, statsPath+"ListItemHistory", string(payload), signed, tokens...)
		if w.Code != http.StatusOK {
			t.Fatalf("item history: %d %s", w.Code, w.Body)
		}
		out := &v1.ListItemHistoryResponse{}
		check(t, protojson.Unmarshal(w.Body.Bytes(), out))
		return out
	}
	first := request(true)
	if len(first.Listens) != 50 || first.Next == nil {
		t.Fatalf("first page = %v", first)
	}
	req.Before = first.Next
	second := request(true)
	if len(second.Listens) != 4 || second.Next != nil {
		t.Fatalf("second page = %v", second)
	}
	seen := make(map[string]bool)
	for _, row := range append(first.Listens, second.Listens...) {
		if seen[row.Id] || row.DurationMs == 17_000 || row.DurationMs == 90_000 {
			t.Fatalf("duplicate, removed, or foreign listen: %v", row)
		}
		seen[row.Id] = true
	}
	w := f.post(t, statsPath+"ListItemHistory", `{"kind":"CATALOG_KIND_TRACK","id":"shared"}`, true, shareKey)
	if w.Code != http.StatusUnauthorized {
		t.Fatalf("share was able to page item history: %d %s", w.Code, w.Body)
	}
}

func TestItemPatternUsesLocalTimeAndClipsComparison(t *testing.T) {
	f := testFixture(t)
	procedure := statsPath + "GetItemListeningPattern"
	body := `{"kind":"CATALOG_KIND_TRACK","id":"shared"}`
	get := func(body string, signedIn bool, tokens ...string) *v1.GetItemListeningPatternResponse {
		t.Helper()
		w := f.post(t, procedure, body, signedIn, tokens...)
		if w.Code != http.StatusOK {
			t.Fatalf("item listening pattern: %d %s", w.Code, w.Body)
		}
		out := &v1.GetItemListeningPatternResponse{}
		check(t, protojson.Unmarshal(w.Body.Bytes(), out))
		return out
	}
	if w := f.post(t, procedure, body, false); w.Code != http.StatusUnauthorized {
		t.Fatalf("anonymous listening pattern: %d %s", w.Code, w.Body)
	}
	out := get(body, false, shareKey)
	if len(out.Item.GetWeekdays()) != 7 || len(out.Item.GetHours()) != 24 {
		t.Fatalf("pattern does not contain all weekdays and hours: %v", out)
	}
	// The first play was Monday at 23:58 in New York. Tuesday's baseline
	// includes the other owner track and the blacklisted play, but not the
	// removed row, the peers' plays, or any rows past the item's last play.
	if out.Item.Weekdays[0].Listens != 1 || out.Item.Hours[23].DurationMs != 60000 ||
		out.Item.Weekdays[1].Listens != 2 || out.Item.Hours[0].DurationMs != 117000 ||
		out.Overall.Weekdays[1].Listens != 3 || out.Overall.Hours[0].DurationMs != 417000 {
		t.Fatalf("item and comparison distributions differ: %v", out)
	}
	out = get(`{"kind":"CATALOG_KIND_TRACK","id":"shared","period":{"start":"2024-01-02T05:02:00Z","end":"2024-01-02T05:05:00Z"}}`, true)
	if out.Item.Hours[0].Listens != 1 || out.Overall.Hours[0].Listens != 1 ||
		out.Overall.Hours[0].DurationMs != 72000 || out.Overall.Hours[23].Listens != 0 {
		t.Fatalf("item-relative comparison failed to honor period bounds: %v", out)
	}
	out = get(`{"kind":"CATALOG_KIND_TRACK","id":"shared","period":{"start":"2024-01-03T00:00:00Z"}}`, false, shareKey)
	if out.Item != nil || out.Overall != nil {
		t.Fatalf("known item with empty period returned data: %v", out)
	}
	w := f.post(t, procedure, `{"kind":"CATALOG_KIND_TRACK","id":"peer-only"}`, true, shareKey)
	if w.Code != http.StatusNotFound {
		t.Fatalf("shared pattern exposed a foreign item: %d %s", w.Code, w.Body)
	}
}

func TestItemPatternCombinesRepeatedWallClockHours(t *testing.T) {
	f := testFixture(t)
	ctx := t.Context()
	check(t, f.db.Write(ctx, func(tx *storage.Tx) error {
		track, err := tx.GetTrackBySpotifyID(ctx, "shared")
		if err != nil {
			return err
		}
		artist, err := tx.GetArtistBySpotifyID(ctx, "artist")
		if err != nil {
			return err
		}
		for _, hour := range []int{5, 6} {
			_, err := tx.InsertListen(ctx, storage.ListenInput{
				UserID: f.owner, OriginalTrackID: track.ID,
				ArtistIDs: []int64{artist.ID, artist.ID},
				PlayedAt:  time.Date(2024, 11, 3, hour, 15, 0, 0, time.UTC), DurationMS: 2000,
			})
			if err != nil {
				return err
			}
		}
		return nil
	}))
	w := f.post(t, statsPath+"GetItemListeningPattern",
		`{"kind":"CATALOG_KIND_ARTIST","id":"artist","period":{"start":"2024-11-03T00:00:00Z"}}`, true)
	if w.Code != http.StatusOK {
		t.Fatalf("artist listening pattern: %d %s", w.Code, w.Body)
	}
	out := &v1.GetItemListeningPatternResponse{}
	check(t, protojson.Unmarshal(w.Body.Bytes(), out))
	if out.Item.GetHours()[1].Listens != 2 || out.Item.Hours[1].DurationMs != 4000 ||
		out.Item.Weekdays[6].Listens != 2 || out.Overall.GetHours()[1].Listens != 2 {
		t.Fatalf("repeated local hour or duplicate credit miscounted: %v", out)
	}
}
