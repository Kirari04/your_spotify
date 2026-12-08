package mongomigrate

import (
	"context"
	"encoding/hex"
	"errors"
	"fmt"
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"
	"go.mongodb.org/mongo-driver/v2/mongo/readconcern"
	"go.mongodb.org/mongo-driver/v2/mongo/readpref"
)

type Collection string

const (
	Users              Collection = "users"
	Artists            Collection = "artists"
	Albums             Collection = "albums"
	Tracks             Collection = "tracks"
	AlbumTracklists    Collection = "albumtracklists"
	Listens            Collection = "infos"
	GlobalPreferences  Collection = "globalpreferences"
	SpotifyUsages      Collection = "spotifyusages"
	SpotifyLimitEvents Collection = "spotifylimitevents"
	Imports            Collection = "importerstates"
	ISRCLookups        Collection = "isrclookups"
	ISRCMergeJobs      Collection = "isrcmergejobs"

	migrations Collection = "migrations"
)

var collectionOrder = [...]Collection{
	Users, Artists, Albums, Tracks, AlbumTracklists, Listens,
	GlobalPreferences, SpotifyUsages, SpotifyLimitEvents, Imports,
	ISRCLookups, ISRCMergeJobs,
}

type Edition string

const (
	Upstream120 Edition = "upstream-1.20.0"
	Hanuta      Edition = "hanuta-compatible"
	Shared      Edition = "shared-schema"
)

type SourceInfo struct {
	Database      string
	Edition       Edition
	LastMigration string
	// CollectionUUIDs identifies the source namespace across reruns and
	// detects dropping and recreating collections under the same name.
	CollectionUUIDs map[Collection]string
	// Counts contains the exact document count of each present collection
	// in collectionOrder. A missing collection has no entry.
	Counts map[Collection]int64
}

// Source exposes read operations only. Inspect reports collection identity and
// document counts for the source checks and destination marker. Stream must
// visit BSON documents in ascending _id order and stop if the visitor returns
// an error. Each BSON buffer need only stay valid until the visitor returns.
type Source interface {
	Inspect(context.Context) (SourceInfo, error)
	Stream(context.Context, Collection, int32, func(bson.Raw) error) error
}

type MongoSource struct {
	db *mongo.Database
}

// NewMongoSource uses the client's connection and authentication. The caller
// owns the client. A MongoDB read role on the source database is sufficient.
func NewMongoSource(db *mongo.Database) *MongoSource {
	return &MongoSource{db: db.Client().Database(db.Name(), options.Database().
		SetReadPreference(readpref.Primary()).SetReadConcern(readconcern.Local()))}
}

func (s *MongoSource) Inspect(ctx context.Context) (SourceInfo, error) {
	names := make([]Collection, 0, len(collectionOrder)+1)
	names = append(names, collectionOrder[:]...)
	names = append(names, migrations)
	specs, err := s.db.ListCollectionSpecifications(ctx,
		bson.D{{Key: "name", Value: bson.D{{Key: "$in", Value: names}}}})
	if err != nil {
		return SourceInfo{}, fmt.Errorf("list source collections: %w", err)
	}

	collectionIDs := make(map[Collection]string, len(specs))
	for _, spec := range specs {
		if spec.Type != "collection" || spec.UUID == nil ||
			spec.UUID.Subtype != 4 || len(spec.UUID.Data) != 16 {
			return SourceInfo{}, fmt.Errorf("expected a MongoDB collection with a UUID for %s", spec.Name)
		}
		collectionIDs[Collection(spec.Name)] = hex.EncodeToString(spec.UUID.Data)
	}

	var lastMigration string
	if _, ok := collectionIDs[migrations]; ok {
		var marker struct {
			LastRun string `bson:"lastRun"`
		}
		err := s.db.Collection(string(migrations)).FindOne(ctx, bson.D{}, options.FindOne().
			SetSort(bson.D{{Key: "_id", Value: 1}}).
			SetProjection(bson.D{{Key: "_id", Value: 0}, {Key: "lastRun", Value: 1}})).Decode(&marker)
		if err != nil && !errors.Is(err, mongo.ErrNoDocuments) {
			return SourceInfo{}, fmt.Errorf("read source migration marker: %w", err)
		}
		lastMigration = marker.LastRun
	}
	edition, err := detectEdition(collectionIDs, lastMigration)
	if err != nil {
		return SourceInfo{}, err
	}
	counts := make(map[Collection]int64, len(collectionIDs))
	for _, collection := range collectionOrder {
		if _, ok := collectionIDs[collection]; !ok {
			continue
		}
		// Count via the _id index. Estimated counts cannot distinguish TTL
		// drift reliably, and a collection scan would read entire documents.
		count, err := s.db.Collection(string(collection)).CountDocuments(ctx,
			bson.D{}, options.Count().SetHint("_id_"))
		if err != nil {
			return SourceInfo{}, fmt.Errorf("count source documents in %s: %w", collection, err)
		}
		counts[collection] = count
	}
	return SourceInfo{
		Database: s.db.Name(), Edition: edition,
		LastMigration: lastMigration, CollectionUUIDs: collectionIDs, Counts: counts,
	}, nil
}

func detectEdition(collectionIDs map[Collection]string, lastMigration string) (Edition, error) {
	switch lastMigration {
	case "1788998400000-remove_user_tracks.js",
		"1795097848766-rebuild_artist_blacklist.js",
		"1795287113610-normalize_isrcs.js":
		return Hanuta, nil
	case "", "1708973485302-add_language_to_user.js":
	default:
		return "", errors.New("unrecognized YourSpotify migration marker")
	}

	for _, collection := range [...]Collection{
		AlbumTracklists, ISRCLookups, ISRCMergeJobs, SpotifyUsages, SpotifyLimitEvents,
	} {
		if _, ok := collectionIDs[collection]; ok {
			return Hanuta, nil
		}
	}
	if lastMigration != "" {
		return Upstream120, nil
	}
	_, users := collectionIDs[Users]
	_, listens := collectionIDs[Listens]
	if users && listens {
		return Shared, nil
	}
	return "", errors.New("source database has no recognizable YourSpotify schema")
}

func (s *MongoSource) Stream(ctx context.Context, collection Collection, batchSize int32, visit func(bson.Raw) error) error {
	supported := false
	for _, allowed := range collectionOrder {
		if collection == allowed {
			supported = true
			break
		}
	}
	if !supported {
		return errors.New("unsupported source collection")
	}
	if batchSize <= 0 || batchSize > maxBatchRows {
		return errors.New("invalid source batch size")
	}
	opts := options.Find().SetSort(bson.D{{Key: "_id", Value: 1}}).
		SetHint("_id_").SetBatchSize(batchSize)
	if collection == Users {
		// Upstream accumulated an unused array of every listen ID here.
		opts.SetProjection(bson.D{{Key: "tracks", Value: 0}})
	}
	cursor, err := s.db.Collection(string(collection)).Find(ctx, bson.D{}, opts)
	if err != nil {
		return err
	}
	defer func() {
		closeCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
		defer cancel()
		_ = cursor.Close(closeCtx)
	}()

	for cursor.Next(ctx) {
		if err := visit(cursor.Current); err != nil {
			return err
		}
	}
	return cursor.Err()
}
