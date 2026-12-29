# Doggofon with Docker Compose

This guide is for people who know Docker and want to write or change the files themselves. If you just want Doggofon to run,
take the [installation guide](INSTALL.md): its script does the same and explains what is wrong if something does not fit.

- [Quick run on your own computer](#quick-run-on-your-own-computer)
- [Permanent setup](#permanent-setup)
- [With your own reverse proxy](#with-your-own-reverse-proxy)
- [All settings](#all-settings)
- [Update, backup, removal](#update-backup-removal)

## Quick run on your own computer

To have a look at Doggofon, you need no domain, no HTTPS and no open ports. Save this as `compose.yaml` in an empty folder:

```yaml
name: doggofon-trial
services:
  doggofon:
    image: ghcr.io/tyesty/doggofon:latest
    container_name: doggofon
    init: true
    ports:
      - "127.0.0.1:8470:8470"     # the pages
      - "127.0.0.1:8555:8557/tcp" # live video; the different numbers are right
      - "127.0.0.1:8555:8555/udp"
    environment:
      DOGGOFON_URL: http://localhost:8470
      DOGGOFON_WEBRTC_CANDIDATES: 127.0.0.1:8555
    volumes:
      - data:/data
volumes:
  data:
```

Start it, and show the setup code:

```bash
docker compose up -d
```

```bash
docker compose logs doggofon
```

Open <http://localhost:8470>, enter the code and create your account. As a first camera, add
"iPhone, iPad or Mac" and choose "Use this device as the camera": the webcam of this computer then films in this window (use Chrome,
Edge or Firefox for it). Open the address in a second window to watch. Network cameras work, too.

This only works on this one computer. Phones and the app cannot reach it, because they need HTTPS.

<details>
<summary>The same without Compose</summary>

```bash
docker run -d --name doggofon --init \
  -p 127.0.0.1:8470:8470 -p 127.0.0.1:8555:8557/tcp -p 127.0.0.1:8555:8555/udp \
  -e DOGGOFON_URL=http://localhost:8470 -e DOGGOFON_WEBRTC_CANDIDATES=127.0.0.1:8555 \
  -v doggofon-trial:/data ghcr.io/tyesty/doggofon:latest
```

`docker logs doggofon` shows the setup code.

</details>

`docker compose down -v` removes the trial with everything in it. Passkeys belong to the address, so do this before you
start the permanent setup.

## Permanent setup

You need an address that points to your internet connection, and ports 80 and 443 (HTTPS) and 8555 (live video), TCP and UDP,
forwarded to this computer. The [installation guide](INSTALL.md#step-1-get-an-address) says how to get there.

1. Download [compose.yaml](compose.yaml) of the newest version to a folder of its own. You do not need to change it.

   ```bash
   curl -fsSLO https://github.com/tyesty/doggofon/releases/latest/download/compose.yaml
   ```

2. Create the file `.env` next to it, with your values:

   ```
   DOGGOFON_URL=https://doggofon.example.com
   DOGGOFON_IP=192.168.1.10
   COMPOSE_PROFILES=https
   DOGGOFON_BIND=127.0.0.1
   ```

3. Only you should be able to read it, because it may hold passwords later: `chmod 600 .env`
4. Start it with `docker compose up -d`. The setup code is in `docker compose logs doggofon`.

With `COMPOSE_PROFILES=https`, a second container (Caddy) gets a certificate and takes care of HTTPS.

## With your own reverse proxy

Leave `COMPOSE_PROFILES` empty, and send your address to port 8470 of this computer. Then `DOGGOFON_BIND` has to be the address at which
the proxy reaches it: `127.0.0.1` if it runs on this computer outside of Docker, otherwise `0.0.0.0`. Do not forward 8470 in the router.

If the proxy runs in Docker on the same computer, it can also reach Doggofon through a shared network, and no port 8470 is
needed. This is a complete file for that; the network `proxy` stands for the one of your proxy:

```yaml
name: doggofon
services:
  doggofon:
    image: ghcr.io/tyesty/doggofon:latest
    container_name: doggofon
    restart: unless-stopped
    init: true
    cap_drop: [ALL]
    security_opt: ["no-new-privileges:true"]
    mem_limit: 1536m
    ports:
      - "8555:8557/tcp"
      - "8555:8555/udp"
    environment:
      DOGGOFON_URL: https://doggofon.example.com
      DOGGOFON_WEBRTC_CANDIDATES: "192.168.1.10:8555 stun:8555"
      DOGGOFON_STUN: stun:stun.cloudflare.com:3478
      TZ: Europe/Berlin
    volumes:
      - data:/data
      - videos:/data/clips
    networks: [default, proxy]
volumes:
  data:
  videos:
networks:
  proxy:
    external: true
```

The target in the proxy is then `http://doggofon:8470`. Live video never goes through the proxy, but directly to port 8555.

## All settings

There are two kinds. The [first table](#in-env-for-the-supplied-composeyaml) is only understood by the supplied `compose.yaml`. All others are read by Doggofon itself:
with the supplied file they also go into `.env`, in a file of your own under `environment:`.

Put values with special characters in `.env` in single quotes: `NAME='pa$$word'`. After a change, `docker compose up -d` applies it.

### In `.env`, for the supplied compose.yaml

| Setting | Preset | What it does |
|---|---|---|
| `DOGGOFON_IP` | **required** | The IP address of this computer in your home network. Live video goes there when you are at home. |
| `COMPOSE_PROFILES` | empty | `https` starts Caddy for HTTPS. Leave it empty with a proxy or tunnel of your own. |
| `DOGGOFON_BIND` | `0.0.0.0` | From where port 8470 can be reached: `127.0.0.1` only from this computer, `0.0.0.0` from the whole network. |
| `DOGGOFON_PORT` | `8470` | Another port for the pages, if 8470 is taken. |
| `DOGGOFON_IMAGE` | `ghcr.io/tyesty/doggofon:latest` | A fixed version, such as `ghcr.io/tyesty/doggofon:0.20.0`. |
| `DOGGOFON_DATA_FOLDER` | a Docker volume | A folder for accounts, cameras and the timeline. It belongs on a built-in disk, not on a network share. |
| `DOGGOFON_VIDEOS_FOLDER` | a Docker volume | A folder for the videos, for example on a bigger disk. |
| `DOGGOFON_TZ` | `Europe/Berlin` | Your [time zone](https://en.wikipedia.org/wiki/List_of_tz_database_time_zones). |

Folders have to belong to user 1000, see [Own folders](OPTIONS.md#own-folders-for-data-and-videos).

### Basics

| Setting | Preset | What it does |
|---|---|---|
| `DOGGOFON_URL` | **required** | The address under which you open Doggofon, without a slash at the end. Except on `localhost`, it has to start with `https://`; passkeys, phones as cameras and the app need that. After a change, passkeys no longer fit and everybody needs a new link. |
| `DOGGOFON_KEEP_DAYS` | `30` | After how many days videos without a label are deleted. `0` keeps them forever. The timeline always stays. |
| `DOGGOFON_APP_URL` | empty | A link to the app, shown at the end of the setup. |
| `DOGGOFON_DEBUG` | empty | `1` writes more to the log. |
| `TZ` | `Europe/Berlin` | The time zone. The supplied `compose.yaml` sets it from `DOGGOFON_TZ`. |

### Live video

| Setting | Preset | What it does |
|---|---|---|
| `DOGGOFON_WEBRTC_CANDIDATES` | empty | Where viewers find the live video, separated by spaces: the address of this computer with port `8555`, and `stun:8555` for the address on the internet. The supplied `compose.yaml` sets it from `DOGGOFON_IP`. |
| `DOGGOFON_STUN` | empty; in the supplied file `stun:stun.cloudflare.com:3478` | The server that tells Doggofon and the phone their address on the internet. Empty asks nobody; then live video only works at home or through a VPN. |
| `DOGGOFON_TURN_URL` | empty | A relay for networks in which there is no direct way, such as `turn:turn.example.com:3478`. Several are separated by spaces. |
| `DOGGOFON_TURN_SECRET` | empty | For your own coturn, the same value as its `static-auth-secret`. |
| `DOGGOFON_TURN_USER`, `DOGGOFON_TURN_PASSWORD` | empty | Instead of the secret, for a relay with a fixed login. |
| `DOGGOFON_TURN_KEY`, `DOGGOFON_TURN_TOKEN` | empty | Instead of all that, a "Realtime TURN" key from Cloudflare. |

[Live picture when you are out](OPTIONS.md#live-picture-when-you-are-out) says when you need a relay.

### Signing in with a provider (OIDC)

Without these settings, Doggofon has accounts of its own, and nothing has to be set. In the provider, enter
`https://doggofon.example.com/auth/callback` as the callback address.

| Setting | Preset | What it does |
|---|---|---|
| `OIDC_ISSUER` | empty | The address of the provider. This switches it on. |
| `OIDC_CLIENT_ID` | required with a provider | The value the provider shows for Doggofon. |
| `OIDC_CLIENT_SECRET` | empty | The secret that belongs to it, if the provider gave you one. |
| `OIDC_ALLOWED_GROUP` | required with a provider | Only members of this group get in. `*` lets in everybody the provider knows, which with a public one is the whole world. |
| `OIDC_ADMIN_GROUP` | empty | Members of this group may change settings. **Without it, everybody who gets in may.** |
| `OIDC_NAME` | empty | What the button for signing in calls the provider. |
| `DOGGOFON_ACCOUNTS` | on without, off with a provider | `1` offers accounts of Doggofon next to the provider. |

### Notifications

Nothing has to be set for these: the app registers your Doggofon by itself. Only somebody who publishes an app of their own needs:

| Setting | Preset | What it does |
|---|---|---|
| `APNS_KEY` | empty | Apple's key for notifications, the `.p8` file as base64. |
| `APNS_KEY_ID`, `APNS_TEAM_ID` | empty | The names of the key and of the team at Apple. |
| `APNS_TOPIC` | the app of Doggofon | The bundle identifier of the app. |
| `DOGGOFON_RELAY_URL`, `DOGGOFON_RELAY_SECRET` | empty | To look after a [relay](../docs/server.md#the-relay) of your own. |

### Rarely needed

| Setting | Preset | What it does |
|---|---|---|
| `DOGGOFON_FURBO_LOGIN`, `DOGGOFON_FURBO_KEY`, `DOGGOFON_FURBO_LICENSE` | empty | For Furbo cameras. The published image does not have the library they need, so there they do nothing. |
| `DOGGOFON_TESTDATA` | empty | A folder with `.mp4` films that can be added as cameras, for development. |

The image also sets `DOGGOFON_SERVER`, `DOGGOFON_DATA`, `DOGGOFON_GO2RTC`, `DOGGOFON_ONNXRUNTIME`, `DOGGOFON_MODEL`, `DOGGOFON_VISION`,
`DOGGOFON_FURBO_LINK` and `DOGGOFON_FURBO_LIBRARY`. They say where its parts are. Leave them as they are.

### Ports, folders and limits in the compose file

| Entry | What it is for |
|---|---|
| `8470` | The pages and the app, without encryption. Only for this computer or your reverse proxy, never for the internet. |
| `8555:8557/tcp` | Live video in networks without UDP. Port 8557 of the container limits how many can connect, so do not write `8555:8555/tcp`. |
| `8555:8555/udp` | Live video, the usual way. |
| `/data` | Accounts, cameras, settings and the timeline. Without a volume here, everything is gone after an update. |
| `/data/clips` | The videos. A volume of its own is optional. |
| `mem_limit: 1536m` | The most memory Doggofon may use. If it needs more, Docker ends and restarts it. |
| `init`, `cap_drop`, `security_opt` | `init` cleans up ended helper programs. The others take away rights that Doggofon does not need. |

## Update, backup, removal

**Update.** Read [what is new](../CHANGELOG.md) and make a backup first. Then download `compose.yaml` again, if you use the supplied one, and run:

```bash
docker compose pull && docker compose up -d
```

`docker compose exec doggofon doggofon busy && echo recording` says whether a recording is running that this would interrupt.

**Backup.** Stop Doggofon, so that the database is complete, and save `/data` without the videos to the current folder:

```bash
docker compose stop doggofon && docker compose run --rm --no-deps -T --entrypoint tar doggofon cz -C /data --exclude=./clips . > doggofon-backup.tgz; docker compose start doggofon
```

The file contains the passwords of your cameras, so keep it safe.

**Nobody can sign in any more.** `docker compose exec doggofon doggofon access` prints a new link.

**Removal.** `docker compose down` keeps your data, `docker compose down -v` deletes it, except in folders of your own.
