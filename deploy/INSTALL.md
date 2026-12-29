# Installing Doggofon

Doggofon watches your dog while he is home alone. It runs on a computer of yours, and pictures and sound stay there.

It is set up with Docker Compose: two small files say how Doggofon runs, and one command starts it. You need about half an hour.

**Just want to have a look?** The [quick run](COMPOSE.md#quick-run-on-your-own-computer) needs one file and works on your own computer, without an address and without open ports.

## What you need

| | |
|---|---|
| **A computer that is always on** | A small server, a NAS, a PC with Linux, a Mac with Apple Silicon, or a Raspberry Pi 4 or 5 with at least 4 GB of memory. |
| **An internet address** | For example `doggofon.example.com`. Step 1 shows how to get one for free. |
| **Access to your router** | To open three ports. If you cannot do that, see [Without open ports](OPTIONS.md#without-open-ports). |
| **A camera** | An old phone or a Mac is enough to begin with. Network cameras with ONVIF or RTSP work, too. |
| **An iPhone or iPad** (optional) | For the app, with iOS 26 or newer. Everything else works in the browser. |

You need no account at Cloudflare or any other cloud.

## Step 1: Get an address

Your home needs an address on the internet, so that the app finds it. **If you already have a domain**, create a name in it that points to your internet connection, and go on with step 2.

**If you have none**, get a free one from a DynDNS service, for example [DuckDNS](https://www.duckdns.org):

1. Sign in there and choose a name, such as `bello-at-home`. Your address is then `bello-at-home.duckdns.org`.
2. Enter this address in your router, under "DynDNS" or "Dynamic DNS". The router then always tells the service where your home is. DuckDNS describes this for many routers under "install".

## Step 2: Install Docker

Doggofon runs in Docker, a program that keeps it apart from the rest of your computer.

- **Mac:** Install [OrbStack](https://orbstack.dev) or [Docker Desktop](https://www.docker.com/products/docker-desktop/) and open it once. Set it to start when you sign in, and set the Mac to never sleep (System Settings, Energy).
- **Linux and Raspberry Pi:** Open a terminal and run this official script from Docker:

  ```bash
  curl -fsSL https://get.docker.com | sudo sh
  ```

- **NAS:** Install Docker or "Container Manager" from the app center of your NAS.

## Step 3: Create the two files

Open a terminal on this computer and create a folder for Doggofon:

```bash
mkdir doggofon && cd doggofon
```

**The first file, `compose.yaml`,** comes with Doggofon. Download it. You do not need to change anything in it.

```bash
curl -fsSLO https://github.com/tyesty/doggofon/releases/latest/download/compose.yaml
```

**The second file, `.env`,** holds your settings. This opens an empty one:

```bash
nano .env
```

Paste these four lines and change the first two:

```
DOGGOFON_URL=https://bello-at-home.duckdns.org
DOGGOFON_IP=192.168.1.10
COMPOSE_PROFILES=https
DOGGOFON_BIND=127.0.0.1
```

- `DOGGOFON_URL` is your address from step 1, with `https://` in front and no slash at the end.
- `DOGGOFON_IP` is the IP address of this computer in your home network. `ipconfig getifaddr en0` shows it on a Mac (`en1` if nothing appears), `hostname -I` on Linux, where it is the first one.
- The last two let Doggofon take care of HTTPS. If you already run a reverse proxy or a tunnel, see [With your own reverse proxy](OPTIONS.md#with-your-own-reverse-proxy). If you do not know what that is, you have none.

Save with Ctrl+O and Enter, and close with Ctrl+X. Then make sure that only you can read the file, because it may hold passwords later:

```bash
chmod 600 .env
```

## Step 4: Open the ports in your router

Open the settings of your router in the browser. Look for "Port forwarding", "Port sharing" or "NAT". Forward these ports to the computer with Doggofon:

| Port | Type | What for |
|---|---|---|
| 80 | TCP | The certificate for HTTPS |
| 443 | TCP and UDP | The pages and the app |
| 8555 | TCP and UDP | The live picture when you are out |

While you are there, tell the router to always give this computer the same IP address.

Forward no other ports, in particular not 8470.

## Step 5: Start it and create your account

1. Start Doggofon in its folder. The first time, this downloads a few hundred megabytes. On Linux, put `sudo` in front of all `docker` commands if it says that you may not use Docker.

   ```bash
   docker compose up -d
   ```

2. Show the setup code. If there is none yet, wait a moment and try again.

   ```bash
   docker compose logs doggofon
   ```

3. Open your address in the browser, for example `https://bello-at-home.duckdns.org`. If it does not open, try it on your phone without Wi-Fi: some routers do not let you use your own address at home.
4. Enter the code and choose a name. Then create a passkey or a password.
5. Enter the name of your dog and add a camera. For an old phone, scan the code that appears with it.

**For the app:** Install it with the invitation you received. Tap the gear at the top right, enter your address and sign in. Allow notifications.

**For the family:** Invite the others in Settings, Users.

## Every day

Run these commands in the folder `doggofon`. Doggofon starts by itself with Docker, and deletes videos after 30 days, except those you labelled.

### Update

Look at [what is new](../CHANGELOG.md), and make a backup first. Do it while the dog is not being recorded, because Doggofon restarts.

```bash
curl -fsSLO https://github.com/tyesty/doggofon/releases/latest/download/compose.yaml
```

```bash
docker compose pull && docker compose up -d
```

If you changed `compose.yaml` yourself, leave out the first command, or it overwrites your changes.

### Backup

This stops Doggofon for a moment and saves accounts, cameras and the timeline to the file `doggofon-backup.tgz`, but not the videos:

```bash
docker compose stop doggofon && docker compose run --rm --no-deps -T --entrypoint tar doggofon cz -C /data --exclude=./clips . > doggofon-backup.tgz; docker compose start doggofon
```

Keep it on another device, together with `.env` and `compose.yaml`. It contains the passwords of your cameras.

### Restore

This replaces accounts, cameras and the timeline with those from the backup:

```bash
tar tzf doggofon-backup.tgz > /dev/null && docker compose stop doggofon && docker compose run --rm --no-deps -T --entrypoint sh doggofon -c 'cd /data && rm -f doggofon.db* && tar xz' < doggofon-backup.tgz; docker compose up -d
```

To go back to an older version as well, enter it in `.env` before, for example `DOGGOFON_IMAGE=ghcr.io/tyesty/doggofon:0.20.0`. Remove the line again before the next update.

### Switch off

`docker compose stop` switches Doggofon off, `docker compose up -d` on again.

## If something does not work

`docker compose ps` shows whether Doggofon runs, and `docker compose logs --tail 50` shows its last messages.

| Problem | Solution |
|---|---|
| The address does not open at home | Many routers cannot do this. Try it on your phone without Wi-Fi. If it works there, everything is right; look for "NAT loopback" or "hairpin NAT" in your router. |
| The address opens nowhere | Check the ports in the router, and whether the address points to your home. Some providers do not give you an address of your own ("DS-Lite" or "CGNAT"). Ask them for a public IPv4 address, or see [Without open ports](OPTIONS.md#without-open-ports). |
| The browser warns about the certificate | Port 80 or 443 does not arrive. `docker compose logs https` says why. |
| The code is not accepted or gone | Every restart makes a new one, until the first account exists. The last one in `docker compose logs doggofon` counts. |
| Somebody cannot sign in any more | `docker compose exec doggofon doggofon access` makes a new link for you, with `Anna` at the end one for Anna. |
| No live picture at home, but the rest works | The computer probably has a new IP address. Correct `DOGGOFON_IP` in `.env` and run `docker compose up -d`. The ports in the router have to lead to the new address, too. |
| No live picture when you are out | Port 8555 is not open, see step 4. Without the port: [Live picture when you are out](OPTIONS.md#live-picture-when-you-are-out). |
| The camera gives no picture | Set the camera to H.264, and check its user and password. |
| No notifications | Allow them on the iPhone in Settings, Notifications, Doggofon. In the browser, Settings, Administration, Notifications sends a test. |

## Moving to another computer

1. On the old one, make a [backup](#backup). Then switch Doggofon off, so that not both use the cameras.
2. Install Docker on the new one, create the folder `doggofon` and copy `doggofon-backup.tgz`, `.env` and `compose.yaml` into it.
3. Enter the IP address of the new computer in `.env`, and [restore](#restore) the backup.
4. In the router, forward the ports to the new computer.

## Good to know

- For notifications, your Doggofon registers with the publisher of the app, under the name of your dog. The notifications go straight to Apple. Pictures, sound and recordings do not leave your computer for this.
- A public server from Cloudflare tells your Doggofon its own address on the internet. It sees nothing else, and [you can change or switch it off](OPTIONS.md#stun).

## More

- [Doggofon with Docker Compose](COMPOSE.md): the quick run, a file for your own reverse proxy, and all settings
- [More options](OPTIONS.md): without open ports, relays, own folders, and a script that does steps 3 to 5 for you
