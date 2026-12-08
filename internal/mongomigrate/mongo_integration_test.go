package mongomigrate

import (
	"bytes"
	"context"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"
)

// MONGOMIGRATE_TEST_MONGO44=1 go test ./internal/mongomigrate -run TestMongo44 -count=1
func TestMongo44(t *testing.T) {
	if os.Getenv("MONGOMIGRATE_TEST_MONGO44") != "1" {
		t.Skip("set MONGOMIGRATE_TEST_MONGO44=1 to run against a disposable MongoDB 4.4 container")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 90*time.Second)
	defer cancel()
	container := dockerOutput(t, ctx, "run", "--detach", "--rm", "--publish", "127.0.0.1::27017",
		"mongo:4.4", "--setParameter", "ttlMonitorEnabled=false")
	t.Cleanup(func() {
		cleanupCtx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		dockerOutput(t, cleanupCtx, "rm", "--force", container)
	})
	address := dockerOutput(t, ctx, "port", container, "27017/tcp")
	client, err := mongo.Connect(options.Client().ApplyURI("mongodb://" + address))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		cleanupCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = client.Disconnect(cleanupCtx)
	})
	if err := client.Ping(ctx, nil); err != nil {
		t.Fatal(err)
	}

	db := client.Database("mongomigrate_fixture")
	documents := []struct {
		collection Collection
		id         byte
		fields     bson.M
	}{
		{migrations, 1, bson.M{"lastRun": "1795287113610-normalize_isrcs.js"}},
		{Users, 1, bson.M{"username": "Synthetic", "spotifyId": "fixture-user", "tracks": bson.A{}}},
		{Listens, 2, listenFixture()},
		{SpotifyUsages, 3, bson.M{"hour": testDate}},
		{Imports, 4, bson.M{"user": testOwner, "type": "privacy", "status": "waiting", "slowdownMs": 15187.5,
			"metadata": bson.A{"/tmp/imports/fixture"}}},
		{ISRCMergeJobs, 5, bson.M{"startedBy": testOwner, "slowdownMs": 5062.5}},
	}
	for _, row := range documents {
		if _, err := db.Collection(string(row.collection)).InsertOne(ctx, document(t, row.id, row.fields)); err != nil {
			t.Fatal(err)
		}
	}
	usage := db.Collection(string(SpotifyUsages))
	if _, err := usage.Indexes().CreateOne(ctx, mongo.IndexModel{
		Keys:    bson.D{{Key: "hour", Value: 1}},
		Options: options.Index().SetExpireAfterSeconds(91 * 24 * 60 * 60),
	}); err != nil {
		t.Fatal(err)
	}
	// An existing empty collection must retain its UUID and exact zero count.
	if err := db.CreateCollection(ctx, string(SpotifyLimitEvents)); err != nil {
		t.Fatal(err)
	}

	source := NewMongoSource(db)
	sink := &fixtureSink{}
	report, err := Run(ctx, source, sink, Options{BatchRows: 1})
	if err != nil || !report.Validated || report.Source.Edition != Hanuta ||
		report.Source.Counts[SpotifyUsages] != 1 || report.Source.CollectionUUIDs[SpotifyLimitEvents] == "" ||
		report.Source.Counts[SpotifyLimitEvents] != 0 {
		t.Fatalf("MongoDB 4.4 migration: validated=%v, source=%+v, err=%v", report.Validated, report.Source, err)
	}
	imp := sink.rows[Imports]["000000000000000000000004"].(*Import)
	job := sink.rows[ISRCMergeJobs]["000000000000000000000005"].(*ISRCMergeJob)
	if imp.SlowdownMS == nil || *imp.SlowdownMS != 15187.5 || job.SlowdownMS == nil || *job.SlowdownMS != 5062.5 {
		t.Fatal("fractional source delays did not reach the sink")
	}
}

func dockerOutput(t *testing.T, ctx context.Context, args ...string) string {
	t.Helper()
	command := exec.CommandContext(ctx, "docker", args...)
	var diagnostics bytes.Buffer
	command.Stderr = &diagnostics
	// A cold runner prints pull progress to stderr before the container ID.
	output, err := command.Output()
	if err != nil {
		t.Fatalf("docker %s: %v\n%s%s", args[0], err, output, diagnostics.String())
	}
	return strings.TrimSpace(string(output))
}
