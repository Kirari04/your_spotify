# Contributing

Thanks for helping out. Bugs and ideas go in [issues](https://github.com/Kirari04/your_spotify/issues/new/choose); if a bug also happens with the [original project](https://github.com/Yooooomi/your_spotify), please report it there as well.

[AGENTS.md](AGENTS.md) explains how the code is organised and the rules it follows (tests, queries, Spotify requests). It is written for coding agents, but it is the best overview for humans too.

## Setup

Install Go, Node.js, and Bun using the versions in [go.mod](go.mod), [.node-version](.node-version), and [package.json](package.json). Install workspace dependencies with `bun install --frozen-lockfile`. See [local installation](docs/local-installation.md) for running the server and setting up a Spotify application.

Run `./dev.sh` to build Vue and serve it alongside the Go API. It uses a local SQLite database. Run `./prod.sh` to build the single-container deployment. For instance settings, pass the environment variables described in the [deployment guide](docs/go-rewrite.md).

## Checks

From the repository root:

```bash
go vet ./...
go test -race -short ./...
bun run --cwd apps/web lint
bun run --cwd apps/web test
bun run --cwd apps/web build
bun run --cwd apps/web playwright install --only-shell chromium
bun run --cwd apps/web test:e2e
```

Generate SQLite query bindings with `go generate ./internal/storage`. Generate the Go and TypeScript RPC bindings with `bun x @bufbuild/buf@1.76.0 generate`. Commit the generated changes with the SQL or Protobuf edits.

PRs targeting `main` run Go and generated-code checks, Vue and legacy parity tests, Chromium, and container smoke tests in separate jobs. The container job checks the production Compose configuration and tests fresh, migrated, and restored databases. Failed Chromium runs retain their traces for seven days.

The `verify` job passes when all three jobs pass. Require the GitHub Actions `verify` status check in the `main` branch ruleset to enforce it before merge. The same check runs for the merge queue if enabled. A push to `main` publishes only after verification passes.

## Documentation

The documentation site uses VitePress. From the repository root, run `bun install --cwd docs --frozen-lockfile` and `bun run --cwd docs dev` to edit the site locally. Run `bun run --cwd docs build` to check the static build and internal links. GitHub Actions deploys the site from `main`.

## Branches and pull requests

- Branch from an up-to-date `main` and name the branch after the kind of change: `feature/…`, `fix/…`, `refactor/…`, `docs/…` or `chore/…` (releases, dependency updates and other upkeep).
- One logical change per pull request. Unrelated fixes go in their own pull request.
- Pull request titles are short lowercase one-liners that say what changes, for example `fix percent changes one point too low`. Pull requests are squash-merged, so the title becomes the commit message on `main`.
- The description starts with one sentence on why, then one bullet per change a reader would notice. Always say what people running the app must do or will notice: config, env variables, compose, migrations, removed or renamed things, API changes, stored data. The pull request template has these headings.
- Leave version numbers alone; the maintainer bumps them when making a release.

By contributing, you agree that your contributions are licensed under the [GPL-3.0](LICENSE), like the rest of the project.
