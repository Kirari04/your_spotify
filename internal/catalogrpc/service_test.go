package catalogrpc

import (
	"context"
	"database/sql"
	"fmt"
	"log/slog"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"connectrpc.com/connect/v2"
	"github.com/Kirari04/your_spotify/internal/gen/yourspotify/v1"
	"github.com/Kirari04/your_spotify/internal/storage"
	"github.com/Kirari04/your_spotify/internal/storage/storedb"
)

type fixture struct {
	db                         *storage.Store
	owner, other               storedb.User
	headliner, guest, outsider storedb.Artist
	release                    storedb.Album
	track, alias               storedb.Track
	ownListen, removedListen   int64
	guestListen, otherListen   int64
}

func setup(t *testing.T) fixture {
	t.Helper()
	ctx := t.Context()
	db := must(t, call(storage.Open(ctx, filepath.Join(t.TempDir(), "catalog.db"))))
	t.Cleanup(func() { _ = db.Close() })
	f := fixture{db: db}
	err := db.Write(ctx, func(tx *storage.Tx) error {
		f.owner = must(t, call(tx.CreateUser(ctx, storedb.CreateUserParams{SpotifyID: "owner"})))
		f.other = must(t, call(tx.CreateUser(ctx, storedb.CreateUserParams{SpotifyID: "other"})))
		f.headliner = must(t, call(tx.UpsertArtist(ctx, storedb.UpsertArtistParams{
			SpotifyID: "headliner", Name: "Midnight",
			MetadataJSON: `{"images":[{"url":"https://example.test/artist"}]}`,
		})))
		f.guest = must(t, call(tx.UpsertArtist(ctx, storedb.UpsertArtistParams{SpotifyID: "guest", Name: "Midnight Guest"})))
		f.outsider = must(t, call(tx.UpsertArtist(ctx, storedb.UpsertArtistParams{SpotifyID: "outsider", Name: "Midnight Outsider"})))
		f.release = must(t, call(tx.UpsertAlbum(ctx, storedb.UpsertAlbumParams{
			SpotifyID: "release", Name: "Midnight Album", CoverURL: "https://example.test/album",
		})))
		f.track = must(t, call(tx.UpsertTrack(ctx, storedb.UpsertTrackParams{
			SpotifyID: "song", Name: `Midnight "Owl"`, AlbumID: asNull(f.release.ID),
		})))
		f.alias = must(t, call(tx.UpsertTrack(ctx, storedb.UpsertTrackParams{
			SpotifyID: "alias", Name: "Midnight Alias", AlbumID: asNull(f.release.ID),
		})))
		mustOK(t, tx.ReplaceTrackArtists(ctx, f.track.ID, []int64{f.headliner.ID, f.guest.ID}))
		mustOK(t, tx.ReplaceAlbumArtists(ctx, f.release.ID, []int64{f.headliner.ID}))
		f.ownListen = must(t, call(tx.InsertListen(ctx, f.listen(f.owner.ID, f.headliner.ID, f.alias.ID, false))))
		f.removedListen = must(t, call(tx.InsertListen(ctx, f.listen(f.owner.ID, f.headliner.ID, f.track.ID, true))))
		f.guestListen = must(t, call(tx.InsertListen(ctx, f.listen(f.owner.ID, f.guest.ID, f.track.ID, false))))
		f.otherListen = must(t, call(tx.InsertListen(ctx, f.listen(f.other.ID, f.headliner.ID, f.track.ID, false))))
		mustOK(t, tx.MergeTracks(ctx, f.alias.ID, f.track.ID))
		otherAlbum := must(t, call(tx.UpsertAlbum(ctx, storedb.UpsertAlbumParams{SpotifyID: "other-album", Name: "Midnight Other Album"})))
		otherTrack := must(t, call(tx.UpsertTrack(ctx, storedb.UpsertTrackParams{SpotifyID: "other-track", Name: "Midnight Other Track"})))
		other := f.listen(f.other.ID, f.outsider.ID, otherTrack.ID, false)
		other.AlbumID = asNull(otherAlbum.ID)
		other.ArtistIDs = []int64{f.outsider.ID}
		must(t, call(tx.InsertListen(ctx, other)))
		// Metadata from a removed-only play is also out of scope.
		other.UserID, other.Removed = f.owner.ID, true
		must(t, call(tx.InsertListen(ctx, other)))
		return nil
	})
	mustOK(t, err)
	return f
}

// Capture multiple return values so test setup can compose them with testing.T.
type result[T any] struct {
	value T
	err   error
}

func call[T any](value T, err error) result[T] { return result[T]{value, err} }
func must[T any](t *testing.T, r result[T]) T {
	t.Helper()
	mustOK(t, r.err)
	return r.value
}

func mustOK(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func asNull(id int64) sql.NullInt64 { return sql.NullInt64{Int64: id, Valid: true} }

func (f fixture) listen(ownerID, artistID, trackID int64, removed bool) storage.ListenInput {
	return storage.ListenInput{
		UserID: ownerID, OriginalTrackID: trackID, AlbumID: asNull(f.release.ID),
		PrimaryArtistID: asNull(artistID), ArtistIDs: []int64{f.headliner.ID, f.guest.ID},
		PlayedAt: time.UnixMilli(1000), Removed: removed,
	}
}

func (f fixture) service(owner int64) *Service {
	return New(f.db, func(context.Context) (int64, error) {
		if owner == 0 {
			return 0, connect.NewError(connect.CodeUnauthenticated, "sign in")
		}
		return owner, nil
	}, slog.Default())
}

func ids(entries []*yourspotifyv1.CatalogEntry) []string {
	var out []string
	for _, entry := range entries {
		out = append(out, entry.Id)
	}
	return out
}

func TestSearchUsesVisibleOwnedPlays(t *testing.T) {
	f, ctx := setup(t), t.Context()
	s := f.service(f.owner.ID)
	response := must(t, call(s.SearchCatalog(ctx, &yourspotifyv1.SearchCatalogRequest{Query: "  MIDNIGHT  "})))
	if got := ids(response.Tracks); !reflect.DeepEqual(got, []string{"song"}) {
		t.Errorf("tracks = %v", got)
	}
	if got := ids(response.Albums); !reflect.DeepEqual(got, []string{"release"}) {
		t.Errorf("albums = %v", got)
	}
	if got := ids(response.Artists); !reflect.DeepEqual(got, []string{"headliner", "guest"}) {
		t.Errorf("artists = %v", got)
	}
	if entry := response.Tracks[0]; entry.Subtitle != "Midnight, Midnight Guest" || entry.ImageUrl != f.release.CoverURL {
		t.Errorf("track display = %v", entry)
	}
	if entry := response.Artists[0]; entry.ImageUrl != "https://example.test/artist" {
		t.Errorf("artist display = %v", entry)
	}

	quoted := must(t, call(s.SearchCatalog(ctx, &yourspotifyv1.SearchCatalogRequest{Query: `"owl"`})))
	if got := ids(quoted.Tracks); !reflect.DeepEqual(got, []string{"song"}) {
		t.Errorf("literal quote match = %v", got)
	}
	picker := must(t, call(s.SearchCatalog(ctx, &yourspotifyv1.SearchCatalogRequest{Query: "midnight", ArtistsOnly: true})))
	if len(picker.Tracks) != 0 || len(picker.Albums) != 0 || len(picker.Artists) != 2 {
		t.Errorf("artist picker = %v", picker)
	}
	for _, query := range []string{" 🌙🌙 ", strings.Repeat("a", 65), "abc\x00"} {
		if _, err := s.SearchCatalog(ctx, &yourspotifyv1.SearchCatalogRequest{Query: query}); connect.CodeOf(err) != connect.CodeInvalidArgument {
			t.Errorf("search %q error = %v", query, err)
		}
	}
	guest := f.service(0)
	if _, err := guest.SearchCatalog(ctx, &yourspotifyv1.SearchCatalogRequest{Query: "midnight"}); connect.CodeOf(err) != connect.CodeUnauthenticated {
		t.Errorf("unauthenticated search error = %v", err)
	}
}

func TestSearchBoundsExactMatchesAndTracksRenames(t *testing.T) {
	f, ctx := setup(t), t.Context()
	mustOK(t, f.db.Write(ctx, func(tx *storage.Tx) error {
		must(t, call(tx.UpsertTrack(ctx, storedb.UpsertTrackParams{
			SpotifyID: f.track.SpotifyID, Name: "Éclipse 🌙", AlbumID: asNull(f.release.ID),
		})))
		for i := range 25 {
			track := must(t, call(tx.UpsertTrack(ctx, storedb.UpsertTrackParams{
				SpotifyID: fmt.Sprintf("exact-%02d", i), Name: "Night",
			})))
			must(t, call(tx.InsertListen(ctx, f.listen(f.owner.ID, f.headliner.ID, track.ID, false))))
		}
		return nil
	}))
	s := f.service(f.owner.ID)
	updated := must(t, call(s.SearchCatalog(ctx, &yourspotifyv1.SearchCatalogRequest{Query: "éCLIPSE"})))
	if got := ids(updated.Tracks); !reflect.DeepEqual(got, []string{"song"}) {
		t.Errorf("updated track match = %v", got)
	}
	deleted := must(t, call(s.SearchCatalog(ctx, &yourspotifyv1.SearchCatalogRequest{Query: `"Owl"`})))
	if len(deleted.Tracks) != 0 {
		t.Errorf("outdated track name matched: %v", deleted)
	}
	bounded := must(t, call(s.SearchCatalog(ctx, &yourspotifyv1.SearchCatalogRequest{Query: "Night"})))
	if got := ids(bounded.Tracks); len(got) != 20 || got[0] != "exact-00" || got[19] != "exact-19" {
		t.Errorf("bounded ordered matches = %v", got)
	}
}

func TestBlacklistUpdatesPrimaryOwnedPlaysAndFutureIngestion(t *testing.T) {
	f, ctx := setup(t), t.Context()
	s := f.service(f.owner.ID)
	if _, err := s.SetArtistBlacklist(ctx, &yourspotifyv1.SetArtistBlacklistRequest{ArtistId: "outsider", Blacklisted: true}); connect.CodeOf(err) != connect.CodeNotFound {
		t.Fatalf("blacklisting an unowned artist error = %v", err)
	}
	set := &yourspotifyv1.SetArtistBlacklistRequest{ArtistId: "headliner", Blacklisted: true}
	for range 2 {
		must(t, call(s.SetArtistBlacklist(ctx, set)))
	}
	list := &yourspotifyv1.ListBlacklistedArtistsRequest{}
	listed := must(t, call(s.ListBlacklistedArtists(ctx, list)))
	if got := ids(listed.Artists); !reflect.DeepEqual(got, []string{"headliner"}) {
		t.Errorf("blacklist = %v", got)
	}
	otherList := must(t, call(f.service(f.other.ID).ListBlacklistedArtists(ctx, list)))
	if len(otherList.Artists) != 0 {
		t.Errorf("other user's blacklist = %v", otherList.Artists)
	}
	var futureID int64
	mustOK(t, f.db.Write(ctx, func(tx *storage.Tx) error {
		futureID = must(t, call(tx.InsertListen(ctx, f.listen(f.owner.ID, f.headliner.ID, f.track.ID, false))))
		return nil
	}))
	checkFlags := func(owner, id int64, removed, blacklisted bool) {
		t.Helper()
		listen := must(t, call(f.db.Read().GetListen(ctx, storedb.GetListenParams{UserID: owner, ID: id})))
		if listen.Removed != removed || listen.ArtistBlacklisted != blacklisted {
			t.Errorf("listen %d flags removed=%t blacklisted=%t", id, listen.Removed, listen.ArtistBlacklisted)
		}
	}
	checkFlags(f.owner.ID, f.ownListen, false, true)
	checkFlags(f.owner.ID, f.removedListen, true, true)
	checkFlags(f.owner.ID, futureID, false, true)
	checkFlags(f.owner.ID, f.guestListen, false, false) // headliner is credited but not primary
	checkFlags(f.other.ID, f.otherListen, false, false)

	// Once the other visible play is removed, only artist-blacklisted and
	// independently removed plays remain for the owner.
	must(t, call(f.db.SetListensRemoved(ctx, f.owner.ID, []int64{f.guestListen}, true)))
	req := &yourspotifyv1.SearchCatalogRequest{Query: "midnight"}
	hidden := must(t, call(s.SearchCatalog(ctx, req)))
	if len(hidden.Tracks)+len(hidden.Albums)+len(hidden.Artists) != 0 {
		t.Errorf("search exposed hidden plays: %v", hidden)
	}

	set.Blacklisted = false
	must(t, call(s.SetArtistBlacklist(ctx, set)))
	checkFlags(f.owner.ID, f.ownListen, false, false)
	checkFlags(f.owner.ID, f.removedListen, true, false)
	checkFlags(f.owner.ID, futureID, false, false)
	restored := must(t, call(s.SearchCatalog(ctx, req)))
	if got := ids(restored.Tracks); !reflect.DeepEqual(got, []string{"song"}) {
		t.Errorf("restored tracks = %v", got)
	}
}
