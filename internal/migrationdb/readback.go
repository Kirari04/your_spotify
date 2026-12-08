package migrationdb

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/Kirari04/your_spotify/internal/mongomigrate"
	"github.com/Kirari04/your_spotify/internal/storage"
	"github.com/Kirari04/your_spotify/internal/storage/storedb"
)

func (s *Sink) Readback(ctx context.Context) (mongomigrate.Validation, error) {
	s.readback = false
	if !s.active {
		return mongomigrate.Validation{}, ErrIncomplete
	}
	q := s.db.Read()
	if collection, err := q.FindUnmappedMongoTargets(ctx); err != nil {
		return mongomigrate.Validation{}, err
	} else if collection != "" {
		return mongomigrate.Validation{}, fmt.Errorf("unmapped destination rows in %s", collection)
	}
	// The catalog is complete now, including forward merge links and
	// account blacklists written before the artist collection.
	for _, collection := range []mongomigrate.Collection{mongomigrate.Tracks, mongomigrate.Users} {
		if err := s.pages(ctx, collection, func(rows []storedb.MongoSourceRecord) error {
			return s.resolveReferences(ctx, collection, rows)
		}); err != nil {
			return mongomigrate.Validation{}, err
		}
	}
	validator := mongomigrate.NewValidator()
	for _, collection := range collections {
		err := s.pages(ctx, collection, func(rows []storedb.MongoSourceRecord) error {
			for _, m := range rows {
				row, err := s.readRecord(ctx, q, collection, m)
				if err != nil {
					return fmt.Errorf("%s/%s: %w", collection, m.SourceID, err)
				}
				if err := validator.Add(collection, row); err != nil {
					return err
				}
			}
			return nil
		})
		if err != nil {
			return mongomigrate.Validation{}, err
		}
	}
	s.readback = true
	return validator.Validation(), nil
}

func (s *Sink) pages(ctx context.Context, collection mongomigrate.Collection, visit func([]storedb.MongoSourceRecord) error) error {
	q := s.db.Read()
	cursor := storedb.PageMongoSourceRecordsParams{Collection: string(collection), PageSize: readPageSize}
	for {
		rows, err := q.PageMongoSourceRecords(ctx, cursor)
		if err != nil {
			return err
		}
		if len(rows) == 0 {
			return nil
		}
		if err := visit(rows); err != nil {
			return err
		}
		cursor.AfterID = rows[len(rows)-1].SourceID
	}
}

func (s *Sink) resolveReferences(ctx context.Context, collection mongomigrate.Collection, rows []storedb.MongoSourceRecord) error {
	return s.db.Write(ctx, func(tx *storage.Tx) error {
		for _, row := range rows {
			if !row.DestinationID.Valid {
				continue
			}
			var issue string
			var err error
			switch collection {
			case mongomigrate.Tracks:
				issue, err = resolveMerge(ctx, tx, row)
			case mongomigrate.Users:
				issue, err = resolveBlacklist(ctx, tx, row)
			}
			if err == nil && issue != "" {
				err = appendIssue(ctx, tx.Queries, row, issue)
			}
			if err != nil {
				return fmt.Errorf("%s/%s: %w", collection, row.SourceID, err)
			}
		}
		return nil
	})
}

func resolveMerge(ctx context.Context, tx *storage.Tx, row storedb.MongoSourceRecord) (string, error) {
	track, err := tx.GetTrack(ctx, row.DestinationID.Int64)
	if err != nil {
		return "", err
	}
	id, issue, err := canonical(ctx, tx.Queries, track)
	if err != nil {
		return "", err
	}
	mergedInto := sql.NullInt64{Int64: id, Valid: id != track.ID}
	if !mergedInto.Valid {
		mergedInto.Int64 = 0
	}
	if track.MergedInto != mergedInto {
		err = tx.SetMongoTrackMerge(ctx, storedb.SetMongoTrackMergeParams{ID: track.ID, MergedInto: mergedInto})
	}
	return issue, err
}

func resolveBlacklist(ctx context.Context, tx *storage.Tx, row storedb.MongoSourceRecord) (string, error) {
	details, err := decodeDetails[accountDetails](row)
	if err != nil {
		return "", err
	}
	id := row.DestinationID.Int64
	if err := tx.ClearMongoUserBlacklist(ctx, id); err != nil {
		return "", err
	}
	var issue string
	for _, spotifyID := range details.BlacklistedArtists {
		artist, err := artistRef(ctx, tx.Queries, spotifyID)
		if err != nil {
			return "", err
		}
		if !artist.Valid {
			issue = "unresolved-user-blacklisted-artist"
			continue
		}
		if err := tx.AddBlacklistedArtist(ctx, storedb.AddBlacklistedArtistParams{UserID: id, ArtistID: artist.Int64}); err != nil {
			return "", err
		}
	}
	return issue, nil
}

func appendIssue(ctx context.Context, q *storedb.Queries, row storedb.MongoSourceRecord, issue string) error {
	var codes []string
	if err := json.Unmarshal([]byte(row.IssuesJSON), &codes); err != nil {
		return err
	}
	for _, existing := range codes {
		if existing == issue {
			return nil
		}
	}
	p := projection{id: row.DestinationID, details: json.RawMessage(row.DetailsJSON), issues: append(codes, issue)}
	return p.save(ctx, q, mongomigrate.Collection(row.Collection), mongomigrate.SourceID(row.SourceID))
}

// VisitIssues streams persisted destination review issues in collection and
// source ID order. It is also available on a reopened, completed database.
func (s *Sink) VisitIssues(ctx context.Context, visit func(mongomigrate.IssueCode, mongomigrate.Issue) error) error {
	for _, collection := range collections {
		err := s.pages(ctx, collection, func(rows []storedb.MongoSourceRecord) error {
			for _, row := range rows {
				var codes []mongomigrate.IssueCode
				if err := json.Unmarshal([]byte(row.IssuesJSON), &codes); err != nil {
					return err
				}
				for _, code := range codes {
					if err := visit(code, mongomigrate.Issue{Collection: collection, SourceID: mongomigrate.SourceID(row.SourceID)}); err != nil {
						return err
					}
				}
			}
			return nil
		})
		if err != nil {
			return err
		}
	}
	return nil
}

func (s *Sink) readRecord(ctx context.Context, q *storedb.Queries, c mongomigrate.Collection, m storedb.MongoSourceRecord) (mongomigrate.Record, error) {
	identity := mongomigrate.Identity{SourceID: mongomigrate.SourceID(m.SourceID)}
	if c == mongomigrate.Listens {
		return readListen(ctx, q, m)
	}
	if c == mongomigrate.Imports {
		return identity, s.verifyImport(ctx, q, m)
	}
	if c == mongomigrate.AlbumTracklists {
		return identity, verifyAlbumTracklist(ctx, q, m)
	}
	if !m.DestinationID.Valid {
		return identity, verifyRetainedRecord(c, m)
	}
	id := m.DestinationID.Int64
	var err error
	switch c {
	case mongomigrate.Users:
		_, err = q.GetUser(ctx, id)
		if err == nil {
			_, err = q.GetUserSettings(ctx, id)
		}
		if err == nil {
			_, err = q.GetSpotifyCredentials(ctx, id)
		}
	case mongomigrate.Artists:
		row, getErr := q.GetMongoArtist(ctx, id)
		err = getErr
		if err == nil {
			var details mongomigrate.Artist
			err = json.Unmarshal([]byte(row.MetadataJSON), &details)
			if err == nil && (details.SourceID != identity.SourceID || row.SpotifyID != details.SpotifyID || row.Name != details.Name) {
				err = errors.New("artist metadata does not match the catalog row")
			}
			if err == nil {
				err = verifyMusicBrainzCache(ctx, q, &details, id)
			}
		}
	case mongomigrate.Albums:
		err = verifyAlbum(ctx, q, id, identity.SourceID)
	case mongomigrate.Tracks:
		err = verifyTrack(ctx, q, id, identity.SourceID)
	case mongomigrate.GlobalPreferences:
		err = verifyPreferences(ctx, q, m)
	case mongomigrate.SpotifyUsages:
		err = verifyUsage(ctx, q, m)
	case mongomigrate.SpotifyLimitEvents:
		_, err = q.GetMongoLimitEvent(ctx, id)
	case mongomigrate.ISRCLookups, mongomigrate.ISRCMergeJobs:
		err = verifyRetainedRecord(c, m)
		if err == nil {
			if c == mongomigrate.ISRCLookups {
				err = verifyISRCLookup(ctx, q, m)
			} else {
				err = verifyISRCMergeJob(ctx, q, m)
			}
		}
	default:
		err = errors.New("unexpected projected collection")
	}
	return identity, err
}

func verifyAlbumTracklist(ctx context.Context, q *storedb.Queries, mapping storedb.MongoSourceRecord) error {
	source, err := decodeDetails[mongomigrate.AlbumTracklist](mapping)
	if err != nil {
		return err
	}
	if string(source.SourceID) != mapping.SourceID {
		return errors.New("missing retained album tracklist")
	}
	album, err := albumRef(ctx, q, source.AlbumID)
	if err != nil || !album.Valid {
		return err
	}
	row, err := q.GetAlbumTracklist(ctx, album.Int64)
	if err != nil {
		return err
	}
	fetched := source.FetchedAt.UnixMilli()
	if row.FetchedAtMS > fetched || (row.FetchedAtMS == fetched && row.SourceID > mapping.SourceID) {
		// Older cache records remain in the archive when the newest wins.
		return nil
	}
	entries := source.Entries
	if entries == nil {
		entries = []mongomigrate.AlbumTracklistEntry{}
	}
	payload, err := jsonText(entries)
	if err != nil {
		return err
	}
	if row.SourceID != mapping.SourceID || row.FetchedAtMS != fetched || row.EntriesJSON != payload {
		return errors.New("album tracklist differs from the migrated cache")
	}
	return nil
}

func verifyRetainedRecord(c mongomigrate.Collection, m storedb.MongoSourceRecord) error {
	var record mongomigrate.Record
	switch c {
	case mongomigrate.Users:
		details, err := decodeDetails[accountDetails](m)
		if err != nil {
			return err
		}
		if details.Unprojected != nil {
			record = details.Unprojected
		}
	case mongomigrate.Tracks:
		details, err := decodeDetails[trackDetails](m)
		if err != nil {
			return err
		}
		if details.Unprojected != nil {
			record = details.Unprojected
		}
	case mongomigrate.ISRCMergeJobs:
		details, err := decodeDetails[mergeJobDetails](m)
		if err != nil {
			return err
		}
		if details.Job != nil {
			record = details.Job
		}
	default:
		switch c {
		case mongomigrate.Artists:
			record = &mongomigrate.Artist{}
		case mongomigrate.Albums:
			record = &mongomigrate.Album{}
		case mongomigrate.ISRCLookups:
			record = &mongomigrate.ISRCLookup{}
		default:
			return errors.New("unexpected unprojected collection")
		}
		if err := json.Unmarshal([]byte(m.DetailsJSON), record); err != nil {
			return err
		}
	}
	if record == nil || string(record.MongoID()) != m.SourceID {
		return errors.New("missing retained source record")
	}
	return nil
}

func verifyAlbum(ctx context.Context, q *storedb.Queries, id int64, sourceID mongomigrate.SourceID) error {
	row, err := q.GetMongoAlbum(ctx, id)
	if err != nil {
		return err
	}
	var source mongomigrate.Album
	if err := json.Unmarshal([]byte(row.MetadataJSON), &source); err != nil {
		return err
	}
	if source.SourceID != sourceID || row.SpotifyID != source.SpotifyID || row.Name != source.Name {
		return errors.New("album metadata does not match the catalog row")
	}
	artists, err := q.ListAlbumArtists(ctx, id)
	if err != nil {
		return err
	}
	return verifyCredits(ctx, q, artists, source.ArtistIDs)
}

func verifyTrack(ctx context.Context, q *storedb.Queries, id int64, sourceID mongomigrate.SourceID) error {
	row, err := q.GetTrack(ctx, id)
	if err != nil {
		return err
	}
	var source mongomigrate.Track
	if err := json.Unmarshal([]byte(row.MetadataJSON), &source); err != nil {
		return err
	}
	album, err := albumRef(ctx, q, source.AlbumID)
	if err != nil {
		return err
	}
	if source.SourceID != sourceID || row.SpotifyID != source.SpotifyID || row.Name != source.Name || row.AlbumID != album {
		return errors.New("track metadata does not match the catalog row")
	}
	artists, err := q.ListTrackArtists(ctx, id)
	if err != nil {
		return err
	}
	return verifyCredits(ctx, q, artists, source.ArtistIDs)
}

func verifyCredits(ctx context.Context, q *storedb.Queries, artists []storedb.Artist, expected []string) error {
	for _, id := range expected {
		artist, err := artistRef(ctx, q, id)
		if err != nil {
			return err
		}
		if !artist.Valid {
			continue
		}
		if len(artists) == 0 || artists[0].ID != artist.Int64 {
			return errors.New("catalog credits differ from migrated artist IDs")
		}
		artists = artists[1:]
	}
	if len(artists) != 0 {
		return errors.New("unexpected catalog artist credits")
	}
	return nil
}
