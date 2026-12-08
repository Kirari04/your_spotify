# Local development

Use Node.js from `.node-version`, Corepack, and MongoDB 8. Install workspace dependencies from the repository root.

```sh
corepack enable
pnpm install --frozen-lockfile
pnpm -r --if-present typecheck
pnpm -r --if-present build
```

Set the server environment variables from the [README](README.md#environment). For MongoDB running on the same host, use `MONGO_ENDPOINT=mongodb://127.0.0.1:27017/your_spotify`. Set `API_ENDPOINT=http://127.0.0.1:8080` and `CLIENT_ENDPOINT=http://127.0.0.1:3000` for local development.

Run the database migrations once, then start the API and frontend in separate terminals.

```sh
pnpm --filter @your_spotify/server migrate
pnpm --filter @your_spotify/server dev
pnpm --filter @your_spotify/client start
```

The frontend reads its API URL from `apps/client/public/variables.js` during development. For a production build, configure the corresponding file in `apps/client/build` and serve that directory with an HTML fallback for client-side routes.
