package main

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"time"

	"github.com/Kirari04/your_spotify/internal/application"
	"github.com/Kirari04/your_spotify/internal/migrationdb"
	"github.com/Kirari04/your_spotify/internal/mongomigrate"
	"github.com/Kirari04/your_spotify/internal/storage"
	"github.com/spf13/cobra"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"
)

func migrateMongoCommand(dataDirectory *string) *cobra.Command {
	var database, uploads string
	var batchSize int
	command := &cobra.Command{
		Use:   "migrate-mongo",
		Short: "Copy a frozen legacy MongoDB backup into SQLite",
		Long:  "Read a frozen legacy MongoDB backup using MONGO_ENDPOINT. Use an isolated restore with its TTL monitor disabled and keep the restore unchanged across retries.",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			ctx := cmd.Context()
			endpoint := os.Getenv("MONGO_ENDPOINT")
			if endpoint == "" {
				return errors.New("set MONGO_ENDPOINT to the frozen MongoDB copy")
			}
			if database == "" {
				return errors.New("set --mongo-db to the source database name")
			}
			mongoOptions := options.Client().ApplyURI(endpoint).SetServerSelectionTimeout(10 * time.Second)
			client, err := mongo.Connect(mongoOptions)
			if err != nil {
				return errors.New("could not initialize MongoDB connection from MONGO_ENDPOINT")
			}
			defer func() {
				deadline, cancel := context.WithTimeout(context.Background(), 5*time.Second)
				defer cancel()
				_ = client.Disconnect(deadline)
			}()
			pingContext, cancelPing := context.WithTimeout(ctx, 10*time.Second)
			err = client.Ping(pingContext, nil)
			cancelPing()
			if err != nil {
				return errors.New("could not connect to the frozen MongoDB copy")
			}
			if err := os.MkdirAll(*dataDirectory, 0700); err != nil {
				return fmt.Errorf("prepare data directory: %w", err)
			}
			path := filepath.Join(*dataDirectory, application.DatabaseName)
			release, err := storage.LockApplication(ctx, path)
			if err != nil {
				return err
			}
			defer release()
			db, err := storage.Open(ctx, path)
			if err != nil {
				return err
			}
			defer db.Close()
			sink, err := migrationdb.New(db, migrationdb.Options{
				UploadSourceRoot: uploads, UploadDestinationRoot: filepath.Join(*dataDirectory, "imports"),
			})
			if err != nil {
				return err
			}
			report, err := mongomigrate.Run(ctx, mongomigrate.NewMongoSource(client.Database(database)), sink, mongomigrate.Options{BatchRows: batchSize})
			if errors.Is(err, migrationdb.ErrComplete) {
				fmt.Fprintln(cmd.OutOrStdout(), "SQLite already contains a validated MongoDB migration.")
				return nil
			}
			if err != nil {
				return err
			}
			destinationIssues := map[mongomigrate.IssueCode]int64{}
			if err := sink.VisitIssues(ctx, func(code mongomigrate.IssueCode, _ mongomigrate.Issue) error {
				destinationIssues[code]++
				return nil
			}); err != nil {
				return fmt.Errorf("read validated migration issues: %w", err)
			}
			fmt.Fprintf(cmd.OutOrStdout(), "Validated %s migration of %d accounts and %d listens.\n",
				report.Source.Edition, report.Expected.Counts[mongomigrate.Users], report.Expected.Counts[mongomigrate.Listens])
			for _, code := range slices.Sorted(maps.Keys(report.Issues)) {
				fmt.Fprintf(cmd.OutOrStdout(), "Source issue %s: %d\n", code, report.Issues[code].Count)
			}
			for _, code := range slices.Sorted(maps.Keys(destinationIssues)) {
				fmt.Fprintf(cmd.OutOrStdout(), "Destination issue %s: %d\n", code, destinationIssues[code])
			}
			return nil
		},
	}
	command.Flags().StringVar(&database, "mongo-db", "your_spotify", "Database within the frozen MongoDB copy")
	command.Flags().StringVar(&uploads, "legacy-uploads", "", "Path to a frozen copy of legacy /tmp/imports")
	command.Flags().IntVar(&batchSize, "batch-rows", 250, "Maximum source rows per transaction")
	return command
}
