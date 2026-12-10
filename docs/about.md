<script setup>
import ResourceUsageCharts from './.vitepress/theme/components/ResourceUsageCharts.vue'
</script>

# About this fork

This project rewrites [Yooooomi’s original YourSpotify](https://github.com/Yooooomi/your_spotify) in Go and Vue. It builds on [TheTastyHanuta’s fork](https://github.com/TheTastyHanuta/your_spotify), which introduced listening insights, yearly recaps, track deduplication by ISRC, and MusicBrainz genre lookup. The project is distributed under the [GNU General Public License v3.0](https://github.com/Kirari04/your_spotify/blob/main/LICENSE).

## Resource usage

The rewrite serves the dashboard and API, collects listens, and stores data in SQLite from a single container. Upstream 1.20.0 ran separate web, API, and MongoDB services. On the same homelab host with roughly 158,000 listens, the rewrite used **about 90% less RAM** and **79% less space for active database files**, with similar average CPU usage.

<ResourceUsageCharts />

RAM and CPU are 26-minute averages from one installation on December 8, 2026. The UTC windows were 00:08–00:34 for upstream and 12:35–13:01 for 2.0.0 after the [frontend update](https://github.com/Kirari04/your_spotify/commit/30fda5a). The measurements include the ingress relay and exclude rollout periods. Spotify polling was enabled, with three accounts awaiting reconnection after the rewrite. Storage figures cover only the active database files and exclude retained backups and rollback copies.

[Migrate your listening history from MongoDB](./migration.md).

## Features

- A responsive dashboard with light and dark themes and colors drawn from artwork.
- [Periods](./dashboard.md#periods) from the last 24 hours to the last 12 months that step back by their own length, calendar days, months, years and custom ranges, and comparisons with the previous period.
- [Listening insights](./dashboard.md#listening-insights), including Taste, Habits, Discoveries, Your story, and On this day.
- [Affinity](./dashboard.md#affinity), which compares your songs, artists and albums with other people on the instance and updates as you pick them.
- Yearly recaps with shareable images and the option to save insights as Spotify playlists.
- A [Spotify player](./dashboard.md#spotify-player) that shows what is playing on your active device, with playback controls and actions to play songs or add them to the queue.
- Track deduplication by ISRC, with an admin preview for merging older history across releases.
- An [admin panel](./dashboard.md#admin-panel) with instance health at a glance, account and role management, Spotify request use and limits, background work, and instance-wide switches. Settings holds only each person's own account and preferences.
- A popup for administrators when a newer release is available, with the update steps and release notes.
- Multi-artist credits and artist pages, plus the album version you actually played in track and history views.
- Listen removal with Undo and a list in Settings to restore removed plays.
- MusicBrainz genre lookup in the background, alongside previously saved Spotify genres.
- Hourly and daily Spotify request limits that spread imports and lookups over time, plus rate-limit handling that pauses them until they can resume. Administrators can inspect request counts, sources, and recent limits under **Admin → Spotify & limits**.
- A sign-in prompt when Spotify revokes the grant used to collect listens.
- Optional [password sign-in](./dashboard.md#password-sign-in) for accounts created with Spotify, which works while Spotify blocks the server, with single-use reset links from administrators and a [`reset-password` command](./go-rewrite.md#reset-a-password-from-the-command-line) for the server operator.
- A short getting-started guide for new accounts, a one-time welcome when the first import adds plays, and replays of both under **Settings → Account**. Progress is saved per account, not per browser.
- Whole-export uploads resume from the last saved chunk, even after reloading the page and selecting the same files. Imports are queued per account and run one at a time. They save progress and retain their original uploads for retries.

The software comes with no warranty. [Back up your data](./backup.md) before upgrading.

## Contributing

Report bugs and suggest features in the [issue tracker](https://github.com/Kirari04/your_spotify/issues/new/choose). If a bug also occurs in the original YourSpotify, report it in the [upstream issue tracker](https://github.com/Yooooomi/your_spotify/issues). See the [contribution guide](https://github.com/Kirari04/your_spotify/blob/main/CONTRIBUTING.md) to work on the code.

## Supporting the original project

You can [donate to the original project](https://www.paypal.com/donate/?hosted_button_id=BLAPT49PK9A8G). Yooooomi works on YourSpotify in their spare time.
