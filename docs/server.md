# Running Doggofon on a server

How sign-in, live video and notifications work. [Doggofon with Docker Compose](../deploy/COMPOSE.md#all-settings) lists all settings.

## Access

- **On a Mac**, `make run` listens on this machine only. `make phone` adds HTTPS on port 8471 with a
  self-signed certificate, so the phone asks once. Do not forward these ports to the internet.
- **On a server**, set `DOGGOFON_URL` to its address, e.g. `https://doggofon.example.com`. Port 8470 belongs
  behind an HTTPS proxy; passkeys and the apps need HTTPS. The first start writes a setup code to the log
  (`docker logs <container>`), with which the first person creates their account.
- **Accounts** have a passkey, a password or both. Admins invite others on the Users page (web and app) with a link that
  works once within seven days, and choose who may change settings; everybody else can watch, start, end and
  name recordings, and call the dog. A passkey belongs to the address, so after a change of `DOGGOFON_URL`
  everybody needs a new link. If nobody can sign in any more, `docker exec <container> doggofon access [name]`
  prints a new link, by default for the first admin.
- **With a sign-in provider** instead, set `OIDC_ISSUER`, `OIDC_CLIENT_ID` and `OIDC_ALLOWED_GROUP` (tested with Pocket ID).
  Only members of that group get in; `*` lets in everybody whom the provider does, which with a public one is the whole world.
  Members of `OIDC_ADMIN_GROUP` are admins; **without it, everybody who may sign in is one**. `OIDC_NAME` is what the
  button calls it. `DOGGOFON_ACCOUNTS=1` offers accounts next to it. Doggofon asks the provider only when somebody signs
  in, so after you take somebody's access away there, run `docker exec <container> doggofon signout`. It signs everybody out
  and removes all assistants.
- **Filming in the browser** uses the key in the QR code. It lets a device send that one camera and play what it is asked to,
  nothing else. To make a lost code worthless, remove the camera and add it again.
- **Assistants** use the MCP server at `/mcp` with a key from the account page: status, past sessions, start
  and stop. They get no pictures, sound or clips.

## Settings

Live video goes directly to port 8555. UDP leads to go2rtc, and TCP, for networks without UDP, to port 8557 of the container,
which passes on a limited number of connections and drops those of strangers. `DOGGOFON_WEBRTC_CANDIDATES` names the address the viewers
reach, e.g. `192.0.2.10:8555`. Clips are deleted after `DOGGOFON_KEEP_DAYS` (30), except those with a label; the timeline stays.

To watch from other networks, make the web address reachable (e.g. a tunnel), set `DOGGOFON_STUN` (any STUN server, e.g.
`stun:stun.cloudflare.com:3478`; empty asks nobody) and add `stun:8555` to `DOGGOFON_WEBRTC_CANDIDATES`. Both ends then find
each other, often without an open port in the router. Some mobile networks do not allow that; then forward port 8555 or
add a relay, which only sees encrypted video:

- any TURN server: `DOGGOFON_TURN_URL` (e.g. `turn:turn.example.com:3478`, several separated by spaces) with `DOGGOFON_TURN_SECRET`
  (coturn's `static-auth-secret`; every viewer gets a login that expires after a day) or `DOGGOFON_TURN_USER` and `DOGGOFON_TURN_PASSWORD`
- Cloudflare Realtime: `DOGGOFON_TURN_KEY` and `DOGGOFON_TURN_TOKEN`

`DOGGOFON_APP_URL` adds a link to the app to the end of the setup.

Notifications to the app have to be signed by whoever published it. There are two ways:

- **With the publisher's key**: `APNS_KEY` (base64 of the .p8), `APNS_KEY_ID` and `APNS_TEAM_ID`.
- **Through a relay** that belongs to the app. Nothing has to be set up: when an admin signs in to the app, the app introduces
  the server there. This takes an iPhone or iPad, because Apple only confirms there that the app is genuine. Doggofon then gets short-lived tokens and still sends every notification straight to Apple; the relay
  only knows the dog's name and when the server last asked.

`DOGGOFON_DATA` (`/data`) holds everything, the videos lie in `clips` below it, which can be a volume of its own. Both have to belong to user 1000.
An admin can delete all recordings on the administration page; cameras, accounts and settings stay.

## The relay

`relay/` is a Cloudflare Worker that hands out those tokens. It keeps the dogs' names, hashes of the servers' access keys
and when they last asked. Set the address and the topic in `relay/wrangler.jsonc`, then in `relay/`:

    npm install && npm test
    npx wrangler login && npx wrangler deploy
    npx wrangler secret put APNS_KEY < AuthKey_XXXXXXXXXX.p8

`APNS_KEY_ID`, `APNS_TEAM_ID` and a long random `ADMIN_SECRET` are set the same way. Use a topic-specific key of Apple that is only
valid for this app, because its tokens leave the house. The host goes into `apple/Local.xcconfig` (see `apple/Config/Base.xcconfig`).

**Who can join.** The app asks the relay for a challenge and has Apple confirm with [App Attest](https://developer.apple.com/documentation/devicecheck)
that it is the genuine app on a genuine device. It gives this proof to its server, which joins with it. So nothing in the app or in
this repository is a secret. Every proof works once and for ten minutes, five servers a day can join from one internet connection, and
50 altogether. Servers that have not asked for 90 days are removed; the app brings them back. The relay keeps a fingerprint of the
internet connection of whoever joined for a day. Whoever has a token still has to know a device's secret address to send anything to it.

**Looking after it.** The Doggofon that has `DOGGOFON_RELAY_URL` and `DOGGOFON_RELAY_SECRET` (the `ADMIN_SECRET`) lists the servers under
Administration, Servers. It can block them and shut the door for new ones, and its admins get a notification when ten or more
join within a day. A blocked server can send for up to an hour with the token it still has.

**If the key gets into the wrong hands**, or somebody abuses tokens:

1. Shut the door under Administration, Servers.
2. Create a new topic-specific key at Apple, and set `APNS_KEY` and `APNS_KEY_ID` again. The relay notices the new key by itself.
3. Wait an hour, until every server has a token of the new key. If it is urgent, do not wait: notifications then pause for up to half an hour.
4. Revoke the old key at Apple. All old tokens are worthless from then on. Neither the app nor the servers need an update.
5. Open the door again.

The image also carries the version of the apps from `apple/project.yml`; older apps then point to TestFlight. So
upload the apps first, and raise that version only together with an upload.
