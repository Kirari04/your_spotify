# Contributing

Report bugs and suggest features in [GitHub Issues](https://github.com/Kirari04/your_spotify/issues/new/choose). If a bug also affects the [original project](https://github.com/Yooooomi/your_spotify), report it there too.

See [AGENTS.md](AGENTS.md) for the codebase layout and conventions.

## Develop

Install Make and the versions of Go, Node.js, and Bun specified in [go.mod](go.mod), [.node-version](.node-version), and [package.json](package.json). Run `make dev` from the repository root and open `http://127.0.0.1:8080`. Air rebuilds Go on source changes, and Vite updates Vue in the browser. SQLite data stays in `.local-data`.

To sign in during development, set `SPOTIFY_PUBLIC` and `SPOTIFY_SECRET` and register `http://127.0.0.1:8080/oauth/spotify/callback` for your Spotify app. Follow the [Docker Compose guide](docs/installation.md) for deployment. To test the container from your checkout, put your [instance settings](docs/go-rewrite.md) in `.env` and run `make up`.

## Common commands

Run `make help` for all targets.

- `make check` runs the Go, Vue, and Chromium checks.
- `make generate` regenerates SQLite and RPC bindings. Commit the generated files with the SQL or Protobuf changes.
- `make build` builds the Docker image. `make smoke` also tests installation, migration, and restore.
- `make docs` previews the docs. `make docs-build` builds them and checks links.

## Open a pull request

- Branch from an up-to-date `main`. Start the branch name with `feature/`, `fix/`, `refactor/`, `docs/`, or `chore/`.
- Keep each pull request focused on one change. The short, lowercase pull request title becomes the squash commit message.
- Follow the [pull request template](.github/pull_request_template.md). Explain why the change is needed, summarize what changes, and note anything people running the app need to know or do.
- Leave version bumps to the maintainer.

By contributing, you agree that your contributions are licensed under the [GPL-3.0](LICENSE), like the rest of the project.
