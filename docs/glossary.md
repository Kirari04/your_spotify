# Glossary

Plain explanations of terms used in this documentation.

### Administrator

The first person to sign in to a new YourSpotify installation. Administrators manage accounts, registrations, Spotify request limits and other settings for everyone in the [admin panel](./dashboard.md#admin-panel).

### Client ID and client secret

The two values that identify your [Spotify app](#spotify-app). YourSpotify reads them from `SPOTIFY_PUBLIC` and `SPOTIFY_SECRET`. The client ID isn't secret. The client secret works like a password, so keep it private.

### Container

A packaged, isolated copy of an app with everything it needs to run. YourSpotify runs as one Docker container named `app`.

### Development mode

The state of every new [Spotify app](#spotify-app). Up to 5 Spotify accounts can use it, each one added under **Users Management**, and the account that owns the app needs Spotify Premium. See Spotify's [quota modes](https://developer.spotify.com/documentation/web-api/concepts/quota-modes).

### Docker and Docker Compose

Docker runs [containers](#container). Docker Compose starts them from a settings file, `compose.yml`, with commands such as `docker compose up -d`. See [Install YourSpotify](./installation.md#step-1-install-docker).

### `.env` file

A text file next to `compose.yml` that holds your settings, one `NAME=value` per line. Compose reads it automatically. See [Configuration](./go-rewrite.md#environment-variables).

### Environment variable

A named setting passed to an app when it starts, such as `PUBLIC_URL`. With Compose you set them in the [`.env` file](#env-file).

### Image

The downloadable template a [container](#container) is created from. YourSpotify's image is `ghcr.io/kirari04/your_spotify`. Updating means downloading a newer image.

### Import

Adding plays from a Spotify data export to your history. See [Import your listening history](./imports.md).

### Loopback address (127.0.0.1)

An address that always means "this computer". `http://127.0.0.1:8080` only opens YourSpotify on the computer it runs on, or through an [SSH tunnel](#ssh-tunnel). Spotify accepts `127.0.0.1` in redirect URIs but not the name `localhost`.

### Polling

Asking Spotify at regular intervals which songs you played recently. YourSpotify checks every 2 minutes while you are listening and every 10 minutes when you aren't. It requests up to 50 recent plays each time.

### Port

A number that tells a computer which program should receive a connection. YourSpotify listens on port `8080`.

### `PUBLIC_URL`

The exact address you type into your browser to open YourSpotify, such as `http://127.0.0.1:8080` or `https://stats.example.com`. It has no path and no trailing `/`.

### Redirect URI

The address Spotify sends your browser back to after you sign in. For YourSpotify it is always [`PUBLIC_URL`](#public-url) followed by `/oauth/spotify/callback`, and it must be registered in your [Spotify app](#spotify-app) exactly.

### Reverse proxy

A web server, such as Nginx or Caddy, that receives visitors at your domain, provides HTTPS, and passes requests on to YourSpotify. You need one to open YourSpotify at your own domain. See [Reverse proxy](./go-rewrite.md#reverse-proxy).

### Self-hosting

Running software on a computer you control instead of using someone else's website. Your data stays on that computer.

### Spotify app

A registration in the [Spotify developer dashboard](https://developer.spotify.com/dashboard) that lets YourSpotify use the Spotify Web API on your behalf. Creating one is free. See [step 3 of the installation](./installation.md#step-3-create-a-spotify-app).

### SQLite

The database YourSpotify uses. It is a single file on the [data volume](#volume) and needs no separate database server.

### SSH tunnel

A secure connection that makes a port on a remote server reachable on your own computer. `ssh -L 8080:127.0.0.1:8080 you@your-server` lets you open the server's YourSpotify at `http://127.0.0.1:8080`.

### Volume

Storage that Docker keeps outside the container, so your data survives updates and restarts. YourSpotify keeps its database and uploaded imports in the `yourspotify-data` volume, mounted at `/data`. Removing the volume deletes your history.
