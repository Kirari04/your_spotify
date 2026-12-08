# YourSpotify rewrite backlog

Replace the Node.js backend and rebuild the React UI in Vue. Keep the current look and behavior, move existing listening history to SQLite, and run the whole app on one container and one local data volume. [AGENTS.md](AGENTS.md) describes the current implementation and its behavior.

The Vue app and ConnectRPC API can use routes designed for the rewrite. The migration carries existing data into the new app.

## Agreed stack

| Area | Choice |
| --- | --- |
| HTTP and API | Go and Echo v5 on one port. Mount the generated ConnectRPC handlers under `/api/`. Use ordinary HTTP handlers for Spotify OAuth, multipart uploads, health, and `/metrics`. Generate the Go and TypeScript API code from Protobuf with Buf. Use Protovalidate for RPC field validation. |
| CLI and schema | Cobra for `serve`, `migrate-mongo`, and `backup`. Embed the Goose SQL migrations in the Go binary and use the same migrations as sqlc's schema input. `serve` applies pending migrations before launching HTTP or background workers. |
| Storage | SQLite through `modernc.org/sqlite`. Use WAL on a local volume, one write connection, and a small read-only connection pool. |
| Spotify and MongoDB | `golang.org/x/oauth2` for Spotify token exchange and refresh. Use the official MongoDB Go driver v2 in the migration command and verify the source MongoDB versions we support, including 4.4. |
| Runtime support | `prometheus/client_golang` for metrics and Go's `time/tzdata` for named timezones in the runtime image. |
| Frontend | Vue, Vite, TypeScript, Vue Router, and TanStack Vue Query around the generated Connect client. Use Reka UI for unstyled dialogs, menus, and popovers. Reuse the current CSS, fonts, and design tokens. |
| Chart candidate | Apache ECharts via `vue-echarts`. Recreate one listening timeline first and check tooltip behavior, keyboard interaction, mobile layout, and bundle size. Import only the chart features the app uses. |
| Verification | Go tests for backend logic and SQLite behavior, fixture-based comparison against the current app, and Playwright for browser and visual parity checks. |

Node and pnpm are build tools for the Vue assets. Go serves the embedded production build and runs the collector, importers, and enrichment jobs in the same process.

## SQLite design

- Keep listens, catalog metadata, accounts, visibility settings, and import progress in `/data/yourspotify.sqlite`. Commit each import batch and its resume position in the same transaction. Keep uploaded history files under `/data/imports/` for restart and retry.
- Let SQLite manage `yourspotify.sqlite-wal` and `yourspotify.sqlite-shm` alongside the database. Keep transactions short, give poller and interactive writes a turn between import batches, and keep Spotify requests and upload parsing outside write transactions.
- Use compact integer keys, including `INTEGER PRIMARY KEY` for listens. Retain Spotify identifiers for catalog matching and Spotify API calls. Store play timestamps in UTC and apply the user's timezone and week-start preference when reading stats.
- Keep the album, credited artists, and duration recorded at the time of the play. Resolve canonical track identity through ISRC merges while retaining those playback facts.
- Model artist blacklisting and listen removal independently. Overall stats omit both. Item detail queries still count artist-blacklisted listens, and duplicate detection still sees removed listens.
- Start with an index for recent visible history by user and time, and an unfiltered index for duplicate lookup by user, track, and time. Use query plans and workload measurements to justify additional indexes.
- Track WAL growth and writer queue time. Give expensive reads a deadline and verify checkpoint recovery during and after imports. Use SQLite's online backup API for live database backups.

### Benchmark evidence

The first benchmark used 158,360 listens across four users from the homelab rehearsal snapshot, then a fourfold replay of 633,440 listens. Two readers ran during 100-listen import batches. All four query results matched between SQLite and PostgreSQL on both datasets.

| p95 during imports | SQLite, snapshot | PostgreSQL, snapshot | SQLite, replay | PostgreSQL, replay |
| --- | ---: | ---: | ---: | ---: |
| Recent history | 4 ms | 8 ms | 13 ms | 9 ms |
| All-time top tracks | 34 ms | 19 ms | 105 ms | 40 ms |
| Weekday and hour heatmap | 82 ms | 111 ms | 427 ms | 435 ms |
| Collaborative top tracks | 102 ms | 47 ms | 229 ms | 94 ms |
| 100-listen write batch | 37 ms | 10 ms | 48 ms | 11 ms |

A separate SQLite stress test started with 653,440 listens. Four readers overlapped with a 20,000-listen import, poller writes, and settings changes. It completed with zero lock errors, all writes accounted for, and poller and settings writes under 22 ms p95. The WAL reached about 98 MiB and checkpointed to zero after readers finished. It reached about 180 MiB in the earlier replay, so peak WAL size belongs in release testing. Rebuilding the same rows and indexes with `INTEGER PRIMARY KEY` reduced the database size by about 15% with exact row parity.

These are Go-to-database timings on an amd64 VM. Measure full-app latency and total runtime memory on the homelab.

The one-container smoke test migrated synthetic upstream and Hanuta databases from MongoDB 4.4. Both fixtures retained repeated plays, enforced legacy visibility in the running dashboard, and produced an online SQLite backup. The authenticated application test also signs in through a fake Spotify transport, records a poller play, uploads a history export, and checks both plays in the statistics API.

### When to revisit the layout

- If charts miss the latency target or pin the main WAL during imports, benchmark precomputed summaries in the main database and in a separate, rebuildable `stats.sqlite`. Invalidate affected summaries after removals, restores, blacklist or timezone changes, and ISRC updates.
- If two simultaneous imports cause sustained write delays for a third account, benchmark per-user files against the single-writer layout. Include collaborative rankings, shared catalog updates, and backup and restore in that comparison.
- Revisit PostgreSQL if measured concurrency or a requirement for multiple app instances makes the embedded design insufficient. That deployment would add only the database container.

## Delivery backlog

### 1. First working slice

- [x] Build the single-container image. Start the server with Cobra, apply the first embedded Goose migrations, and generate the first sqlc queries and Connect clients.
- [x] Mount ConnectRPC and the embedded Vue build behind the same Echo router. Verify direct navigation to `/history`, API and asset 404s, the OAuth callback route, and graceful shutdown.
- [ ] Import a rehearsal fixture and render History in Vue with real, paginated results. Match the current desktop and mobile layouts, dark and light themes, and history row interactions.
- [ ] Sign in with Spotify and record a new play through the Go collector. Verify it appears in the rebuilt History page.

### 2. Direct migration from MongoDB

- [ ] Support Yooooomi's original YourSpotify and the adopted TheTastyHanuta fork. Start with upstream `1.20.0` and the adopted Hanuta snapshot at `f75b0d3`. Test our published `1.20.2` against the Hanuta migration path.
- [ ] Make `migrate-mongo` identify the source schema, read the source into a fresh SQLite database in bounded batches, and report when validation passes. Keep the source MongoDB available for rollback.
- [ ] Preserve accounts, settings, Spotify credentials and reauthorization state, and public share tokens. Have users start a new browser session after cutover so the collector can continue independently on migrated Spotify grants.
- [ ] Preserve recorded plays, timestamps, album and artist credits, duration, and visibility flags. Carry over canonical track links, import checkpoints and retained uploads, and persisted rate-limit or job state where the source provides them. Verify how unfinished jobs resume from each source fixture.
- [ ] Compare per-user counts, timestamps, visibility totals, and representative stats with the source. Report ambiguous rows for review and keep listen cleanup an explicit action. Verify restart or rerun behavior after an interrupted migration.

### 3. Spotify ingestion and background work

- [ ] Port token exchange and refresh through the queued Spotify HTTP client. Preserve rotated refresh tokens, reauthorization behavior, request priorities and budgets, and persisted rate-limit handling.
- [ ] Port polling, duplicate matching, and canonical track resolution. Ensure removed listens still prevent duplicate ingestion. Preserve the existing option to disable polling.
- [ ] Port both Spotify history import formats. Stream uploaded files, commit progress with each write batch, and cover pause, retry, and automatic resume after restart, rate limits, or budget exhaustion.
- [ ] Port ISRC lookup and merge, MusicBrainz enrichment, and other recurring work into the Go process. Respect cancellation and coordinate writes through the same bounded path.
- [ ] Preserve the authenticated `/metrics` endpoint. Add metrics for writer wait, SQLite busy errors, WAL size and checkpoint progress, and import throughput.

### 4. Dashboard and feature parity

- [ ] Rebuild the app shell and shared components first. Reuse the typography, theme and chart tokens, cover-derived tinting, and spacing from the current UI.
- [ ] Port navigation, settings, administration, playback and playlist actions, sharing, and logged-out and guest views. Verify that direct navigation works with the new routes.
- [ ] Port top lists, artist/album/track detail pages, and collaborative stats. Port habits and sessions, taste, discoveries, story, and recap using the [current route inventory](apps/client/src/App.tsx) as the parity checklist.
- [ ] Recreate the listening timeline and use it to settle the chart library. Match tooltips, navigation and filter behavior, mobile layout, and light and dark styling.
- [ ] Key query caches to viewer identity and stats inputs. Verify removal, restore, artist blacklist, timezone, and metric changes invalidate the affected views.
- [ ] Add fixture-based parity checks for durations, counts, timezones and daylight saving boundaries, custom week starts, visibility, and canonical track merges. Use Playwright to compare representative screens and interactions with the existing UI.

### 5. Release and cutover checks

- [ ] Build and smoke-test the one-container deployment on amd64 with both a fresh install and a migrated install. Confirm that the runtime only needs the app image and its local persistent data volume.
- [ ] Run the full app on the homelab with both history sizes. Record warm and cold latency, total memory, CPU, import throughput, writer wait, and peak WAL size. Use provisional p95 targets of 200 ms for recent history and 1 second for all-time stats on the real snapshot, including during an import.
- [ ] Run two overlapping imports while a third account polls and browses. Require zero user-visible lock errors, responsive polling and settings writes, and WAL checkpoint recovery after long reads finish. Restart mid-import and verify counts, deduplication, and resume position.
- [ ] Verify backup and restore with the database and any retained uploads needed to resume imports. Rehearse cutover with a fresh source copy and a documented rollback that accounts for listens collected after switching.
- [ ] Verify new share links and the Spotify login callback through the reverse proxy. Document the same-origin callback registration and how to switch the existing two-origin deployment to the new container.
