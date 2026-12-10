# Deployment and configuration

This page covers settings and advanced setups. For a first installation, follow [Install YourSpotify](./installation.md) instead.

YourSpotify is one program in one container. It serves the dashboard and saves plays and settings in a SQLite database. The database and uploaded history files live in `/data` inside the container, which the example Compose file keeps in the `yourspotify-data` [volume](./glossary.md#volume). Use a local disk for that volume.

## Environment variables

Set these in the `.env` file next to `compose.yml`, then run `docker compose up -d` to apply changes. Most installations only need the first three.

| Variable | Purpose |
| --- | --- |
| `PUBLIC_URL` | The address you open in your browser, such as `https://spotify.example.org`, without a trailing `/`. Spotify sends you back to this address after sign-in. Defaults to `http://127.0.0.1:8080`. |
| `SPOTIFY_PUBLIC`, `SPOTIFY_SECRET` | Client ID and client secret of your [Spotify app](./installation.md#step-3-create-a-spotify-app). |
| `TIMEZONE` | Default timezone for accounts that haven't chosen one in **Settings → Statistics**, as a [tz database name](https://en.wikipedia.org/wiki/List_of_tz_database_time_zones) such as `America/New_York`. Defaults to `Europe/Paris`. |
| `DISABLE_POLLING` | Stops recording new plays from Spotify when set to `true`. |
| `DISABLE_MUSICBRAINZ` | Stops looking up genres on MusicBrainz when set to `true`. |
| `DISABLE_UPDATE_CHECK` | Stops asking GitHub for the newest release when set to `true`. The check runs twice a day and sends nothing about the instance. |
| `PROMETHEUS_USERNAME`, `PROMETHEUS_PASSWORD` | Enables the authenticated `/metrics` endpoint when both are set. |
| `DATA_DIR` | Application data directory when running the binary directly. Defaults to `/data`. |
| `LISTEN_ADDR` | HTTP bind address when running the binary directly. Defaults to `:8080`. |

## Spotify connection metrics

The authenticated `/metrics` endpoint exposes two Prometheus gauges for Spotify connections.

| Metric | What it counts |
| --- | --- |
| `yourspotify_spotify_accounts_reauth_due` | Accounts within 14 days of estimated expiry or past that estimate. The count uses the stored authorization date and excludes accounts already marked as requiring a sign-in. |
| `yourspotify_spotify_accounts_reauth_required` | Accounts that YourSpotify has marked as needing a new Spotify sign-in before it can collect plays again. |

Both counts cover the entire instance and have no account labels. The `/healthz` endpoint reports whether the HTTP server is running.

## Reset a password from the command line

If nobody can log in to the admin panel, for example because the only administrator forgot their password while Spotify blocks the server, reset the password with the `reset-password` command. It works without Spotify and keeps the account's role and Spotify connection. It needs the same data volume as the app and its application lock, so stop the app first. Run it in the folder that contains your `compose.yml`:

```bash [Docker Compose]
docker compose stop app
docker compose run --rm app reset-password
docker compose start app
```

The command asks you to search by display name or username and lists the matching accounts with their username and role. Accounts with the same display name also show their Spotify username. Type the number of the account and confirm. An account that has never used [password sign-in](./dashboard.md#password-sign-in) needs a username first: press <kbd>Enter</kbd> to accept the suggestion in brackets or type another. Then enter the new password twice; it is not shown as you type. The account is signed out everywhere, and its reset links stop working.

To skip the search, pass the account's username, as in `docker compose run --rm app reset-password --username alice`. When running the binary directly, stop the server and use the same `--data-dir` or `DATA_DIR` as the server.

## Reverse proxy

A [reverse proxy](./glossary.md#reverse-proxy) lets you open YourSpotify at your own domain over HTTPS. You need a domain name pointing to your server and a web server such as Nginx or Caddy with a TLS certificate. Visitors open the HTTPS address and the proxy forwards those requests to YourSpotify.

Set `PUBLIC_URL` to the HTTPS origin and register `<PUBLIC_URL>/oauth/spotify/callback` in your Spotify application. Forward all paths, including `/api/`, `/oauth/`, and `/assets/`, to the same YourSpotify service on port 8080.

[History exports](./imports.md) upload in requests of at most 512 KiB. Allow `HEAD` and `PATCH` under `/api/history-import/upload/tus/` and set your proxy's request body limit to at least 512 KiB for the default chunk size. The browser tries smaller chunks if the proxy returns HTTP 413.

:::tabs
== Proxy on the host

Forward to `127.0.0.1:8080` using the default Compose port binding. This Nginx example uses TLS on the Docker host.

<<< ./nginx-example.conf{nginx} [Nginx configuration]

== Proxy in a container

Connect the proxy to the same Docker network as YourSpotify and forward requests to `http://app:8080`. Set `PUBLIC_URL` to the external HTTPS origin your proxy serves.

:::

If only you need access, an [SSH tunnel](./installation.md#step-2-choose-how-you-will-open-yourspotify) avoids the need for a domain and proxy.

## Build the container from source

The published image supports x86-64 processors. On a 64-bit ARM machine, build the image on the computer that will run it. Docker can build directly from the repository.

```bash [Terminal]
docker build --tag yourspotify:local https://github.com/Kirari04/your_spotify.git#main
```

Add `YOURSPOTIFY_IMAGE=yourspotify:local` to the `.env` file in the [installation guide](./installation.md#step-4-create-the-files), then continue with [starting YourSpotify](./installation.md#step-5-start-yourspotify). To update, run the build command again before `docker compose up -d`.

From a clone of the repository, `make up` builds the image and starts it in the foreground with the `.env` file in the repository root.

## MongoDB migration rehearsal

See [Switching from the original YourSpotify](./migration.md#mongodb-migration-rehearsal) for supported schemas, a rehearsal, and the final cutover.

## Backup and rollback

See [Back up and update](./backup.md) for SQLite snapshots, full volume backups, updates, and rollback to MongoDB.
