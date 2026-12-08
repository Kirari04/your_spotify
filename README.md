# <img src="web/public/logo.svg" alt="" width="32" height="32"> Your Spotify

[![CI and publish](https://github.com/Kirari04/your_spotify/actions/workflows/ci.yml/badge.svg?branch=main)](https://github.com/Kirari04/your_spotify/actions/workflows/ci.yml)

YourSpotify is a self-hosted dashboard that records your Spotify listening history and turns it into stats, insights, and yearly recaps.

![YourSpotify dashboard in dark mode showing listening stats, top songs, and a listening activity heatmap](docs/public/screenshots/overview-dark.png)

This project is a fork and Go/Vue rewrite of [Yooooomi’s original YourSpotify](https://github.com/Yooooomi/your_spotify), where upstream development has stalled. It builds on [TheTastyHanuta’s fork](https://github.com/TheTastyHanuta/your_spotify), carrying forward listening insights, yearly recaps, and track deduplication by ISRC.

## About 90% less RAM, one container

One Go process serves the dashboard and API, collects listens, and stores history in SQLite. In a homelab deployment, the rewrite averaged **about 50 MiB of RAM** compared with **474 MiB** for upstream 1.20.0. Active database files were **about 79% smaller** than upstream’s MongoDB files. [Resource usage charts](https://kirari04.github.io/your_spotify/about.html#resource-usage)

[Documentation](https://kirari04.github.io/your_spotify/) · [Install with Docker Compose](https://kirari04.github.io/your_spotify/installation.html) · [Screenshots](https://kirari04.github.io/your_spotify/screenshots.html) · [Migrate from MongoDB](https://kirari04.github.io/your_spotify/migration.html)

[Contributing](CONTRIBUTING.md) · [GPL-3.0 license](LICENSE)
