# AGENTS.md

Guidance for coding agents (and humans) working in this repository. The workflow for branches, commits and pull requests is in [CONTRIBUTING.md](CONTRIBUTING.md). Branch names start with `feature/`, `fix/`, `refactor/`, `docs/` or `chore/`. Pull request descriptions use the headings of `.github/pull_request_template.md`; `gh pr create --body` or `--body-file` replaces the template, so write them out.

YourSpotify is a self-hosted Spotify stats dashboard. Echo serves Vue/Vite assets and ConnectRPC from one Go process, which also runs the Spotify collector, import scheduler, and enrichment workers. SQLite stores listen history and worker state on a local volume. This fork builds on TheTastyHanuta/your_spotify and uses `main` as its default branch.

Keep this file about current behavior.

## Commands

- `make help` lists the development targets. `make dev` runs Air and Vite, and `make up` starts the Docker Compose deployment. See [CONTRIBUTING.md](CONTRIBUTING.md) for setup.
- `make check` runs Go, Vue, and Chromium checks. Set `PLAYWRIGHT_PORT` to run browser tests on a different port.
- `make generate` updates sqlc bindings from `internal/storage` and RPC bindings from `proto`.
- `make install` installs the workspace from `bun.lock`. Bun is pinned in `package.json` and Node.js is pinned in `.node-version`.

## Go application

- `cmd/yourspotify` provides Cobra commands for serving, migrating a frozen MongoDB copy, creating a SQLite backup, and resetting an account's local password. The app holds one local application lock and applies Goose migrations before starting workers.
- Keep writes on the serialized SQLite writer in `storage.Store.Write`. Commit import checkpoints with their data. Keep external requests out of write transactions. Use a single read snapshot for multi-query statistics and set a request deadline.
- Overall history and statistics omit removed, artist-blacklisted and legacy-hidden plays. Item details omit removed plays and retain recorded album, artist and duration facts. Duplicate detection considers every stored listen.
- Send outbound Spotify requests through the shared queue with a request source. Honor persisted blocks, budget limits, and credential revisions. Keep OAuth refresh and worker cleanup ordered during shutdown.
- User identity comes from the signed-in session. Spotify OAuth and local password sign-in issue the same session. Change local credentials only through `localauth.Service`, which hashes outside the write transaction and saves credentials with reset-link and session revocation in one transaction. Shared statistics use an explicit read-only share token. Route all Connect calls through the same-origin `/api` handler.

## Vue application

Routes and main UI live in `web/src`. Use the generated Connect clients, stable viewer-scoped query keys, Reka UI controls, and shared layout tokens. Invalidate related history and stats when listening data changes. Use fake RPC replies for Playwright and cover keyboard and touch interactions in both themes.

## Tests

- Go unit and integration tests sit next to the code. Keep decisions and calculations in functions that can be tested independently of HTTP handlers, background workers, and database adapters.
- The stats and listening story packages verify expected results from the legacy app using JSON fixtures. The Go migration uses separate fixtures for upstream and Hanuta MongoDB layouts.
- Adjacent Vue `*.test.ts` files test UI logic with Vitest. Playwright coverage lives in `web/tests` and uses fake RPC replies.

## Configuration

Instance variables are listed in the [deployment guide](docs/go-rewrite.md). Persistent settings use SQLite. Playback timestamps are stored in UTC and converted using the effective user timezone on read.

## Docs

The README and documentation site describe how things work now. Notes about a change between versions ("X was removed", "after updating, do Y") go in the release notes, not the docs; what people running the app must do or will notice goes under the pull request's "For people running the app" heading, and the release notes are written from it at release time. Keep the [feature list](docs/about.md) and [migration guide](docs/migration.md) current.
