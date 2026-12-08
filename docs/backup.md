# Back up and update

## Back up the data volume

Stop the app before copying the entire data volume so the SQLite database and retained history uploads come from the same point in time. With the example Compose file, copy `/data` from the stopped container to a new local directory.

```bash [Docker Compose]
docker compose stop app
docker compose cp app:/data ./yourspotify-data-backup
docker compose start app
```

Store the backup with the same access controls as the running volume because it contains Spotify account grants and listening history. Test restoration on a separate volume. Restore the complete contents to `/data` before starting the app and preserve the original file ownership and permissions.

For a database-only backup while YourSpotify is running, run `yourspotify backup DESTINATION` with a new filename on a mounted backup filesystem. The command creates a consistent SQLite snapshot. Use a full volume backup to also preserve retained uploads.

## Update with Docker Compose

After backing up the volume, pull the image and recreate the container.

```bash [Docker Compose]
docker compose pull
docker compose up -d
```

The app applies pending SQLite migrations on startup.

## Rollback to MongoDB

After a [migration](./migration.md), you can switch back by stopping the Go container and restarting the previous deployment with its original proxy configuration and MongoDB volume. Preserve the SQLite volume and its backups. Listens collected after the switch remain in SQLite and require a separate transfer to be present in MongoDB.
