# Install with Docker Compose

Install Docker with the [Compose plugin](https://docs.docker.com/compose/install/). To run the app directly from source, see [Local installation without Docker](./local-installation.md).

## Configure Spotify

Create an application with Web API access in the [Spotify developer dashboard](https://developer.spotify.com/dashboard) and copy its client ID and secret. Choose how you will reach YourSpotify, then register the exact redirect URI in the Spotify application settings.

:::tabs
== Local access

| Setting | Value |
| --- | --- |
| `PUBLIC_URL` | `http://127.0.0.1:8080` |
| Spotify redirect URI | `http://127.0.0.1:8080/oauth/spotify/callback` |

== Remote access

Replace `stats.example.com` with the HTTPS hostname of your [reverse proxy](./go-rewrite.md#reverse-proxy).

| Setting | Example |
| --- | --- |
| `PUBLIC_URL` | `https://stats.example.com` |
| Spotify redirect URI | `https://stats.example.com/oauth/spotify/callback` |

:::

For a Spotify app in development mode, check Spotify's [quota requirements and account allowlist](https://developer.spotify.com/documentation/web-api/concepts/quota-modes).

## Start YourSpotify

1. Save [docker-compose-example.yml](https://raw.githubusercontent.com/Kirari04/your_spotify/main/docker-compose-example.yml) as `compose.yml`.
2. In the same directory, create a `.env` file with your Spotify credentials and the origin chosen above.

   ```dotenv [.env]
   SPOTIFY_PUBLIC=your_spotify_client_id
   SPOTIFY_SECRET=your_spotify_client_secret
   PUBLIC_URL=http://127.0.0.1:8080
   ```

3. Run `docker compose up -d`.
4. Open `PUBLIC_URL` in your browser and sign in. The first account becomes the administrator. Play a song in Spotify and check **History**.

The Compose file binds port 8080 to loopback and keeps SQLite and retained uploads in the `yourspotify-data` volume. Use a local filesystem for this volume. To bring in older plays, [import your Spotify data export](./imports.md).
