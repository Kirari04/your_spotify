# <img src="web/public/logo.svg" alt="" width="32" height="32"> Your Spotify

[![CI and publish](https://github.com/Kirari04/your_spotify/actions/workflows/ci.yml/badge.svg?branch=main)](https://github.com/Kirari04/your_spotify/actions/workflows/ci.yml) [![Latest release](https://img.shields.io/github/v/release/Kirari04/your_spotify?label=release)](https://github.com/Kirari04/your_spotify/releases/latest) [![Docker image](https://img.shields.io/badge/Docker%20image-GHCR-2496ED?logo=docker&logoColor=white)](https://github.com/Kirari04/your_spotify/pkgs/container/your_spotify)

YourSpotify is a self-hosted dashboard that records your Spotify listening history and turns it into stats, insights, and yearly recaps.

![YourSpotify dashboard in dark mode showing listening stats, top songs, and a listening activity heatmap](docs/public/screenshots/overview-dark.png)

This project is a fork and Go/Vue rewrite of [Yooooomi’s original YourSpotify](https://github.com/Yooooomi/your_spotify), where upstream development has stalled. It builds on [TheTastyHanuta’s fork](https://github.com/TheTastyHanuta/your_spotify), carrying forward listening insights, yearly recaps, and track deduplication by ISRC.

The rewrite runs in one container and averaged 50 MiB of RAM in a homelab test, about 90% less than upstream 1.20.0. [Resource usage charts](https://kirari04.github.io/your_spotify/about.html#resource-usage)

## Quick start

1. Use a Spotify Premium account to create a Web API app in the [Spotify Developer Dashboard](https://developer.spotify.com/dashboard). Register `http://127.0.0.1:8080/oauth/spotify/callback` as its redirect URI.
2. With Docker Compose installed, save this as `compose.yml` and replace the placeholders with your app’s Client ID and Client Secret.

   ```yaml
   services:
     app:
       image: ghcr.io/kirari04/your_spotify:latest
       environment:
         SPOTIFY_PUBLIC: "your_client_id"
         SPOTIFY_SECRET: "your_client_secret"
       ports:
         - "8080:8080"
       volumes:
         - yourspotify-data:/data

   volumes:
     yourspotify-data:
   ```

3. Run `docker compose up -d` in that folder, then open [http://127.0.0.1:8080](http://127.0.0.1:8080) and sign in with Spotify.

## Documentation

For detailed setup instructions, see the [installation guide](https://kirari04.github.io/your_spotify/installation.html).

[Contributing](CONTRIBUTING.md) · [GPL-3.0 license](LICENSE)
