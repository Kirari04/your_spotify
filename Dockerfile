FROM oven/bun:1.4.3-alpine AS bun

FROM node:26.14.0-alpine AS web
WORKDIR /src
COPY --from=bun /usr/local/bin/bun /usr/local/bin/bun
COPY package.json bun.lock ./
COPY web/package.json ./web/
RUN bun install --filter @your_spotify/web --frozen-lockfile
COPY web ./web
RUN bun run --cwd web build

FROM golang:1.27.5-alpine AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY cmd ./cmd
COPY internal ./internal
COPY --from=web /src/web/dist ./internal/webui/dist
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /yourspotify ./cmd/yourspotify

FROM alpine:3.23
RUN apk upgrade --no-cache && apk add --no-cache 'busybox>=1.37.0-r34'
RUN addgroup -S yourspotify && adduser -S -G yourspotify yourspotify \
    && mkdir /data && chown yourspotify:yourspotify /data
COPY --from=build /yourspotify /usr/local/bin/yourspotify
USER yourspotify
EXPOSE 8080
ENTRYPOINT ["/usr/local/bin/yourspotify"]
CMD ["serve"]
