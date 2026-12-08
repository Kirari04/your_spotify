# Local installation without Docker

Install Go, Node.js, and Bun using the versions in [go.mod](go.mod), [.node-version](.node-version), and [package.json](package.json). Bun installs frontend dependencies and runs the build tools with Node.js.

Set `SPOTIFY_PUBLIC` and `SPOTIFY_SECRET` in the shell. To sign in locally, register `http://127.0.0.1:8080/oauth/spotify/callback` for your Spotify application. See [deployment configuration](docs/go-rewrite.md) for a different public origin.

```bash
bun install --frozen-lockfile
./dev.sh
```

Open `http://127.0.0.1:8080`. The script builds the Vue assets and serves them through Go. It stores data in `.local-data` unless `DATA_DIR` is set.

To build a binary with the dashboard embedded, run these from the repository root:

```bash
bun run --cwd apps/web build
mkdir -p internal/webui/dist
cp -R apps/web/dist/. internal/webui/dist/
CGO_ENABLED=0 go build -o /tmp/yourspotify ./cmd/yourspotify
/tmp/yourspotify --data-dir "$PWD/.local-data" serve
```

Keep the data directory on a local disk and back it up separately from the executable.
