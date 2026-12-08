#!/usr/bin/env bash
set -euo pipefail

image=${1:?Pass the rewrite image to smoke-test}
container=$(docker run --detach --publish 127.0.0.1::8080 --volume /data "$image")
cleanup() { docker rm --force --volumes "$container" >/dev/null; }
trap cleanup EXIT

address="http://$(docker port "$container" 8080/tcp)"
for _ in {1..30}; do
  if curl --fail --silent "$address/healthz" >/dev/null; then
    break
  fi
  if [[ $(docker inspect --format '{{.State.Running}}' "$container") != true ]]; then
    docker logs "$container"
    exit 1
  fi
  sleep 1
done
curl --fail --silent --show-error "$address/healthz" >/dev/null

page=$(curl --fail --silent --show-error "$address/history")
asset=$(sed -nE 's|.*src="(/assets/[^" ]+\.js)".*|\1|p' <<< "$page" | head -n1)
[[ -n "$asset" ]]
curl --fail --silent --show-error "$address$asset" >/dev/null

session=$(curl --fail --silent --show-error \
  --header 'Content-Type: application/json' --header 'Connect-Protocol-Version: 1' \
  --data '{}' "$address/api/yourspotify.v1.SessionService/GetSession")
[[ "$session" == '{}' ]]

[[ $(docker exec "$container" id -u) != 0 ]]
docker exec "$container" /usr/local/bin/yourspotify backup /data/smoke-backup.sqlite
docker exec "$container" test -s /data/smoke-backup.sqlite
docker stop --time 20 "$container" >/dev/null
[[ $(docker inspect --format '{{.State.ExitCode}}' "$container") == 0 ]]
