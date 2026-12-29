# More options

Most people do not need this page. The [installation guide](INSTALL.md) is enough.

Settings are in the file `.env` in your folder `doggofon`, one per line. Put passwords in single quotes, as in `NAME='pa$$word'`. After a change, run `docker compose up -d`.

## Without open ports

If you cannot or do not want to open ports in the router, there are two ways:

- **A tunnel**, for example [Cloudflare Tunnel](https://developers.cloudflare.com/cloudflare-one/networks/connectors/cloudflare-tunnel/). You need a Cloudflare account and a domain there. Send the address to `http://` and the IP address of your computer with port `8470`. All pages and recordings then pass through Cloudflare.
- **A VPN** to your home, for example WireGuard, which many routers have built in. Then Doggofon only works while the VPN is on, and you still need a reverse proxy with a certificate for your address.

In both cases, set `COMPOSE_PROFILES=` and `DOGGOFON_BIND=0.0.0.0` in `.env`.

## With your own reverse proxy

Set `COMPOSE_PROFILES=` and `DOGGOFON_BIND=0.0.0.0` in `.env`. In your reverse proxy, such as Nginx Proxy Manager or Traefik, send the address to `http://` and the IP address of your computer with port `8470`. Port 8470 itself does not belong on the internet, because it has no encryption. If the reverse proxy runs on the same computer, not in Docker, `DOGGOFON_BIND=127.0.0.1` closes it for all others. If it runs in Docker, there is [a file for that](COMPOSE.md#with-your-own-reverse-proxy).

If another program uses port 8470, choose another one with `DOGGOFON_PORT=8480`.

## Live picture when you are out

The live picture does not go through your address, but directly from your computer to the phone. If port 8555 (TCP and UDP) is forwarded in the router, this always works. Without it, Doggofon finds a direct way in many networks, but not in all. Then a relay (TURN server) can pass the picture on. It has to be reachable from the internet, so your own one belongs on a rented server. The video stays encrypted on the way.

- **Your own [coturn](https://github.com/coturn/coturn)**, with `use-auth-secret` and `static-auth-secret=…` in its configuration. The secret is the same in both places:

  ```
  DOGGOFON_TURN_URL=turn:turn.example.com:3478
  DOGGOFON_TURN_SECRET=…
  ```

- **Any other TURN server**, with the user and password you got for it:

  ```
  DOGGOFON_TURN_URL=turn:turn.example.com:3478
  DOGGOFON_TURN_USER=…
  DOGGOFON_TURN_PASSWORD=…
  ```

- **Cloudflare**, with a "Realtime TURN" key from a Cloudflare account:

  ```
  DOGGOFON_TURN_KEY=…
  DOGGOFON_TURN_TOKEN=…
  ```

### STUN

Your computer does not know its own address on the internet, so it asks a STUN server for it, and so does the phone. That server learns these addresses, but neither pictures nor sound. A public one from Cloudflare is preset and needs no account. You can choose any other one:

```
DOGGOFON_STUN=stun:stun.example.com:3478
```

If you only watch at home or through a VPN, leave the value empty. Then nobody is asked:

```
DOGGOFON_STUN=
```

## Own folders for data and videos

By default, Docker keeps everything in volumes of its own. To put the videos on a bigger disk, for example, do this before the first start:

1. Create the folder and hand it to Doggofon. On a Mac, use a folder in your home folder and leave out the second command.

   ```bash
   sudo mkdir -p /srv/doggofon/videos
   ```

   ```bash
   sudo chown 1000:1000 /srv/doggofon/videos
   ```

2. Enter it in `.env`:

   ```
   DOGGOFON_VIDEOS_FOLDER=/srv/doggofon/videos
   ```

The same works for accounts and history with `DOGGOFON_DATA_FOLDER`. That one belongs on a built-in disk and not on a network share, because it holds the database. If you change a folder later, Doggofon starts with an empty one, and the old data stays where it was.

## How long videos are kept

Doggofon deletes videos without a label after 30 days. `DOGGOFON_KEEP_DAYS=14` makes that sooner. To delete everything at once, open Settings, Administration in the browser and choose "Delete all recordings".

## With a script

If you would rather answer questions than write files, a script does steps 3 to 5 of the [installation guide](INSTALL.md) for you. It asks for the address, the IP address and whether Doggofon shall take care of HTTPS, writes the two files, starts Doggofon and checks the connection.

```bash
mkdir doggofon && cd doggofon
```

```bash
curl -fsSLO https://github.com/tyesty/doggofon/releases/latest/download/doggofon.sh
```

```bash
bash doggofon.sh
```

It also helps later, and in a folder that you set up yourself, if you download it there:

| What you want | Command |
|---|---|
| Find out what is wrong | `bash doggofon.sh check` |
| Get the newest version, with a safety copy first | `bash doggofon.sh update` |
| Save everything, including the videos | `bash doggofon.sh backup` |
| Get a backup of the script back | `bash doggofon.sh restore` |
| See everything it can do | `bash doggofon.sh help` |
