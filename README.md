# <img src="web/public/logo.svg" alt="" width="32" height="32"> Your Spotify

[![CI and publish](https://github.com/Kirari04/your_spotify/actions/workflows/ci.yml/badge.svg?branch=main)](https://github.com/Kirari04/your_spotify/actions/workflows/ci.yml)

YourSpotify is a self-hosted dashboard that records your Spotify listening history and turns it into stats, insights, and yearly recaps.

![YourSpotify dashboard in dark mode showing listening stats, top songs, and a listening activity heatmap](docs/public/screenshots/overview-dark.png)

This project is a fork and Go/Vue rewrite of [Yooooomi’s original YourSpotify](https://github.com/Yooooomi/your_spotify), where upstream development has stalled. It builds on [TheTastyHanuta’s fork](https://github.com/TheTastyHanuta/your_spotify), carrying forward listening insights, yearly recaps, and track deduplication by ISRC.

## Quick start

1. Use a Spotify Premium account to create a Web API app in the [Spotify Developer Dashboard](https://developer.spotify.com/dashboard). Register `http://127.0.0.1:8080/oauth/spotify/callback` as its redirect URI.
2. With Docker Compose installed, save this as `compose.yml`.

   ```yaml
   services:
     app:
       image: ghcr.io/kirari04/your_spotify:latest
       env_file: .env
       ports:
         - "127.0.0.1:8080:8080"
       volumes:
         - yourspotify-data:/data

   volumes:
     yourspotify-data:
   ```

3. Create `.env` next to `compose.yml` and fill in your app’s Client ID and Client Secret.

   ```dotenv
   SPOTIFY_PUBLIC=your_client_id
   SPOTIFY_SECRET=your_client_secret
   ```

4. Run `docker compose up -d` in that folder, then open [http://127.0.0.1:8080](http://127.0.0.1:8080) and sign in with Spotify.

## About 90% less RAM, one container

One Go process serves the dashboard and API, collects listens, and stores history in SQLite. In a homelab deployment, the rewrite averaged **about 50 MiB of RAM** compared with **474 MiB** for upstream 1.20.0. Active database files were **about 79% smaller** than upstream’s MongoDB files. [Resource usage charts](https://kirari04.github.io/your_spotify/about.html#resource-usage)

[Documentation](https://kirari04.github.io/your_spotify/) · [Install with Docker Compose](https://kirari04.github.io/your_spotify/installation.html) · [Screenshots](https://kirari04.github.io/your_spotify/screenshots.html) · [Migrate from MongoDB](https://kirari04.github.io/your_spotify/migration.html)

[Contributing](CONTRIBUTING.md) · [GPL-3.0 license](LICENSE)
