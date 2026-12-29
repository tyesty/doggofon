# Installing Doggofon

Doggofon watches your dog while he is home alone. It runs on a computer of yours, and pictures and sound stay there.

A setup script does most of the work. It asks three questions, and explains what is wrong if something does not fit. You need about half an hour.

**You know Docker?** [Doggofon with Docker Compose](COMPOSE.md) has a quick run for a first look, the files to write yourself, and all settings.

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

## Step 3: Set up Doggofon

Open a terminal on this computer and run these three commands, one after the other. On Linux, put `sudo` in front of the last one if it says that you may not use Docker.

```bash
mkdir doggofon && cd doggofon
```

```bash
curl -fsSLO https://github.com/tyesty/doggofon/releases/latest/download/doggofon.sh
```

```bash
bash doggofon.sh
```

The script now asks:

1. **The address** from step 1.
2. **The IP address of this computer.** It suggests one, usually you only press Enter.
3. **Whether Doggofon shall take care of HTTPS.** Press Enter for yes. Only say no if you already run a reverse proxy or a tunnel. If you do not know what that is, you have none.

Then it starts Doggofon and tells you which ports to open.

## Step 4: Open the ports in your router

Open the settings of your router in the browser. Look for "Port forwarding", "Port sharing" or "NAT". Forward these ports to the computer with Doggofon:

| Port | Type | What for |
|---|---|---|
| 80 | TCP | The certificate for HTTPS |
| 443 | TCP and UDP | The pages and the app |
| 8555 | TCP and UDP | The live picture when you are out |

While you are there, tell the router to always give this computer the same IP address.

Then press Enter in the script. It checks the connection. Forward no other ports, in particular not 8470.

## Step 5: Create your account and add a camera

1. Open your address in the browser, for example `https://bello-at-home.duckdns.org`.
2. Enter the code that the script shows, and choose a name. Then create a passkey or a password.
3. Enter the name of your dog and add a camera. For an old phone, scan the code that appears with it.

**For the app:** Install it with the invitation you received. Tap the gear at the top right, enter your address and sign in. Allow notifications.

**For the family:** Invite the others in Settings, Users.

## Every day

Run these in the folder `doggofon`:

| What you want | Command |
|---|---|
| Get the newest version | `bash doggofon.sh update` |
| Save everything | `bash doggofon.sh backup` |
| Find out what is wrong | `bash doggofon.sh check` |
| See everything it can do | `bash doggofon.sh help` |

You cannot break much: an update keeps a copy of your accounts, your history and the old version first, and the script asks before it interrupts a recording. If you do not like an update, the script tells you how to go back.

Doggofon deletes videos by itself after 30 days, except those you labelled.

## If something does not work

**First run `bash doggofon.sh check`.** It tells you what is wrong and what to do.

| Problem | Solution |
|---|---|
| The address does not open at home | Many routers cannot do this. Try it on your phone without Wi-Fi. If it works there, everything is right; look for "NAT loopback" or "hairpin NAT" in your router. |
| The address opens nowhere | Check the ports in the router, and whether the address points to your home. Some providers do not give you an address of your own ("DS-Lite" or "CGNAT"). Ask them for a public IPv4 address, or see [Without open ports](OPTIONS.md#without-open-ports). |
| The code is not accepted or gone | Every restart makes a new one, until the first account exists. `bash doggofon.sh check` shows it. |
| Somebody cannot sign in any more | `bash doggofon.sh access` makes a new link for you, `bash doggofon.sh access Anna` one for Anna. |
| No live picture at home, but the rest works | The computer has a new IP address. Run `bash doggofon.sh check`, it offers to correct that. |
| No live picture when you are out | Port 8555 is not open, see step 4. Without the port: [Live picture when you are out](OPTIONS.md#live-picture-when-you-are-out). |
| The camera gives no picture | Set the camera to H.264, and check its user and password. |
| No notifications | Allow them on the iPhone in Settings, Notifications, Doggofon. In the browser, Settings, Administration, Notifications sends a test. |

## Moving to another computer

1. On the old one, run `bash doggofon.sh backup`. It tells you the folder in which everything is. Then run `bash doggofon.sh stop`, so that not both use the cameras.
2. Copy this folder to the new computer, into a new folder `doggofon` next to a fresh `doggofon.sh` (steps 2 and 3).
3. There, run `bash doggofon.sh restore` with the name of the folder.
4. In the router, forward the ports to the new computer.

## Good to know

- For notifications, your Doggofon registers with the publisher of the app, under the name of your dog. The notifications go straight to Apple. Pictures, sound and recordings do not leave your computer for this.
- A public server from Cloudflare tells your Doggofon its own address on the internet. It sees nothing else, and [you can change or switch it off](OPTIONS.md#stun).
- Furbo cameras are not included, because the library and keys of the manufacturer may not be passed on.

[More options](OPTIONS.md): without open ports, with your own reverse proxy, own folders.

[Doggofon with Docker Compose](COMPOSE.md): without the script, and all settings.
