#!/usr/bin/env bash
# Checks an image for other people before it is published: check-image.sh <image> <amd64|arm64>
set -euo pipefail
image=$1 arch=$2 name=doggofon-check-$$
trap 'docker rm -f "$name" >/dev/null 2>&1 || true' EXIT
[ "$(docker image inspect "$image" --format '{{.Architecture}}')" = "$arch" ] || { echo "not for $arch" >&2; exit 1; }
docker run -d --name "$name" --cap-drop ALL -e DOGGOFON_URL=http://localhost:8470 "$image" >/dev/null
for _ in $(seq 30); do
  state=$(docker inspect "$name" --format '{{.State.Health.Status}}')
  [ "$state" = healthy ] && break
  sleep 2
done
[ "$state" = healthy ] || { docker logs "$name"; echo "does not start" >&2; exit 1; }
docker exec "$name" sh -c '
  set -e
  no() { echo "$1" >&2; exit 1; }
  # What may not be passed on
  [ -z "$(find / -xdev -name "libIOTC*" 2>/dev/null)" ] || no "library of ThroughTek inside"
  # The licenses of what is inside
  d=/usr/share/doc/doggofon
  for f in LICENSE NOTICE onnxruntime.txt onnxruntime-third-party.txt apache-2.0-yolox-yamnet.txt go/go go2rtc/go2rtc go2rtc/github.com/pion/webrtc web/react; do
    [ -e "$d/$f" ] || no "license missing: $f"
  done
  for p in $(dpkg-query -W -f "\${Package}\n"); do [ -e "/usr/share/doc/$p/copyright" ] || no "license missing: $p"; done
  curl -fs http://127.0.0.1:8470/licenses.txt | grep -q "=== go2rtc/go2rtc/LICENSE ===" || no "the web page does not show the licenses"
'
echo "$image is fine for $arch"
