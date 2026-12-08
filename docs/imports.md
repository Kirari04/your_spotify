# Import listening history

Spotify's recently played API supplies recent tracks. For older listens, request a data export on [Spotify's privacy page](https://www.spotify.com/account/privacy/) and open **Settings → Imports**.

| Export | Files to upload |
| --- | --- |
| Extended streaming history | `Streaming_History_Audio_YYYY-YYYY_X.json` |
| Account data | `StreamingHistory_music_X.json` |

Choose your export type and upload up to 50 audio history files, each up to 20 MiB. Imports wait during Spotify rate limits or daily budget exhaustion and resume using persisted progress. A revoked Spotify grant pauses collection and imports until you reconnect.

Use **Pause** to hold an import, **Resume** or **Retry** to continue it, and **Clear** to delete its retained files. SQLite and retained uploads live on the same data volume.
