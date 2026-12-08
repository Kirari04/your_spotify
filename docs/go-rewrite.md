# Deployment and configuration

One Go process serves the dashboard, ConnectRPC, and Spotify callbacks on the same origin. The running image uses a local volume at `/data` for SQLite and retained history uploads.

## Environment variables

| Variable | Purpose |
| --- | --- |
| `PUBLIC_URL` | Browser and Spotify origin, such as `https://spotify.example.org`. Defaults to `http://127.0.0.1:8080`. |
| `SPOTIFY_PUBLIC`, `SPOTIFY_SECRET` | Client ID and secret for the Spotify application. |
| `TIMEZONE` | Instance default when an account has no timezone preference. Defaults to `Europe/Paris`. |
| `DISABLE_POLLING` | Pauses Spotify collection when set to `true`. |
| `DISABLE_MUSICBRAINZ` | Pauses MusicBrainz lookups when set to `true`. |
| `PROMETHEUS_USERNAME`, `PROMETHEUS_PASSWORD` | Enables the authenticated `/metrics` endpoint when both are set. |
| `DATA_DIR` | Application data directory when running the binary directly. Defaults to `/data`. |
| `LISTEN_ADDR` | HTTP bind address when running the binary directly. Defaults to `:8080`. |

## Reverse proxy

Set `PUBLIC_URL` to the HTTPS origin and register `<PUBLIC_URL>/oauth/spotify/callback` in your Spotify application. Forward all paths, including `/api/`, `/oauth/`, and `/assets/`, to the same YourSpotify service on port 8080.

Configure your proxy's request body limit to accommodate the [history exports](./imports.md) you upload.

:::tabs
== Proxy on the host

Forward to `127.0.0.1:8080` using the default Compose port binding. This Nginx example uses TLS on the Docker host.

<<< ./nginx-example.conf{nginx} [Nginx configuration]

== Proxy in a container

Connect the proxy to the same Docker network as YourSpotify and forward requests to `http://app:8080`. Set `PUBLIC_URL` to the external HTTPS origin your proxy serves.

:::

For remote access over SSH, forward your local port 8080 to port 8080 on the host and use the loopback origin and Spotify callback from the [installation guide](./installation.md#configure-spotify).

## Build the container from source

From the repository root, run the build with Docker Compose.

```bash [Docker Compose]
docker compose -f docker-compose-prod.yml up -d --build
```

## MongoDB migration rehearsal

See [Switching from the original YourSpotify](./migration.md#mongodb-migration-rehearsal) for supported schemas, a rehearsal, and the final cutover.

## Backup and rollback

See [Back up and update](./backup.md) for SQLite snapshots, full volume backups, updates, and rollback to MongoDB.
