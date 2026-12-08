# AGENTS.md

Guidance for coding agents (and humans) working in this repository. The workflow for branches, commits and pull requests is in [CONTRIBUTING.md](CONTRIBUTING.md). Branch names start with `feature/`, `fix/`, `refactor/`, `docs/` or `chore/`. Pull request descriptions use the headings of `.github/pull_request_template.md`; `gh pr create --body` or `--body-file` replaces the template, so write them out.

YourSpotify is a self-hosted Spotify stats dashboard. Echo serves Vue/Vite assets and ConnectRPC from one Go process, which also runs the Spotify collector, import scheduler, and enrichment workers. SQLite stores listen history and worker state on a local volume. This fork builds on TheTastyHanuta/your_spotify and uses `main` as its default branch.

Keep this file about current behavior. The Express and React packages below provide reference behavior for parity fixtures and Mongo migration.

## Commands

- `go test -race -short ./...` and `go vet ./...` verify Go.
- `go generate ./internal/storage` regenerates sqlc bindings. The SQL source and Goose migrations are in `internal/storage`.
- `bun install --frozen-lockfile` installs the workspace from `bun.lock`. Bun is pinned in `package.json` and the tools run on the Node.js version in `.node-version`.
- `bun x @bufbuild/buf@1.76.0 lint` and `bun x @bufbuild/buf@1.76.0 generate` verify and regenerate RPC contracts from `proto`.
- `bun run --cwd apps/web lint`, `typecheck`, `test`, `build`, and `test:e2e` verify the Vue app. `PLAYWRIGHT_PORT` allows parallel fixture runs on separate ports.
- `./dev.sh` builds and serves locally. `./prod.sh` builds and runs the one-container deployment. See [CONTRIBUTING.md](CONTRIBUTING.md) and [the deployment guide](docs/go-rewrite.md).

## Go application

- `cmd/yourspotify` provides Cobra commands for serving, migrating a frozen MongoDB copy, and creating a SQLite backup. The app holds one local application lock and applies Goose migrations before starting workers.
- Keep writes on the serialized SQLite writer in `storage.Store.Write`. Commit import checkpoints with their data. Keep external requests out of write transactions. Use a single read snapshot for multi-query statistics and set a request deadline.
- Overall history and statistics omit removed, artist-blacklisted and legacy-hidden plays. Item details omit removed plays and retain recorded album, artist and duration facts. Duplicate detection considers every stored listen.
- Send outbound Spotify requests through the shared queue with a request source. Honor persisted blocks, budget limits, and credential revisions. Keep OAuth refresh and worker cleanup ordered during shutdown.
- User identity comes from the signed-in session. Shared statistics use an explicit read-only share token. Route all Connect calls through the same-origin `/api` handler.

## Vue application

Routes and main UI live in `apps/web/src`. Use the generated Connect clients, stable viewer-scoped query keys, Reka UI controls, and shared layout tokens. Invalidate related history and stats when listening data changes. Use fake RPC replies for Playwright and cover keyboard and touch interactions in both themes.

## Tests

- `*.test.ts` files sit next to the code. They test logic only: no database, no real network, no React rendering.
- Keep "functional core, imperative shell": decisions and maths go in pure functions that take and return plain data; queries, routes, loops and React code only call them. A pure function can stay in the file that uses it (the server's Vitest config sets dummy env values, so any server module can be imported); it gets its own module when other files share it.
- Use `toStrictEqual` for structures (`toEqual` lets `{ a: undefined }` pass for `{}`) and matchers that print values (`toHaveLength`, `toBeLessThanOrEqual`) instead of `expect(cond).toBe(true)`.
- Both Vitest configs undo `vi.stubGlobal` and `vi.spyOn` before each test, so an `afterAll` still sees the last test's stubs. Reset module-level state (such as `apiCache`'s `cache`) in a `beforeEach`.
- For timing and HTTP, copy `tools/apis/queueHttpClient.test.ts`: stubbed `fetch` returning real `Response`s, and fake only `setTimeout`/`Date` (faking `setImmediate` stalls `Response` bodies).

## Legacy server (`apps/server`, Express 5 + Mongoose)

- `bin/www.ts` starts the HTTP server and the background loops: the poller (`spotify/looper.ts`, off with `DISABLE_POLLING=true`), the ISRC merge (`tools/isrcMerge/loop.ts`) and MusicBrainz genres (`tools/genres.ts`). It also restores a stored Spotify ban and resumes imports.
- **Data model** (`database/schemas/`): `Infos` holds one document per listen with Spotify string IDs (`id`, `albumId`, `primaryArtistId`, `artistIds`). Tracks, albums and artists are keyed by Spotify ID and joined through Mongoose virtuals, not ObjectId refs. Duplicate recordings are merged by ISRC: a duplicate keeps `mergedInto` pointing to the canonical track, and ingestion resolves to it (`tools/canonicalTracks.ts`). ISRCs are compared as plain strings, so every ISRC read from Spotify goes through `isrcOf` (`tools/isrc.ts`), which stores it uppercase without hyphens.
- **Every new stats query over `Infos` must filter `blacklistedBy`**: overall stats use `blacklistedBy: { $exists: 0 }`; artist/album/track detail pages count artist-blacklisted listens but add `notRemoved` (`schemas/info.ts`). Removed listens stay stored so the poller and importers don't record them again, which is why duplicate detection (`getCloseTrackId` in `database/queries/user.ts`) must stay unfiltered.
- **Stats** are aggregation pipelines in `database/queries/` (shared stages in `statsTools.ts`). They must run on MongoDB 4.4, so no newer aggregation features. Routes stay thin: zod-validated params (`tools/zod.ts`), then a query call.
- **Auth**: Spotify OAuth (`routes/oauth.ts`, `tools/oauth/`), JWT in a cookie that `storeSessionCookie` sets and the `logged` middleware renews (`tools/middleware.ts`). User queries leave out `accessToken`/`refreshToken` unless asked for them (`database/queries/user.ts`), so the client never sees tokens and token state needs its own field: users whose Spotify tokens stopped working get `spotifyReauthRequired`; the poller skips them and the client asks them to log in again.
- **Outgoing HTTP** (Spotify, GitHub) always goes through `QueuedHttpClient` (`tools/apis/queueHttpClient.ts`, instances in `queuedHttpClient.providers.ts`), which spaces Spotify requests and retries short 429s. A 429 that persists throws `RateLimitedError`: callers pause, they don't retry. A long ban makes every request fail fast until it ends.
- **Spotify request budget**: every request is counted per source (`requestSource` AsyncLocalStorage, `database/queries/spotifyUsage.ts`), so run new Spotify calls under a source. Imports and ISRC lookups stop at the admin's daily budget (`BudgetExceededError` from `checkToken` in `spotifyApi.ts`). Imports pause on `RateLimitedError` and resume themselves (`tools/importers/importer.ts`).
- **Migrations**: timestamp-prefixed files in `src/migrations/`, run with `--migrate` at container start. Each new migration must be imported and added to the map in `src/migrations.ts` (which also holds the Mongo-backed store), or it never runs.

## Legacy client (`apps/client`, React 19 + rsbuild + MUI + Redux Toolkit)

- Pages in `src/scenes/` (routed in `App.tsx`), shared UI in `src/components/`, Redux in `services/redux/modules/`.
- All server calls go through `services/apis/api.ts`. The API URL comes from `window.API_ENDPOINT`, injected at runtime by `variables.js`, not from a build-time env variable.
- `useAPI` refetches whenever an argument changes identity: build derived `Date`s with `useMemo`, or the request repeats forever. Its cache (`services/apiCache.ts`) is keyed by `userKey` in `hooks.ts`; a new server-side setting that changes answers must be added there.
- Pages are built from `PageHero`, `StatStrip`, `Section` and `ItemRow`. Design tokens live in `index.css` (`.dark-vars`/`.light-vars`) and `services/theme.ts` mirrors them; the page tint (`--tint*`) comes from the lead cover (`services/hooks/useCoverColor.ts`); multi-series charts use `--series-*`. Fonts are bundled files because the CSP blocks `data:` fonts.

## Configuration

Instance variables are listed in the [deployment guide](docs/go-rewrite.md). Persistent settings use SQLite. Playback timestamps are stored in UTC and converted using the effective user timezone on read.

## Docs

The README and other docs describe how things work now. Notes about a change between versions ("X was removed", "after updating, do Y") go in the release notes, not the docs; what people running the app must do or will notice goes under the pull request's "For people running the app" heading, and the release notes are written from it at release time. The README's "This fork adds" list and the guides for switching from the original project stay, because they remain true.
