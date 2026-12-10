# Switching from the original YourSpotify

This page is for people who already run [Yooooomi's YourSpotify](https://github.com/Yooooomi/your_spotify) or TheTastyHanuta's fork, which store data in MongoDB. For a new installation, follow [Install YourSpotify](./installation.md) instead.

In short: you make a copy of your old database, convert the copy to the new format, check the result, and then switch over. Your old installation stays untouched until you switch, so you can go back. Expect to use the command line and Docker networks. A simpler alternative is a fresh installation with an [import of your Spotify data export](./imports.md), which brings back your plays but not your old accounts, settings or share links.

Move your listening history from a legacy MongoDB deployment into SQLite with the `migrate-mongo` command. For older deployment layouts such as linuxserver.io, back up the underlying MongoDB database and use the restored database as the source.

## MongoDB migration rehearsal

The reader supports the upstream `1.20.0` schema and the Hanuta schema used by `f75b0d3` and `1.20.2`.

1. Take a consistent backup of legacy MongoDB and retain the legacy server's `/tmp/imports/` if pending import jobs need their files.
2. Restore onto an isolated MongoDB instance with `--setParameter ttlMonitorEnabled=false`. Leave the restored database frozen throughout migration and retries. The migration account needs read access to that database. Use a fresh SQLite volume. Keep the legacy image, compose configuration, and MongoDB volume for [rollback](./backup.md#rollback-to-mongodb).
3. Attach a one-off container from the [YourSpotify image](./installation.md) to the MongoDB copy's network. Pass `MONGO_ENDPOINT` in the container environment. Run `yourspotify migrate-mongo --mongo-db your_spotify` with the destination volume at `/data`. If you copied the upload directory, mount it read-only and pass its container path to `--legacy-uploads`.
4. Check the validated counts and issue codes printed by the command. Retain the source copy for inspection. An interrupted migration can run again against the same source and destination. The app rejects an incomplete migration at startup.
5. Exercise History, date ranges, rankings, and new share links on the migrated volume. For a rehearsal with production-derived data, leave both `SPOTIFY_PUBLIC` and `SPOTIFY_SECRET` unset and set `DISABLE_MUSICBRAINZ=true`. This keeps the app from using migrated Spotify grants for imports, ISRC lookups, or polling while the old deployment is live.

## Cut over to the new instance

Stop the legacy app from writing before taking the final backup. Use the same Spotify application credentials so the migrated grants remain valid. After validation, configure the same-origin callback and switch the public proxy to the new service. Existing users establish fresh browser sessions. A Spotify grant that is no longer valid requires Spotify sign-in before collection resumes. Share links can be copied from Settings. [Password sign-in](./dashboard.md#password-sign-in) starts turned off for every account. Migrated accounts skip the [getting-started guide](./dashboard.md#first-steps). Accounts with a finished import in the legacy app also skip the welcome after an import; other accounts see it when a later import adds plays. Migrated grants do not include access to playback state, so the [Spotify player](./dashboard.md#spotify-player) asks each user to reconnect Spotify once. A default statistics period saved in the legacy app becomes the nearest [period](./dashboard.md#periods): a week becomes the last 7 days, a year the last 12 months, and a day or a month the last 30 days.

The migration stores the legacy import checkpoint for review. Pending jobs with all their original files replay from the beginning with duplicate checks. The command reports jobs with missing or unusable upload files. In Settings → Imports, owners can clear those jobs and upload the complete export again.

The daily Spotify request budget and the request counts carry over, and the most recent counts also count toward the hourly limit. The hourly request limit starts at its default of 300, and you can change it under **Admin → Spotify & limits**. Hanuta's cached album tracklists, ISRC lookup results, lookup wait state, completed merge totals, and MusicBrainz genre cache carry over. Album pages can show those tracklists during an offline rehearsal. If the migration reports `interrupted-isrc-merge-apply`, use the merge preview and **Merge** under **Admin → Data & maintenance** to recompute the remaining changes from the migrated catalog.
