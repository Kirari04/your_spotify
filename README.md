[![CI and publish](https://github.com/Kirari04/your_spotify/actions/workflows/ci.yml/badge.svg?branch=main)](https://github.com/Kirari04/your_spotify/actions/workflows/ci.yml)

<p align='center'>
  <img width="100%" src="docs/screenshots/overview-dark.png" alt="Overview in dark mode for this year, showing listening totals compared with last year, listening over time, top songs and top artists">
</p>
<p align="center">
  <sub>Overview <a href="#screenshots">More screenshots</a></sub>
</p>

# Your Spotify

**YourSpotify** is a self-hosted application that tracks what you listen to and gives you a dashboard to explore statistics about it.
One Go process collects Spotify listens, stores them in SQLite, and serves the Vue dashboard.

> **This fork** builds on [TheTastyHanuta/your_spotify](https://github.com/TheTastyHanuta/your_spotify), a fork of [Yooooomi/your_spotify](https://github.com/Yooooomi/your_spotify). Coming from the original project? See [Switching from the original YourSpotify](#switching-from-the-original-yourspotify). This fork adds:
>
> - **Complete redesign** - a consistent layout on every page, page colors taken from album and artist artwork, dark and light themes, clearer statistics with comparisons to the previous period and a layout that works on tablets and phones
> - **New insight pages** - **Taste** (genres, release years and decades, your musical age over time), **Habits** (streaks, a listening calendar, time of day, longest listening sessions, how you get hooked on songs), **Discoveries** (new artists and songs, comebacks, hooked songs and artists you dove into), **Your story** (forgotten favorites, eras, evergreen songs, your hooks over the years) and **On this day**. They replace upstream's "All stats" page
> - **Recap** - a yearly summary compared with the previous year, with a shareable image
> - **Playlists from insights** - lists like hooked songs, forgotten favorites and evergreen songs can be saved as a Spotify playlist
> - **Track deduplication by ISRC** - different releases of the same song (single, album, remaster) count as one song with a combined listen history. Older history is merged from the admin settings, with a preview first
> - **Multi-artist support** - every credited artist is shown and artists you only heard as a featured artist get their own page and appear in search
> - **Listened album context** - track and history views show which album version you actually played a song from
> - **Remove wrong listens** - take a listen out of your statistics, for example a song Spotify recorded although you skipped it right away, with Undo and a list in the settings to restore it later
> - **Genres from MusicBrainz** - Spotify no longer returns genres to new apps, so the server looks them up on [MusicBrainz](https://musicbrainz.org) in the background. Genres Spotify returned before are kept
> - **Spotify rate limit handling** - a daily request budget keeps imports and the duplicate song lookup from using up Spotify's daily limit, and spacing between Spotify requests makes bans less likely. If Spotify does ban the app for a while, imports pause and continue on their own afterwards, logins tell you until when instead of hanging, every page shows the ban and your stats stay usable
> - **Spotify API usage** - administrators see in **Settings → Spotify API** how many requests the server sent to Spotify per hour, day and week, what sent them and whether Spotify rate limited any of them, with a list of recent rate limits: when, what triggered them, how long Spotify blocked the app and how many requests came before
> - **Better Spotify auth handling** - when Spotify revokes your access, the app asks you to log in again instead of silently stopping to record
> - **More reliable imports** - imports no longer drop listens, resume from the right place after a failure and keep their uploaded files across updates, so a failed import can still be retried
> - **Single-container deployment** - a non-root Go server runs the collector and API and serves the compiled dashboard. SQLite and uploaded history use one local data volume
> - Many smaller fixes, for example to infinite scroll, the album page and search
>
> This is a personal fork, not affiliated with or supported by the upstream project. It comes with **no warranty**: back up your database before upgrading and use it at your own risk.

## Screenshots

The screenshots show a made-up listening history built from real songs and artists. Click an image to view it at full size.

| Habits · light theme                                                                                                                                                                      | Taste · dark theme                                                                                                                                        |
| ----------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | --------------------------------------------------------------------------------------------------------------------------------------------------------- |
| [![Habits in light mode with streaks, a listening calendar, a weekday and hour heatmap and artists by time of day](docs/screenshots/habits-light.png)](docs/screenshots/habits-light.png) | [![Taste in dark mode with musical age, genres and the most played release years](docs/screenshots/taste-dark.png)](docs/screenshots/taste-dark.png)      |
| **Discoveries · dark theme**                                                                                                                                                              | **Your story · light theme**                                                                                                                              |
| [![Discoveries in dark mode with new artists and new songs of this year](docs/screenshots/discoveries-dark.png)](docs/screenshots/discoveries-dark.png)                                   | [![Your story in light mode with forgotten favorite songs and artists](docs/screenshots/story-light.png)](docs/screenshots/story-light.png)               |
| **Recap · dark theme**                                                                                                                                                                    | **Song page · light theme**                                                                                                                               |
| [![Recap of 2025 in dark mode with numbers compared with 2024 and the top songs, artists and albums](docs/screenshots/recap-dark.png)](docs/screenshots/recap-dark.png)                   | [![A song page in light mode with plays per month and when the song got you hooked](docs/screenshots/song-light.png)](docs/screenshots/song-light.png)    |
| **Artist page · dark theme**                                                                                                                                                              | **Song charts · light theme**                                                                                                                             |
| [![An artist page in dark mode with genres, plays per month and the most played songs and albums](docs/screenshots/artist-dark.png)](docs/screenshots/artist-dark.png)                    | [![Song rankings in light mode with play counts, listening time and album details](docs/screenshots/charts-light.png)](docs/screenshots/charts-light.png) |

On phones, the dashboard switches to a single column with navigation along the bottom:

<p align="center">
  <a href="docs/screenshots/recap-mobile.png"><img width="280" src="docs/screenshots/recap-mobile.png" alt="Recap on a phone in dark mode, showing the top artist of the year and numbers compared with the year before"></a>
  &nbsp;
  <a href="docs/screenshots/artist-mobile.png"><img width="280" src="docs/screenshots/artist-mobile.png" alt="An artist page on a phone in light mode, showing play statistics and plays per month"></a>
</p>

## Installation

1. Create a Spotify application in the [Spotify developer dashboard](https://developer.spotify.com/dashboard) with Web API access. Copy its client ID and secret.
2. Choose a public origin. Use `http://127.0.0.1:8080` for local access or the HTTPS origin of a reverse proxy. Register that origin followed by `/oauth/spotify/callback` as the exact Spotify redirect URI.
3. Save [docker-compose-example.yml](docker-compose-example.yml) as `compose.yml`. Set `SPOTIFY_PUBLIC`, `SPOTIFY_SECRET` and `PUBLIC_URL` in the environment or a local `.env` file.
4. Run `docker compose up -d` and log in at `PUBLIC_URL`. The first account becomes the administrator. Check **History** after playing music in Spotify.

The compose file binds the port on loopback. A proxy installed on the host can forward to port 8080. For a containerized proxy, connect it to the app network and forward all paths to the app's port 8080. A remote browser can also use an SSH local port forward to 8080 with the loopback redirect URI.

Use a local filesystem for the named data volume. See [deployment and configuration](docs/go-rewrite.md#go-and-vue-deployment) for environment variables, proxy setup, and backup instructions. See [local installation](LOCAL_INSTALL.md) for running without Docker.

## Importing past history

Spotify's recently played API supplies recent tracks. For older listens, request a data export on [Spotify's privacy page](https://www.spotify.com/account/privacy/) and open **Settings → Imports**.

| Export | Files to upload |
| --- | --- |
| Extended streaming history | `Streaming_History_Audio_YYYY-YYYY_X.json` |
| Account data | `StreamingHistory_music_X.json` |

Choose your export type and upload up to 50 audio history files, each up to 20 MiB. Imports wait during Spotify rate limits or daily budget exhaustion and resume using persisted progress. A revoked Spotify grant pauses collection and imports until you reconnect.

Use **Pause** to hold an import, **Resume** or **Retry** to continue it, and **Clear** to delete its retained files. SQLite and retained uploads live on the same data volume.

## Updating

Back up the application volume as described in the [backup and rollback guide](docs/go-rewrite.md#backup-and-rollback), then run `docker compose pull` and `docker compose up -d`. The app applies pending SQLite migrations on startup.

## Switching from the original YourSpotify

Run the [MongoDB migration rehearsal](docs/go-rewrite.md#mongodb-migration-rehearsal) against a frozen backup. The migration supports the original upstream `1.20.0` schema and the adopted Hanuta schema used by `f75b0d3` and `1.20.2`.

For older deployment layouts such as linuxserver.io, back up the underlying MongoDB database first. Use its restored database as the source for `migrate-mongo`. Keep the old image, compose configuration, and MongoDB volume for rollback.

## Using the dashboard

Browse **History**, rankings, item details, and listening insights. In **Settings → Statistics**, choose a timezone, date format, week start, and ranking metric. Manage sharing and Spotify sign-in under **Account**. Administrators can control registrations, affinity, and duplicate merging in **Admin**, and monitor Spotify's limits in **Spotify API**.

## Contributing

If you found a bug in this fork or have an idea, feel free to open an [issue](https://github.com/Kirari04/your_spotify/issues/new/choose). If the problem also happens with the original project, please report it [there](https://github.com/Yooooomi/your_spotify/issues) as well. To work on the code, see [CONTRIBUTING.md](CONTRIBUTING.md).

## Supporting the original project

**YourSpotify** is created by [Yooooomi](https://github.com/Yooooomi), who works on it in their spare time. If you find it useful, consider supporting the original project:

[![Donate](https://img.shields.io/badge/Donate-PayPal-green.svg)](https://www.paypal.com/donate/?hosted_button_id=BLAPT49PK9A8G)

## License

**YourSpotify** is licensed under the [GNU General Public License v3.0](LICENSE). This fork builds on modifications by [TheTastyHanuta](https://github.com/TheTastyHanuta/your_spotify) to [Yooooomi/your_spotify](https://github.com/Yooooomi/your_spotify) and is distributed under the same license. The commit history lists every change.
