package migrationdb

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"

	"github.com/Kirari04/your_spotify/internal/mongomigrate"
	"github.com/Kirari04/your_spotify/internal/spotify"
	"github.com/Kirari04/your_spotify/internal/storage"
	"github.com/Kirari04/your_spotify/internal/storage/storedb"
)

func writeRecord(ctx context.Context, tx *storage.Tx, collection mongomigrate.Collection, record mongomigrate.Record, files []retainedFile) error {
	prior, err := getMapping(ctx, tx.Queries, collection, record.MongoID())
	if err != nil {
		return err
	}
	var p projection
	var expected mongomigrate.Collection
	switch row := record.(type) {
	case *mongomigrate.Account:
		expected = mongomigrate.Users
		p, err = writeAccount(ctx, tx, row, prior.DestinationID)
	case *mongomigrate.Artist:
		expected = mongomigrate.Artists
		p, err = writeArtist(ctx, tx, row)
	case *mongomigrate.Album:
		expected = mongomigrate.Albums
		p, err = writeAlbum(ctx, tx, row)
	case *mongomigrate.Track:
		expected = mongomigrate.Tracks
		p, err = writeTrack(ctx, tx, row)
	case *mongomigrate.Listen:
		expected = mongomigrate.Listens
		p, err = writeListen(ctx, tx, row, prior.DestinationID)
	case *mongomigrate.Import:
		expected = mongomigrate.Imports
		p, err = writeImport(ctx, tx, row, prior.DestinationID, files)
	case *mongomigrate.Preferences:
		expected = mongomigrate.GlobalPreferences
		p, err = writePreferences(ctx, tx, row)
	case *mongomigrate.SpotifyUsage:
		expected = mongomigrate.SpotifyUsages
		p, err = writeUsage(ctx, tx, row)
	case *mongomigrate.SpotifyLimitEvent:
		expected = mongomigrate.SpotifyLimitEvents
		p, err = writeLimitEvent(ctx, tx, row, prior.DestinationID)
	case *mongomigrate.AlbumTracklist:
		expected = mongomigrate.AlbumTracklists
		p.details = row
		album, err := albumRef(ctx, tx.Queries, row.AlbumID)
		if err != nil {
			return err
		}
		if !album.Valid {
			p.issue("unresolved-tracklist-album")
		} else {
			entries := row.Entries
			if entries == nil {
				entries = []mongomigrate.AlbumTracklistEntry{}
			}
			payload, err := jsonText(entries)
			if err != nil {
				return err
			}
			if err := tx.PutAlbumTracklist(ctx, storedb.PutAlbumTracklistParams{
				AlbumID: album.Int64, EntriesJSON: payload, FetchedAtMS: row.FetchedAt.UnixMilli(),
				SourceID: string(row.SourceID),
			}); err != nil {
				return err
			}
		}
	case *mongomigrate.ISRCLookup:
		expected = mongomigrate.ISRCLookups
		p, err = writeISRCLookup(ctx, tx, row)
	case *mongomigrate.ISRCMergeJob:
		expected = mongomigrate.ISRCMergeJobs
		p, err = writeISRCMergeJob(ctx, tx, row)
	default:
		return errors.New("unsupported migration record")
	}
	if err != nil {
		return err
	}
	if collection != expected {
		return errors.New("record does not belong to batch collection")
	}
	if prior.DestinationID.Valid && p.id != prior.DestinationID {
		return errors.New("the destination key changed during migration replay")
	}
	return p.save(ctx, tx.Queries, collection, record.MongoID())
}

type accountDetails struct {
	LastPollAtMS       *int64
	BlacklistedArtists []string
	Unprojected        *mongomigrate.Account         `json:",omitempty"`
	OriginalSettings   *mongomigrate.AccountSettings `json:",omitempty"`
}

func writeAccount(ctx context.Context, tx *storage.Tx, row *mongomigrate.Account, existing sql.NullInt64) (projection, error) {
	details := accountDetails{LastPollAtMS: row.LastPollAtMS, BlacklistedArtists: row.Settings.BlacklistedArtists}
	p := projection{details: details}
	spotifyID := stringValue(row.SpotifyID)
	if spotifyID.String == "" {
		p.details = accountDetails{Unprojected: row}
		p.issue("unprojected-user")
		return p, nil
	}
	id, err := tx.UpsertMongoUser(ctx, storedb.UpsertMongoUserParams{
		ID: existing, SpotifyID: spotifyID.String, DisplayName: row.Username, Admin: row.Admin,
		SpotifyReauthRequired: row.SpotifyReauthRequired, ShareToken: nonempty(stringValue(row.PublicToken).String),
		FirstListenedAtMS: millis(row.FirstListenedAt), LastImport: stringValue(row.LastImport),
	})
	if err != nil {
		return p, err
	}
	p.id = key(id)
	if !existing.Valid {
		if err := tx.CreateDefaultUserSettings(ctx, id); err != nil {
			return p, err
		}
	}
	settings, corrected := row.Settings.WithDefaults()
	if corrected {
		details.OriginalSettings = &row.Settings
		p.details = details
		p.issue("account-settings-defaulted")
	}
	if err := tx.PutUserSettings(ctx, storedb.PutUserSettingsParams{
		UserID: id, HistoryLine: settings.HistoryLine, PreferredStatsPeriod: settings.PreferredStatsPeriod,
		NbElements: settings.NBElements, MetricUsed: settings.MetricUsed, DarkMode: settings.DarkMode,
		Timezone: stringValue(settings.Timezone), DateFormat: settings.DateFormat, WeekStartsOn: settings.WeekStartsOn,
	}); err != nil {
		return p, err
	}
	_, err = tx.PutSpotifyCredentials(ctx, storedb.PutSpotifyCredentialsParams{
		UserID: id, AccessToken: stringValue(row.AccessToken), RefreshToken: stringValue(row.RefreshToken), TokenType: "Bearer",
		ExpiresAtMS: sql.NullInt64{Int64: row.ExpiresAtMS, Valid: row.ExpiresAtMS != 0}, AuthorizedAtMS: millis(row.SpotifyAuthDate),
	})
	return p, err
}

func writeArtist(ctx context.Context, tx *storage.Tx, row *mongomigrate.Artist) (projection, error) {
	var p projection
	if row.SpotifyID == "" {
		p.details = row
		p.issue("unprojected-artist")
		return p, nil
	}
	// Keep the legacy artist fields and expose Spotify genres under the key
	// that the runtime catalog and genre queries use.
	metadata, err := jsonText(struct {
		*mongomigrate.Artist
		SpotifyGenres []string `json:"genres,omitempty"`
	}{row, row.Genres})
	if err != nil {
		return p, err
	}
	artist, err := tx.UpsertArtist(ctx, storedb.UpsertArtistParams{
		SpotifyID: row.SpotifyID, Name: row.Name, MetadataJSON: metadata,
	})
	p.id = key(artist.ID)
	if err != nil {
		return p, err
	}
	cache, known, err := musicBrainzCache(row, artist.ID)
	if err != nil || !known {
		return p, err
	}
	return p, tx.PutMusicBrainzEnrichmentGenres(ctx, cache)
}

func writeAlbum(ctx context.Context, tx *storage.Tx, row *mongomigrate.Album) (projection, error) {
	var p projection
	if row.SpotifyID == "" {
		p.details = row
		p.issue("unprojected-album")
		return p, nil
	}
	metadata, err := jsonText(row)
	if err != nil {
		return p, err
	}
	var cover string
	for _, image := range row.Images {
		if image.URL != "" {
			cover = image.URL
			break
		}
	}
	album, err := tx.UpsertAlbum(ctx, storedb.UpsertAlbumParams{
		SpotifyID: row.SpotifyID, Name: row.Name, CoverURL: cover, MetadataJSON: metadata,
	})
	if err != nil {
		return p, err
	}
	p.id = key(album.ID)
	err = tx.ClearAlbumArtists(ctx, album.ID)
	if err != nil {
		return p, err
	}
	err = writeArtistRefs(ctx, tx.Queries, row.ArtistIDs, &p, func(position, artistID int64) error {
		return tx.AddAlbumArtist(ctx, storedb.AddAlbumArtistParams{AlbumID: album.ID, Position: position, ArtistID: artistID})
	})
	return p, err
}

type trackDetails struct {
	MergeTarget *string
	Unprojected *mongomigrate.Track `json:",omitempty"`
}

func writeTrack(ctx context.Context, tx *storage.Tx, row *mongomigrate.Track) (projection, error) {
	p := projection{details: trackDetails{MergeTarget: row.MergedInto}}
	if row.SpotifyID == "" {
		p.details = trackDetails{Unprojected: row}
		p.issue("unprojected-track")
		return p, nil
	}
	metadata, err := jsonText(row)
	if err != nil {
		return p, err
	}
	album, err := albumRef(ctx, tx.Queries, row.AlbumID)
	if err != nil {
		return p, err
	}
	if row.AlbumID != "" && !album.Valid {
		p.issue("unresolved-track-album")
	}
	var duration int64
	if validDuration(row.DurationMS) {
		duration = *row.DurationMS
	} else {
		p.issue("missing-track-duration")
	}
	track, err := tx.UpsertTrack(ctx, storedb.UpsertTrackParams{
		SpotifyID: row.SpotifyID, Name: row.Name, AlbumID: album, DurationMS: duration,
		ISRC: nonempty(spotify.NormalizeISRC(stringValue(row.ISRC).String)), MetadataJSON: metadata,
	})
	if err != nil {
		return p, err
	}
	p.id = key(track.ID)
	if err := tx.ClearTrackArtists(ctx, track.ID); err != nil {
		return p, err
	}
	err = writeArtistRefs(ctx, tx.Queries, row.ArtistIDs, &p, func(position, artistID int64) error {
		return tx.AddTrackArtist(ctx, storedb.AddTrackArtistParams{TrackID: track.ID, Position: position, ArtistID: artistID})
	})
	return p, err
}

func writeArtistRefs(ctx context.Context, q *storedb.Queries, ids []string, p *projection, add func(int64, int64) error) error {
	unresolved := false
	for position, spotifyID := range ids {
		artist, err := artistRef(ctx, q, spotifyID)
		if err != nil {
			return err
		}
		if !artist.Valid {
			unresolved = true
			continue
		}
		if err := add(int64(position), artist.Int64); err != nil {
			return err
		}
	}
	if unresolved {
		p.issue("unresolved-catalog-artist")
	}
	return nil
}

func artistRef(ctx context.Context, q *storedb.Queries, id string) (sql.NullInt64, error) {
	if id == "" {
		return sql.NullInt64{}, nil
	}
	row, err := q.GetArtistBySpotifyID(ctx, id)
	return keyOrMissing(row.ID, err)
}

func albumRef(ctx context.Context, q *storedb.Queries, id string) (sql.NullInt64, error) {
	if id == "" {
		return sql.NullInt64{}, nil
	}
	row, err := q.GetAlbumBySpotifyID(ctx, id)
	return keyOrMissing(row.ID, err)
}

func keyOrMissing(id int64, err error) (sql.NullInt64, error) {
	if errors.Is(err, sql.ErrNoRows) {
		return sql.NullInt64{}, nil
	}
	return key(id), err
}

func decodeDetails[T any](row storedb.MongoSourceRecord) (T, error) {
	var details T
	err := json.Unmarshal([]byte(row.DetailsJSON), &details)
	return details, err
}

func validDuration(duration *int64) bool {
	return duration != nil && *duration >= 0 && *duration <= 4294967295
}

// canonical follows legacy Spotify IDs through the source mappings. The app
// expects a single hop, so unresolved chains and cycles keep their original
// track until the retained source link is reviewed.
func canonical(ctx context.Context, q *storedb.Queries, initial storedb.Track) (id int64, issue string, err error) {
	current := initial
	var seen map[int64]bool
	for {
		mapping, err := q.GetMongoSourceByDestination(ctx, storedb.GetMongoSourceByDestinationParams{
			Collection: string(mongomigrate.Tracks), DestinationID: key(current.ID),
		})
		if err != nil {
			return 0, "", err
		}
		details, err := decodeDetails[trackDetails](mapping)
		if err != nil {
			return 0, "", err
		}
		if details.MergeTarget == nil {
			return current.ID, "", nil
		}
		if seen[current.ID] {
			return initial.ID, "cyclic-track-merge", nil
		}
		if seen == nil {
			seen = make(map[int64]bool)
		}
		seen[current.ID] = true
		next, err := q.GetTrackBySpotifyID(ctx, *details.MergeTarget)
		if errors.Is(err, sql.ErrNoRows) {
			return initial.ID, "unresolved-track-merge", nil
		}
		if err != nil {
			return 0, "", err
		}
		current = next
	}
}
