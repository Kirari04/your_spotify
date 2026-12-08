# Local installation without Docker

Install Go, Node.js, and Bun using the versions in [go.mod](https://github.com/Kirari04/your_spotify/blob/main/go.mod), [.node-version](https://github.com/Kirari04/your_spotify/blob/main/.node-version), and [package.json](https://github.com/Kirari04/your_spotify/blob/main/package.json). Clone the [repository](https://github.com/Kirari04/your_spotify) and run the commands below from its root.

[Create a Spotify application](./installation.md#configure-spotify) and export `SPOTIFY_PUBLIC` and `SPOTIFY_SECRET` in the shell. To sign in locally, register `http://127.0.0.1:8080/oauth/spotify/callback` for your Spotify application. See [deployment configuration](./go-rewrite.md) for a different public origin.

```bash [Bun]
bun install --frozen-lockfile
./dev.sh
```

Open `http://127.0.0.1:8080`. The script builds the Vue assets and serves them through Go. It stores data in `.local-data` unless `DATA_DIR` is set.

To build a binary with the dashboard embedded, run these from the repository root:

```bash [Go binary ~vscode-icons:file-type-go~]
bun run --cwd apps/web build
mkdir -p internal/webui/dist
cp -R apps/web/dist/. internal/webui/dist/
CGO_ENABLED=0 go build -o /tmp/yourspotify ./cmd/yourspotify
/tmp/yourspotify --data-dir "$PWD/.local-data" serve
```

Keep the data directory on a local disk and back it up separately from the executable.
