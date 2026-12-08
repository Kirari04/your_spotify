# Back up and update

YourSpotify keeps the history it has recorded in one Docker [volume](./glossary.md#volume). A fresh installation can collect recent plays and import an export from Spotify. A backup also preserves your settings and any history you already collected or imported. Back up regularly and before every update.

Run the commands on this page in the folder that contains your `compose.yml`.

::: danger Keep the volume when stopping
`docker compose down` keeps your data, but `docker compose down -v` deletes the volume and your history with it. Don't use `-v` unless you mean to start over.
:::

## Back up the data volume

Stop the app before copying the entire data volume so the SQLite database and retained history uploads come from the same point in time. With the example Compose file, copy `/data` from the stopped container to a new local directory.

```bash [Docker Compose]
docker compose stop app
docker compose cp app:/data ./yourspotify-data-backup
docker compose start app
```

Copy the backup folder to another disk or computer. Store it with the same access controls as the running volume because it contains Spotify account grants and listening history. Test restoration on a separate volume. Restore the complete contents to `/data` before starting the app and preserve the original file ownership and permissions.

For a database-only backup while YourSpotify is running, run `yourspotify backup DESTINATION` with a new filename on a mounted backup filesystem. The command creates a consistent SQLite snapshot. Use a full volume backup to also preserve retained uploads.

## Update with Docker Compose

Updates bring fixes and new features. Check the [release notes](https://github.com/Kirari04/your_spotify/releases) for anything you need to do, back up the volume, then download the new image and recreate the container.

```bash [Docker Compose]
docker compose pull
docker compose up -d
```

The app applies pending SQLite migrations on startup. Your history and settings are kept. If you [built the image yourself](./go-rewrite.md#build-the-container-from-source), rebuild it instead of running `docker compose pull`.

## Rollback to MongoDB

After a [migration](./migration.md), you can switch back by stopping the Go container and restarting the previous deployment with its original proxy configuration and MongoDB volume. Preserve the SQLite volume and its backups. Listens collected after the switch remain in SQLite and require a separate transfer to be present in MongoDB.
