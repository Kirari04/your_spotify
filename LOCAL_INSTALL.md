# Local installation without Docker

Install Go using the version in [go.mod](go.mod), and Node.js using [.node-version](.node-version). The frontend build uses pnpm through Corepack.

Set `SPOTIFY_PUBLIC` and `SPOTIFY_SECRET` in the shell. To sign in locally, register `http://127.0.0.1:8080/oauth/spotify/callback` for your Spotify application. See [deployment configuration](docs/go-rewrite.md) for a different public origin.

```bash
corepack pnpm install --frozen-lockfile
./dev.sh
```

Open `http://127.0.0.1:8080`. The script builds the Vue assets and serves them through Go. It stores data in `.local-data` unless `DATA_DIR` is set.

To build a binary with the dashboard embedded, run these from the repository root:

```bash
corepack pnpm --dir apps/web build
mkdir -p internal/webui/dist
cp -R apps/web/dist/. internal/webui/dist/
CGO_ENABLED=0 go build -o /tmp/yourspotify ./cmd/yourspotify
/tmp/yourspotify --data-dir "$PWD/.local-data" serve
```

Keep the data directory on a local disk and back it up separately from the executable.
