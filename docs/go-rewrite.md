# Go and Vue deployment

The rewrite serves the Vue build, ConnectRPC, and Spotify callbacks on the same origin. The running image uses a local volume at `/data` for SQLite and retained history uploads. Build and start it with `docker compose -f docker-compose-prod.yml up -d --build`.

| Variable | Purpose |
| --- | --- |
| `PUBLIC_URL` | Browser and Spotify origin, such as `https://spotify.example.org` |
| `SPOTIFY_PUBLIC`, `SPOTIFY_SECRET` | Credentials for the Spotify application |
| `TIMEZONE` | Instance default when an account has no timezone preference. Defaults to `Europe/Paris` |
| `DISABLE_POLLING` | Pauses Spotify collection when set to `true` |
| `DISABLE_MUSICBRAINZ` | Pauses MusicBrainz lookups when set to `true` |
| `PROMETHEUS_USERNAME`, `PROMETHEUS_PASSWORD` | Enables the authenticated `/metrics` endpoint when both are set |

Register `<PUBLIC_URL>/oauth/spotify/callback` for the Spotify application. Route the full public origin to the new container, including `/api/`, `/oauth/`, and `/assets/`. The compose example publishes port 8080 on the host loopback interface. For a containerized proxy, connect it to the app's network and forward requests to port 8080 on the app service.

## MongoDB migration rehearsal

The reader supports the upstream `1.20.0` schema and the Hanuta schema used by `f75b0d3` and `1.20.2`.

1. Take a consistent backup of legacy MongoDB and retain the legacy server's `/tmp/imports/` if pending import jobs need their files.
2. Restore onto an isolated MongoDB instance with `--setParameter ttlMonitorEnabled=false`. Leave the restored database frozen throughout migration and retries. The migration account needs read access to that database. Use a fresh SQLite volume.
3. Attach a one-off container from the rewrite image to the MongoDB copy's network. Pass `MONGO_ENDPOINT` in the container environment. Run `yourspotify migrate-mongo --mongo-db your_spotify` with the destination volume at `/data`. If you copied the upload directory, mount it read-only and pass its container path to `--legacy-uploads`.
4. Check the validated counts and issue codes printed by the command. Retain the source copy for inspection. An interrupted migration can run again against the same source and destination. The app rejects an incomplete migration at startup.
5. Exercise History, date ranges, rankings, and new share links on the migrated volume. For a rehearsal with production-derived data, leave both `SPOTIFY_PUBLIC` and `SPOTIFY_SECRET` unset and set `DISABLE_MUSICBRAINZ=true`. This keeps the app from using migrated Spotify grants for imports, ISRC lookups, or polling while the old deployment is live.

For cutover, stop the legacy app from writing before taking the final backup. Use the same Spotify application credentials so the migrated grants remain valid. After validation, configure the same-origin callback and switch the public proxy to the new service. Existing users establish fresh browser sessions. A Spotify grant that is no longer valid requires Spotify sign-in before collection resumes. Share links can be copied from Settings.

The migration stores the legacy import checkpoint for review. Pending jobs with all their original files replay from the beginning with the rewrite's duplicate checks. The command reports jobs with missing or unusable upload files. In Settings → Imports, owners can clear those jobs and upload the complete export again.

Hanuta's cached album tracklists, ISRC lookup results, lookup wait state, completed merge totals, and MusicBrainz genre cache carry over. Album pages can show those tracklists during an offline rehearsal. If the migration reports `interrupted-isrc-merge-apply`, use the merge preview and Apply in Settings to recompute the remaining changes from the migrated catalog.

## Backup and rollback

Use `yourspotify backup DESTINATION` for an online SQLite snapshot, with a new filename on a mounted backup filesystem. To back up retained uploads alongside the same database state, stop the container and copy the complete data volume. Test restoration on a separate volume. Protect backups with the same access controls as the running volume because they contain Spotify account grants and listening history.

For rollback, stop the Go container and re-enable the previous deployment and proxy configuration using the original MongoDB volume. Preserve the SQLite volume and its backups. Listens collected only after the switch will remain in SQLite and require a separate transfer to be present in MongoDB.
