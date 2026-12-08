# About this fork

YourSpotify was created by [Yooooomi](https://github.com/Yooooomi/your_spotify). This personal fork builds on [TheTastyHanuta’s fork](https://github.com/TheTastyHanuta/your_spotify) and is distributed under the [GNU General Public License v3.0](https://github.com/Kirari04/your_spotify/blob/main/LICENSE). For existing installations, see [Switching from the original YourSpotify](./migration.md).

## This fork adds

- A responsive dashboard with light and dark themes, colors drawn from artwork, and comparisons with previous periods.
- [Listening insights](./dashboard.md#listening-insights), including Taste, Habits, Discoveries, Your story, and On this day.
- Yearly recaps with shareable images and the option to save insights as Spotify playlists.
- A [Spotify player](./dashboard.md#spotify-player) that shows what is playing on your active device, with playback controls and actions to play songs or add them to the queue.
- Track deduplication by ISRC, with an admin preview for merging older history across releases.
- Multi-artist credits and artist pages, plus the album version you actually played in track and history views.
- Listen removal with Undo and a list in Settings to restore removed plays.
- MusicBrainz genre lookup in the background, alongside previously saved Spotify genres.
- A Spotify request budget and rate-limit handling that pause imports until they can resume. Administrators can inspect request counts, sources, and recent limits under **Settings → Spotify API**.
- A sign-in prompt when Spotify revokes the grant used to collect listens.
- Imports that save progress and retain their original uploads so failed jobs can be retried.
- A single container that serves the dashboard and API, collects listens, and stores SQLite and retained uploads on one local volume.

The software comes with no warranty. [Back up your data](./backup.md) before upgrading.

## Contributing

Report bugs and suggest features in the [issue tracker](https://github.com/Kirari04/your_spotify/issues/new/choose). If a bug also occurs in the original YourSpotify, report it in the [upstream issue tracker](https://github.com/Yooooomi/your_spotify/issues). See the [contribution guide](https://github.com/Kirari04/your_spotify/blob/main/CONTRIBUTING.md) to work on the code.

## Supporting the original project

You can [donate to the original project](https://www.paypal.com/donate/?hosted_button_id=BLAPT49PK9A8G). Yooooomi works on YourSpotify in their spare time.
