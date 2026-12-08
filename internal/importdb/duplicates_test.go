package importdb

import (
	"context"
	"fmt"
	"path/filepath"
	"testing"
	"testing/fstest"
	"time"

	"github.com/Kirari04/your_spotify/internal/historyimport"
	"github.com/Kirari04/your_spotify/internal/spotify"
	"github.com/Kirari04/your_spotify/internal/storage"
	"github.com/Kirari04/your_spotify/internal/storage/storedb"
)

const duplicateTimeMS = int64(1_600_000_000_000)

func seedRecording(t *testing.T, db *storage.Store, user int64, removed, separateFamily bool) (old, root, listenID int64) {
	t.Helper()
	ctx := t.Context()
	check(t, db.Write(ctx, func(tx *storage.Tx) error {
		album, err := tx.UpsertAlbum(ctx, storedb.UpsertAlbumParams{SpotifyID: "album"})
		if err != nil {
			return err
		}
		artist, err := tx.UpsertArtist(ctx, storedb.UpsertArtistParams{SpotifyID: "artist"})
		if err != nil {
			return err
		}
		a, err := tx.UpsertTrack(ctx, storedb.UpsertTrackParams{
			SpotifyID: "A", AlbumID: nullableID(album.ID), DurationMS: 60_000,
		})
		if err != nil {
			return err
		}
		if err := tx.ReplaceTrackArtists(ctx, a.ID, []int64{artist.ID}); err != nil {
			return err
		}
		b, err := tx.UpsertTrack(ctx, storedb.UpsertTrackParams{SpotifyID: "B", ISRC: nullableText("USX1")})
		if err != nil {
			return err
		}
		old, root = a.ID, b.ID
		played := b.ID
		if separateFamily {
			// A later family can carry the ISRC only on an alias.
			c, err := tx.UpsertTrack(ctx, storedb.UpsertTrackParams{SpotifyID: "C"})
			if err != nil {
				return err
			}
			alias, err := tx.UpsertTrack(ctx, storedb.UpsertTrackParams{SpotifyID: "alias", ISRC: nullableText("USX1")})
			if err != nil {
				return err
			}
			if err := tx.MergeTracks(ctx, alias.ID, c.ID); err != nil {
				return err
			}
			played, root = c.ID, c.ID
		}
		listenID, err = tx.InsertListen(ctx, storage.ListenInput{
			UserID: user, OriginalTrackID: played, PlayedAt: time.UnixMilli(duplicateTimeMS), Removed: removed,
		})
		return err
	}))
	return old, root, listenID
}

func TestPrivacyDuplicateWithLateISRC(t *testing.T) {
	for _, test := range []struct {
		name                                   string
		removed, separateFamily, other, insert bool
		offset                                 int64
	}{
		{name: "visible", offset: 1_000},
		{name: "removed", removed: true, offset: 1_000},
		{name: "separate family", separateFamily: true, removed: true, offset: 1_000},
		{name: "other account", other: true, insert: true, offset: 1_000},
		{name: "exclusive window boundary", insert: true, offset: historyimport.PrivacyDuplicate.Milliseconds()},
	} {
		t.Run(test.name, func(t *testing.T) {
			ctx := t.Context()
			db := openStore(t, filepath.Join(t.TempDir(), "history.sqlite"))
			owner := createUser(t, db, "owner")
			playbackOwner := owner
			if test.other {
				playbackOwner = createUser(t, db, "other")
			}
			old, root, listenID := seedRecording(t, db, playbackOwner, test.removed, test.separateFamily)
			job := createJob(t, db, owner, "owner", string(historyimport.Privacy))
			store := New(db)
			check(t, store.Commit(ctx, job, historyimport.Batch{
				After: historyimport.Checkpoint{Validated: true, TotalRows: 1, NextRow: 1, Done: true},
				Candidates: []historyimport.Candidate{{
					Track: historyimport.Track{
						ID: "A", AlbumID: "album", ArtistIDs: []string{"artist"}, ISRC: "us-x1", DurationMS: 60_000,
					},
					PlayedAtMS: duplicateTimeMS + test.offset,
				}},
			}))
			existing, err := db.Read().GetListen(ctx, storedb.GetListenParams{ID: listenID, UserID: playbackOwner})
			check(t, err)
			if existing.TrackID != root || existing.OriginalTrackID != root || existing.Removed != test.removed || existing.PlayedAtMS != duplicateTimeMS {
				t.Fatalf("changed existing listen: %+v", existing)
			}
			at := duplicateTimeMS + test.offset
			_, err = db.Read().FindDuplicateListen(ctx, storedb.FindDuplicateListenParams{
				UserID: owner, TrackID: old, FirstMS: at, LastMS: at,
			})
			if test.insert {
				check(t, err)
			} else {
				assertNoRows(t, err)
			}
			a, err := db.Read().GetTrack(ctx, old)
			check(t, err)
			if a.MergedInto.Valid || a.ISRC.Valid != test.insert {
				t.Fatalf("unexpected catalog change to older release: %+v", a)
			}
			checkpoint, err := store.Checkpoint(ctx, job)
			check(t, err)
			if !checkpoint.Done || checkpoint.NextRow != 1 {
				t.Fatalf("checkpoint did not advance: %+v", checkpoint)
			}
		})
	}
}

type planningResolver func(context.Context, historyimport.Lookup) (*historyimport.Track, error)

func (r planningResolver) Resolve(ctx context.Context, _ historyimport.Job, key historyimport.Lookup) (*historyimport.Track, error) {
	return r(ctx, key)
}

func (r planningResolver) Prepare(_ context.Context, _ historyimport.Job, track historyimport.Track) error {
	return fmt.Errorf("unexpected preparation of already matched release %q", track.ID)
}

func TestExtendedPlansWithLateISRC(t *testing.T) {
	for _, source := range []string{"lookup", "cached resolution", "staged catalog"} {
		t.Run(source, func(t *testing.T) {
			ctx := t.Context()
			db := openStore(t, filepath.Join(t.TempDir(), "history.sqlite"))
			owner := createUser(t, db, "owner")
			old, root, listenID := seedRecording(t, db, owner, true, false)
			job := createJob(t, db, owner, "owner", string(historyimport.Extended))
			store := New(db)
			track := &historyimport.Track{
				ID: "A", AlbumID: "album", ArtistIDs: []string{"artist"}, ISRC: "us-x1", DurationMS: 60_000,
			}
			switch source {
			case "cached resolution":
				check(t, store.SaveResolution(ctx, job, historyimport.Lookup{ID: "A"}, historyimport.Resolution{Track: track}))
			case "staged catalog":
				check(t, store.StageCatalog(ctx, job, spotify.Track{ID: "A", ISRC: track.ISRC}, nil))
			}
			lookups := 0
			engine := historyimport.Engine{Sink: store, Planner: store, Cache: store, Resolver: planningResolver(
				func(ctx context.Context, key historyimport.Lookup) (*historyimport.Track, error) {
					lookups++
					if key.ID != "A" {
						return nil, fmt.Errorf("unexpected lookup %+v", key)
					}
					catalog, err := store.LookupCatalogTrack(ctx, key.ID)
					if err != nil || catalog != nil {
						return catalog, err
					}
					return track, nil
				},
			)}
			at := time.UnixMilli(duplicateTimeMS + 1_000).UTC().Format(time.RFC3339)
			data := fmt.Sprintf(`[{"ts":%q,"spotify_track_uri":"spotify:track:A","master_metadata_track_name":null,"master_metadata_album_artist_name":null,"ms_played":60000}]`, at)
			uploads := fstest.MapFS{"history.json": {Data: []byte(data)}}
			check(t, engine.Run(ctx, job, uploads, []string{"history.json"}))
			plan, err := store.LoadPlan(ctx, job)
			check(t, err)
			if plan == nil || plan.Matched != 1 || len(plan.Plays) != 0 || len(plan.Moves) != 0 {
				t.Fatalf("expected the removed listen to match in planning: %+v", plan)
			}
			if (source == "lookup" && lookups != 1) || (source != "lookup" && lookups != 0) {
				t.Fatalf("unexpected resolver calls: %d", lookups)
			}
			listen, err := db.Read().GetListen(ctx, storedb.GetListenParams{ID: listenID, UserID: owner})
			check(t, err)
			if listen.TrackID != root || !listen.Removed || listen.PlayedAtMS != duplicateTimeMS {
				t.Fatalf("changed existing listen: %+v", listen)
			}
			a, err := db.Read().GetTrack(ctx, old)
			check(t, err)
			if a.MergedInto.Valid || a.ISRC.Valid {
				t.Fatalf("changed catalog during planning: %+v", a)
			}
		})
	}
}
