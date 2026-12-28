#!/usr/bin/env bash
# Installs and looks after Doggofon. Start it in a folder of its own:
#   bash doggofon.sh          sets Doggofon up, step by step
#   bash doggofon.sh help     shows what else it can do
set -euo pipefail
cd "$(dirname "$0")"
source=${DOGGOFON_SOURCE:-https://raw.githubusercontent.com/tyesty/doggofon/main/deploy}
export COMPOSE_PROGRESS=${COMPOSE_PROGRESS:-quiet}

if [ -t 1 ]; then bold=$'\e[1m' red=$'\e[31m' green=$'\e[32m' yellow=$'\e[33m' off=$'\e[0m'; else bold='' red='' green='' yellow='' off=''; fi
title() { printf '\n%s%s%s\n' "$bold" "$1" "$off"; }
good() { printf '  %sOK%s    %s\n' "$green" "$off" "$1"; }
hint() { printf '  %sNOTE%s  %s\n' "$yellow" "$off" "$1"; }
bad() { printf '  %sWRONG%s %s\n' "$red" "$off" "$1"; }
stop() { printf '\n%s%s%s\n' "$red" "$1" "$off" >&2; exit 1; }
ask() { # question, preset; the answer is in $answer
  local preset=${2:-}
  if [ -n "$preset" ]; then printf '%s [%s]: ' "$1" "$preset"; else printf '%s: ' "$1"; fi
  IFS= read -r answer || stop "Stopped. Nothing was changed."
  answer=$(printf '%s' "${answer:-$preset}" | tr -d '[:space:]')
}
yes() { ask "$1 (yes/no)" "${2:-no}"; case $answer in y|Y|yes|Yes|YES|j|J|ja|Ja) return 0 ;; esac; return 1; }
setting() { [ -f .env ] || return 0; sed -n "s/^$1=//p" .env | tail -1; }
# Changes one line of the settings; without a value the line goes away.
put() { # name, value
  (umask 077; { grep -v "^$1=" .env || true; [ -z "${2:-}" ] || printf '%s=%s\n' "$1" "$2"; } > .env.new && mv .env.new .env)
}

need_docker() {
  command -v docker >/dev/null || stop "Docker is missing. Install it first, then start this again: https://docs.docker.com/engine/install/ (on a Mac: OrbStack or Docker Desktop)"
  docker compose version >/dev/null 2>&1 || stop "Docker Compose is missing. It comes with a current Docker: https://docs.docker.com/compose/install/"
  docker info >/dev/null 2>&1 && return
  case $(docker info 2>&1) in
    *"permission denied"*) stop "You may not use Docker yet. Start this with sudo, or run: sudo usermod -aG docker \$USER   and sign in to the computer again." ;;
    *) stop "Docker is installed but not running. Start it (on a Mac: open OrbStack or Docker Desktop), then start this again." ;;
  esac
}
start_it() { docker compose up -d --remove-orphans >/dev/null || stop "Docker could not start Doggofon. The reason is above. Your data is still there."; }
only_here() { [ -f .env ] || ! docker inspect doggofon >/dev/null 2>&1 || stop "There already is a Doggofon on this computer, in another folder. Use the script there."; }
need_setup() { [ -f .env ] && [ -f compose.yaml ] || stop "Doggofon is not set up in this folder yet. Start: bash doggofon.sh"; }

own_ip() {
  if command -v ip >/dev/null; then ip -4 route get 1.1.1.1 2>/dev/null | sed -n 's/.* src \([0-9.]*\).*/\1/p' | head -1
  elif command -v ipconfig >/dev/null; then ipconfig getifaddr "$(route -n get default 2>/dev/null | sed -n 's/.*interface: //p')" 2>/dev/null || true; fi
}
is_ip() { [[ $1 =~ ^([0-9]{1,3}\.){3}[0-9]{1,3}$ ]]; }
# Whether something listens on a port of this computer.
taken() { (exec 3<>"/dev/tcp/127.0.0.1/$1") 2>/dev/null; }

healthy() {
  printf '  Starting'
  for _ in $(seq 60); do
    if [ "$(docker inspect doggofon --format '{{.State.Health.Status}}' 2>/dev/null)" = healthy ]; then printf '\n'; good "Doggofon is running"; return 0; fi
    printf '.'; sleep 2
  done
  printf '\n'; bad "Doggofon does not start. Its last messages:"
  docker logs --tail 5 doggofon 2>&1 | sed 's/^/        /'
  return 1
}
# The setup code, as long as nobody has an account.
code() {
  [[ $(docker exec doggofon curl -s http://127.0.0.1:8470/auth/methods 2>/dev/null) == *'"setup":true'* ]] || return 0
  docker logs doggofon 2>&1 | sed -n 's/.*setup code: \([0-9 ]*[0-9]\).*/\1/p' | tail -1
}
recording() { docker exec doggofon doggofon busy >/dev/null 2>&1; }
not_while_recording() {
  recording || return 0
  hint "Doggofon is recording right now. This would leave a gap."
  yes "Continue anyway?" || stop "Stopped. Nothing was changed."
}

setup() {
  title "Doggofon: setup"
  need_docker
  case $(uname -m) in x86_64|amd64|aarch64|arm64) ;; *) stop "This system is 32-bit. Doggofon needs a 64-bit system." ;; esac
  memory=$(($(docker info --format '{{.MemTotal}}') / 1048576))
  [ "$memory" -ge 1800 ] || hint "Docker only has $memory MB of memory. Doggofon needs about 1500 MB for itself."
  if [ -f .env ]; then
    echo "  Doggofon is already set up here, for $(setting DOGGOFON_URL)."
    yes "Enter the settings again? Accounts and recordings stay." || { echo; usage; return; }
    not_while_recording
  fi
  only_here

  title "1. The address"
  echo "  Under which internet address will you open Doggofon? For example: doggofon.example.com"
  echo "  It must already belong to you. The guide says how to get one for free."
  local address='' ip='' https=''
  while :; do
    ask "  Address" "$(setting DOGGOFON_URL | sed 's#^https://##')"
    address=$(printf '%s' "$answer" | tr '[:upper:]' '[:lower:]' | sed -E 's#^https?://##; s#/.*$##')
    if is_ip "${address%%:*}"; then bad "That is an IP address. Doggofon needs a name, because HTTPS does not work without one."
    elif [[ ! $address =~ ^[a-z0-9]([a-z0-9-]*[a-z0-9])?(\.[a-z0-9]([a-z0-9-]*[a-z0-9])?)+(:[0-9]+)?$ ]]; then bad "That does not look like an address. It needs a dot and has no spaces."
    elif [[ $address =~ \.(local|lan|home|internal|box)$ ]]; then bad "This address only exists in your home network. It has to exist on the internet."
    else break; fi
  done

  title "2. This computer"
  echo "  Which IP address does this computer have in your home network? Usually the suggestion is right."
  while :; do ask "  IP address" "$(own_ip)"; ip=$answer; is_ip "$ip" && break; bad "An IP address looks like 192.168.1.10."; done

  title "3. The secure connection (HTTPS)"
  echo "  Doggofon can take care of HTTPS itself. Only say no if you already have a reverse proxy"
  echo "  or a tunnel, such as Nginx Proxy Manager, Traefik or Cloudflare Tunnel."
  local preset=yes; [ -f .env ] && [ -z "$(setting COMPOSE_PROFILES)" ] && preset=no
  if yes "  Shall Doggofon take care of HTTPS?" "$preset"; then https=https; fi
  [ -z "$https" ] || [[ $address != *:* ]] || stop "With HTTPS from Doggofon, the address must not end in a port. Start again and enter ${address%%:*}."

  local running=0; docker inspect doggofon >/dev/null 2>&1 && running=1
  if [ $running = 0 ]; then
    for port in 8470 8555 ${https:+80 443}; do
      ! taken "$port" || {
        [ "$port" != 80 ] && [ "$port" != 443 ] || stop "Another program on this computer already uses port $port, probably a reverse proxy. Start again, answer the last question with no, and enter Doggofon in that program."
        stop "Another program on this computer already uses port $port. End it, then start this again."
      }
    done
  fi

  refresh
  [ -f compose.yaml ] || stop "The file compose.yaml could not be downloaded. Is this computer online?"
  # Whatever else was entered by hand stays.
  local rest=''; [ ! -f .env ] || rest=$(grep -vE '^(DOGGOFON_URL|DOGGOFON_IP|COMPOSE_PROFILES|DOGGOFON_BIND)=' .env || true)
  # Without HTTPS, only a reverse proxy may reach Doggofon. If Doggofon has its own, nobody else has to.
  local bind=0.0.0.0; [ -z "$https" ] || bind=127.0.0.1
  (umask 077; { printf 'DOGGOFON_URL=https://%s\nDOGGOFON_IP=%s\nCOMPOSE_PROFILES=%s\nDOGGOFON_BIND=%s\n' "$address" "$ip" "$https" "$bind"; [ -z "$rest" ] || printf '%s\n' "$rest"; } > .env.new && mv .env.new .env)

  title "4. Start"
  # A new version only comes with "update", which makes a safety copy first.
  if [ $running = 0 ]; then echo "  This downloads a few hundred megabytes. That can take some minutes."; fi
  COMPOSE_PROGRESS=auto docker compose pull --policy missing || stop "The download did not work. The reason is above. Then start this again."
  start_it
  [ -n "$https" ] || docker rm -f doggofon-https >/dev/null 2>&1 || true
  healthy || exit 1

  title "5. Your router"
  if [ -n "$https" ]; then
    echo "  Open the settings of your router and forward these ports to $ip:"
    echo "    80   TCP            for the certificate"
    echo "    443  TCP and UDP    for the pages and the app"
  else
    echo "  In your reverse proxy or tunnel, send $address to http://$ip:8470"
    echo "  and forward this port in your router to $ip, if you can:"
  fi
  echo "    8555 TCP and UDP    for the live picture when you are out"
  ask "  Press Enter when that is done, or to do it later" ""

  connection || true
  title "6. The first account"
  local c; c=$(code)
  echo "  Open      ${bold}https://$address${off}"
  [ -z "$c" ] || echo "  Code      ${bold}$c${off}"
  echo
  echo "  Everything else happens in the browser. Later, 'bash doggofon.sh help' shows how to update and back up."
}

connection() {
  title "Connection"
  local url host ok=0 said; url=$(setting DOGGOFON_URL); host=${url#https://}; host=${host%%:*}
  if ! docker exec doggofon getent hosts "$host" >/dev/null 2>&1; then
    bad "The address $host does not exist, or not yet."
    echo "        Check it at the provider of your address. It has to point to your internet connection."
    return 1
  fi
  good "The address $host exists"
  # A new certificate takes a moment.
  for _ in 1 2 3 4 5 6; do
    if [ "$(curl -fs -m 5 "$url/healthz" 2>/dev/null)" = ok ]; then ok=1; break; fi
    [ -n "$(setting COMPOSE_PROFILES)" ] || break
    sleep 5
  done
  if [ $ok = 1 ]; then good "$url leads to Doggofon"; return 0; fi
  said=$(curl -sS -m 5 -o /dev/null "$url/healthz" 2>&1 || true)
  bad "$url does not lead to Doggofon from here."
  case $said in
    *certificate*|*SSL*|*TLS*) echo "        There is no valid certificate yet. Are ports 80 and 443 forwarded to $(setting DOGGOFON_IP)?" ;;
    *refused*|*"timed out"*|*"Timeout"*|*"onnect to"*) echo "        Nobody answers. Are the ports forwarded in the router, and does the address point to your connection?" ;;
    *) echo "        Something else answers there. Check the target in your reverse proxy: http://$(setting DOGGOFON_IP):8470" ;;
  esac
  echo "        Some routers do not let you use your own address at home. So also try it on your phone, without Wi-Fi."
  echo "        Then check again with: bash doggofon.sh check"
  return 1
}

check() {
  need_docker; need_setup
  title "Doggofon"
  local state ip now free wrong=0
  state=$(docker inspect doggofon --format '{{if .State.Running}}{{.State.Health.Status}}{{end}}' 2>/dev/null || true)
  case $state in
    healthy) good "It is running" ;;
    '') bad "It is switched off. Start it with: bash doggofon.sh start"; return 1 ;;
    *) bad "It is not ready ($state). Its last messages:"; docker logs --tail 5 doggofon 2>&1 | sed 's/^/        /'; return 1 ;;
  esac
  ip=$(setting DOGGOFON_IP); now=$(own_ip)
  if [ -z "$now" ] || [ "$ip" = "$now" ]; then good "The IP address is $ip"
  else
    bad "This computer now has the IP address $now, but the settings still say $ip."
    if yes "        Correct that now?" yes; then
      not_while_recording
      put DOGGOFON_IP "$now"
      start_it; healthy || return 1
      echo "        In your router, the ports also have to lead to $now. Tell it to always give this computer the same address."
    fi
  fi
  if taken 8555; then good "The port for the live picture is open on this computer"; else bad "Port 8555 for the live picture does not answer"; wrong=1; fi
  free=$(docker exec doggofon df -Pm /data/clips | awk 'NR==2 {print $4}')
  if [ "$free" -lt 2000 ]; then hint "Only $free MB are free for videos."; else good "There is enough space for videos ($((free / 1024)) GB)"; fi
  connection || wrong=1
  local c; c=$(code)
  if [ -n "$c" ]; then title "First account"; echo "  Nobody has an account yet. Open $(setting DOGGOFON_URL) and enter the code ${bold}$c${off}"; fi
  return $wrong
}

# Whether a backup has the database in it and is not cut off.
complete() { local list; list=$(tar tzf "$1/data.tgz" 2>/dev/null) && [[ $list == *doggofon.db* ]]; }

# Writes everything to a folder: the data, and the settings next to it.
save() { # folder, further options for tar
  local to=$1; shift
  (umask 077; mkdir -p backups && mkdir "$to" && cp .env compose.yaml "$to/" &&
    docker compose run --rm --no-deps -T --entrypoint tar doggofon cz "$@" -C /data . > "$to/data.tgz") && complete "$to"
}

# Gets the newest compose.yaml and script. Files that somebody changed stay as they are.
refresh() {
  local new; new=$(mktemp -d)
  if curl -fsSL -m 30 "$source/compose.yaml" -o "$new/compose.yaml" 2>/dev/null && grep -q '^services:' "$new/compose.yaml"; then
    if [ ! -f compose.yaml ] || cmp -s compose.yaml .compose.original; then
      cp "$new/compose.yaml" compose.yaml; cp "$new/compose.yaml" .compose.original
    elif ! cmp -s compose.yaml "$new/compose.yaml" && ! cmp -s compose.yaml.new "$new/compose.yaml"; then
      cp "$new/compose.yaml" compose.yaml.new
      hint "There is a new compose.yaml, but yours was changed by hand. The new one is in compose.yaml.new."
    fi
  fi
  # Replacing the file as a whole does not disturb the script that is running.
  if curl -fsSL -m 30 "$source/doggofon.sh" -o "$new/doggofon.sh" 2>/dev/null && [ "$(tail -1 "$new/doggofon.sh")" = "$(tail -1 doggofon.sh)" ] && bash -n "$new/doggofon.sh" 2>/dev/null && ! cmp -s doggofon.sh "$new/doggofon.sh"; then
    cp "$new/doggofon.sh" .doggofon.new && mv .doggofon.new doggofon.sh
  fi
  rm -rf "$new"
}

update() {
  need_docker; need_setup; not_while_recording
  title "Update"
  refresh
  put DOGGOFON_IMAGE # whoever went back to an older version now wants a new one
  docker compose pull --quiet || stop "The new version could not be downloaded. Doggofon runs on as before."
  local old new stamp to; old=$(docker inspect doggofon --format '{{.Image}}' 2>/dev/null || true)
  new=$(docker image inspect "$(docker compose config --images doggofon | head -1)" --format '{{.Id}}')
  if [ "$old" = "$new" ]; then
    start_it # the part for HTTPS may be new
    good "You already have the newest version"; return
  fi
  stamp=$(date +%Y-%m-%d-%H%M%S); to=backups/before-update-$stamp
  # "start" brings back the version from before, "up" would take the new one.
  trap 'docker compose start >/dev/null 2>&1' EXIT
  docker compose stop doggofon >/dev/null 2>&1
  save "$to" --exclude=./clips || { rm -rf "$to"; stop "The safety copy did not work. Is the disk full? The update was not made."; }
  if [ -n "$old" ] && docker tag "$old" "doggofon:before-$stamp"; then echo "doggofon:before-$stamp" > "$to/image"; fi
  trap - EXIT
  start_it
  healthy || stop "To go back to the version and the data from before: bash doggofon.sh restore $to"
  good "Accounts and history from before are kept in $to"
  # The last three are enough.
  local folder
  for folder in $(ls -d backups/before-update-*/ | sort -r | tail -n +4); do
    [ ! -f "$folder/image" ] || docker rmi "$(cat "$folder/image")" >/dev/null 2>&1 || true
    rm -rf "$folder"
  done
}

backup() {
  need_docker; need_setup; not_while_recording
  title "Backup"
  local to; to=backups/$(date +%Y-%m-%d-%H%M%S)
  [ ! -e "$to" ] || stop "There already is a backup from this second. Start this again."
  trap 'docker compose start >/dev/null 2>&1' EXIT
  docker compose stop doggofon >/dev/null 2>&1
  save "$to" || { rm -rf "$to"; stop "The backup did not work. Is the disk full?"; }
  docker compose start >/dev/null 2>&1
  trap - EXIT
  healthy
  good "Saved in $PWD/$to ($(du -sh "$to" | cut -f1 | tr -d ' '))"
  echo "        Copy this folder to another device. It contains the passwords of your cameras."
}

# Runs in the container: puts aside what a backup replaces, and gets it back if that fails.
aside='cd /data && if [ -e .before/doggofon.db ]; then rm -f doggofon.db* && mv .before/* .; fi; rm -rf .before'
unpack="$aside"' && mkdir .before && for f in doggofon.db* access.key; do [ ! -e "$f" ] || mv "$f" .before/; done && tar xz && rm -rf .before'
in_data() { docker compose run --rm --no-deps -T --entrypoint sh doggofon -c "$1"; }

restore() {
  need_docker
  local from=${1:-}
  if [ -z "$from" ]; then
    echo "Which backup? For example: bash doggofon.sh restore backups/2026-12-29-210000"
    ls -d backups/*/ 2>/dev/null | sed 's/^/  /' || true; exit 1
  fi
  complete "$from" || stop "There is no complete backup in $from."
  only_here
  not_while_recording
  title "Restore"
  echo "  This replaces accounts, cameras and history with those from the backup."
  echo "  Only use backups that you made yourself."
  yes "Continue?" || stop "Stopped. Nothing was changed."
  if [ ! -f .env ]; then # another computer
    (umask 077; cp "$from/.env" .env; cp "$from/compose.yaml" compose.yaml)
    put DOGGOFON_IMAGE
    local now; now=$(own_ip)
    [ -z "$now" ] || put DOGGOFON_IP "$now"
  elif [ -f "$from/image" ] && docker image inspect "$(cat "$from/image")" >/dev/null 2>&1; then
    put DOGGOFON_IMAGE "$(cat "$from/image")"
    hint "This also brings back the version from before that update. 'bash doggofon.sh update' gets the newest one again."
  fi
  trap 'in_data "$aside" >/dev/null 2>&1; docker compose up -d >/dev/null 2>&1' EXIT
  docker compose stop doggofon >/dev/null 2>&1 || true
  in_data "$unpack" < "$from/data.tgz" || stop "Restoring did not work. The reason is above. Everything is as it was before."
  trap - EXIT
  start_it
  healthy
  good "Restored from $from"
}

usage() {
  cat <<T
${bold}bash doggofon.sh …${off}
  setup            set up Doggofon, or change the address
  check            find out what is wrong
  update           get the newest version
  backup           save everything to a folder
  restore <folder> get a backup back
  access [name]    a new link for somebody who cannot sign in any more
  stop | start     switch Doggofon off and on
  logs             show the messages of Doggofon
T
}

case ${1:-setup} in
  setup) setup ;;
  check) check ;;
  update) update ;;
  backup) backup ;;
  restore) restore "${2:-}" ;;
  access) need_docker; need_setup; shift; docker exec doggofon doggofon access "$@" ;;
  start) need_docker; need_setup; not_while_recording; start_it; healthy ;;
  stop) need_docker; need_setup; not_while_recording; docker compose stop ;;
  logs) need_docker; need_setup; docker compose logs --tail 100 -f doggofon ;;
  help|-h|--help) usage ;;
  *) usage; exit 1 ;;
esac
