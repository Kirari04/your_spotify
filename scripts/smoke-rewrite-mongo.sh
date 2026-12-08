#!/usr/bin/env bash
set -euo pipefail

image=${1:?Pass the rewrite image to smoke-test}
network=$(docker network create "yourspotify-mongo-fixture-$BASHPID")
mongo=
app=
volume=
restored=
cleanup() {
  [[ -z "$app" ]] || docker rm --force --volumes "$app" >/dev/null
  [[ -z "$restored" ]] || docker volume rm "$restored" >/dev/null
  [[ -z "$volume" ]] || docker volume rm "$volume" >/dev/null
  [[ -z "$mongo" ]] || docker rm --force --volumes "$mongo" >/dev/null
  docker network rm "$network" >/dev/null
}
trap cleanup EXIT

mongo=$(docker run --detach --network "$network" --network-alias mongo mongo:4.4 \
  --setParameter ttlMonitorEnabled=false)
for _ in {1..30}; do
  if docker exec "$mongo" mongo --quiet --eval 'quit(db.runCommand({ping:1}).ok ? 0 : 1)' >/dev/null 2>&1; then
    break
  fi
  sleep 1
done

docker exec --interactive "$mongo" mongo --quiet <<'JS'
const schemas = {
  upstream: "1708973485302-add_language_to_user.js",
  hanuta: "1795287113610-normalize_isrcs.js",
};
for (const name of Object.keys(schemas)) {
  const fixture = db.getSiblingDB(name);
  const owner = ObjectId("000000000000000000000001");
  fixture.migrations.insertOne({lastRun: schemas[name]});
  fixture.users.insertOne({_id: owner, username: "Fixture", spotifyId: "fixture-user", publicToken: "fixture-share", admin: true});
  fixture.artists.insertOne({id: "artist", name: "Fixture Artist"});
  fixture.albums.insertOne({id: "album", name: "Fixture Album", artists: ["artist"]});
  fixture.tracks.insertOne({id: "track", name: "Fixture Track", album: "album", artists: ["artist"], duration_ms: 100000});
  const play = {
    owner, id: "track", albumId: "album", primaryArtistId: "artist",
    artistIds: ["artist"], played_at: ISODate("2025-01-02T03:04:05.000Z"), durationMs: 100000,
  };
  fixture.infos.insertMany([play, {...play}, {...play, blacklistedBy: name === "upstream" ? "unknown" : ["unknown"]}]);
  fixture.createUser({user: "fixture-reader", pwd: "fixture-password", roles: ["read"]});
}
JS

check_overview() {
  local address overview calendar pattern
  address="http://$(docker port "$app" 8080/tcp)"
  for _ in {1..30}; do
    if curl --fail --silent "$address/healthz" >/dev/null; then
      break
    fi
    if [[ $(docker inspect --format '{{.State.Running}}' "$app") != true ]]; then
      docker logs "$app"
      exit 1
    fi
    sleep 1
  done
  curl --fail --silent --show-error "$address/share/fixture-share" >/dev/null
  calendar=$(curl --fail --silent --show-error \
    --header 'Content-Type: application/json' --header 'Connect-Protocol-Version: 1' \
    --header 'X-YourSpotify-Share-Token: fixture-share' \
    --data '{}' "$address/api/yourspotify.v1.StatisticsService/GetShareInfo")
  python3 -c 'import json, sys; data = json.load(sys.stdin); assert data["weekStartsOn"] == 1' <<< "$calendar"
  overview=$(curl --fail --silent --show-error \
    --header 'Content-Type: application/json' --header 'Connect-Protocol-Version: 1' \
    --header 'X-YourSpotify-Share-Token: fixture-share' \
    --data '{}' "$address/api/yourspotify.v1.StatisticsService/GetOverview")
  python3 -c 'import json, sys; data = json.load(sys.stdin); assert data["total"]["listens"] == "2"' <<< "$overview"
  pattern=$(curl --fail --silent --show-error \
    --header 'Content-Type: application/json' --header 'Connect-Protocol-Version: 1' \
    --header 'X-YourSpotify-Share-Token: fixture-share' \
    --data '{"kind":"CATALOG_KIND_TRACK","id":"track"}' \
    "$address/api/yourspotify.v1.StatisticsService/GetItemListeningPattern")
  python3 -c '
import json, sys
data = json.load(sys.stdin)
for series in ("item", "overall"):
    for buckets, size in (("weekdays", 7), ("hours", 24)):
        rows = data[series][buckets]
        assert len(rows) == size
        assert sum(int(row.get("listens", 0)) for row in rows) == 3
' <<< "$pattern"
}

for edition in upstream hanuta; do
  volume=$(docker volume create)
  migration=(
    docker run --rm --network "$network" --volume "$volume:/data"
    --env "MONGO_ENDPOINT=mongodb://fixture-reader:fixture-password@mongo:27017/$edition"
    "$image" migrate-mongo --mongo-db "$edition" --batch-rows 1
  )
  report=$("${migration[@]}")
  [[ "$report" == *"1 accounts and 3 listens"* ]]
  case "$edition" in
    upstream) [[ "$report" == *"upstream-1.20.0"* ]] ;;
    hanuta) [[ "$report" == *"hanuta-compatible"* ]] ;;
  esac
  [[ $("${migration[@]}") == *"validated MongoDB migration"* ]]

  app=$(docker run --detach --publish 127.0.0.1::8080 --volume "$volume:/data" \
    --env DISABLE_MUSICBRAINZ=true "$image")
  check_overview
  docker exec "$app" /usr/local/bin/yourspotify backup /data/fixture-backup.sqlite
  docker exec "$app" test -s /data/fixture-backup.sqlite
  docker stop --time 20 "$app" >/dev/null
  [[ $(docker inspect --format '{{.State.ExitCode}}' "$app") == 0 ]]
  docker rm "$app" >/dev/null
  app=

  restored=$(docker volume create)
  docker run --rm --entrypoint /bin/sh \
    --volume "$volume:/backup:ro" --volume "$restored:/data" "$image" \
    -c 'cp /backup/fixture-backup.sqlite /data/yourspotify.sqlite'
  app=$(docker run --detach --publish 127.0.0.1::8080 --volume "$restored:/data" \
    --env DISABLE_MUSICBRAINZ=true "$image")
  check_overview
  docker rm --force "$app" >/dev/null
  app=
  docker volume rm "$restored" >/dev/null
  restored=
  docker volume rm "$volume" >/dev/null
  volume=
done
