#!/bin/sh
# Collects the licenses of everything that ends up in the image. Usage: licenses.sh go|go2rtc|npm|parts <target>
set -eu
target=$2
mkdir -p "$target"
take() { # name folder
  find "$2" -maxdepth 1 -type f \( -iname 'licen[cs]e*' -o -iname 'copying*' -o -iname 'notice*' -o -iname 'patents*' -o -iname 'edl-*' -o -iname 'epl-*' \) > /tmp/files
  while read -r f; do mkdir -p "$target/$1" && cp "$f" "$target/$1/" && chmod 644 "$target/$1/$(basename "$f")"; done < /tmp/files
  [ -d "$target/$1" ] || { echo "no license: $1" >&2; missing=1; }
}
missing=0
case $1 in
go)
  take go "$(go env GOROOT)"
  go list -deps -f '{{with .Module}}{{if not .Main}}{{.Path}} {{.Dir}}{{end}}{{end}}' ./cmd/doggofon | sort -u > /tmp/list
  while read -r name folder; do [ -z "$name" ] || take "$name" "$folder"; done < /tmp/list ;;
go2rtc)
  # Its release is one file with all its libraries inside and without their licenses. Same version as in fetch-tools.sh.
  source=$(mktemp -d)
  cp -R "$(go mod download -json github.com/AlexxIT/go2rtc@v1.11.0 | sed -n 's/^\t"Dir": "\(.*\)",*$/\1/p')/." "$source"
  chmod -R u+w "$source"
  take go2rtc "$source"
  take go2rtc-g722 "$source/pkg/g722"
  (cd "$source" && GOOS=linux go list -deps -f '{{with .Module}}{{if not .Main}}{{.Path}} {{.Dir}}{{end}}{{end}}' .) | sort -u > /tmp/list
  [ -s /tmp/list ] || { echo "no libraries of go2rtc" >&2; missing=1; }
  while read -r name folder; do [ -z "$name" ] || take "$name" "$folder"; done < /tmp/list
  rm -rf "$source" ;;
npm)
  npm ls --omit=dev --all --parseable | tail -n +2 | sort -u > /tmp/list
  while read -r folder; do take "${folder##*node_modules/}" "$folder"; done < /tmp/list ;;
parts)
  fetch() { curl -fsSL -o "$target/$1" "$2" && echo "$3  $target/$1" | sha256sum -c - >/dev/null; }
  fetch onnxruntime.txt https://raw.githubusercontent.com/microsoft/onnxruntime/v1.32.0/LICENSE 2f07c72751aed99790b8a4869cf2311df85a860b22ded05fa22803587a48922c
  fetch onnxruntime-third-party.txt https://raw.githubusercontent.com/microsoft/onnxruntime/v1.32.0/ThirdPartyNotices.txt d8696258afcf9df7827a5e01d6b6d55ee9b461b4e82020f5f48242deb9cc2270
  fetch apache-2.0-yolox-yamnet.txt https://raw.githubusercontent.com/Megvii-BaseDetection/YOLOX/0.1.1rc0/LICENSE 577c03d505ec80f667ebf96ebd0cc4f6825c817ca1088ee348c48aaabd51bd92 ;;
esac
exit $missing
