# Doggofon

Watches a dog that is home alone: is he resting, barking, whining or walking around? Works with
network cameras, and with a phone, tablet or Mac as the camera. Pictures, sound and recordings stay on
your own machine; there is no subscription.

**Early version.**

## What it does

- **Live view and timeline**: see and hear the dog, and what happened while you were away, with short clips.
- **Notifications** on iPhone and iPad for what matters to you, such as barking or a smoke alarm.
- **Calm rating**: choose a profile, or decide yourself what counts as calm.
- **Progress and training**: how long the dog stays calm, week by week, and a suggestion for the next training.
- **Several cameras**: ONVIF and RTSP cameras, including ones that turn, and old phones or Macs.
- **For the whole family**: everybody has an account of their own, with a passkey or a password.

A missing picture or sound is always shown as a gap and never counts as calm.

## Install

Doggofon runs with Docker on a server or PC (Intel or AMD), a Mac with Apple Silicon or a Raspberry Pi 4 or 5.
It takes Docker Compose with two small files, HTTPS included. No cloud account is needed.

**[Installation guide](deploy/INSTALL.md)**

## More

- [Quick run and all settings](deploy/COMPOSE.md): one file for a first look on your own computer
- [Running it on a server](docs/server.md): sign-in, all settings, notifications and the relay
- [How it works](docs/technical.md): detection, cameras, apps, building the image, tests
- [More options](deploy/OPTIONS.md): without open ports, own reverse proxy, own folders, a setup script
- [What is new](CHANGELOG.md)
- [Reporting problems, and the rules for development](CONTRIBUTING.md)

## Development

On a Mac with Apple Silicon, with Go, Node and ffmpeg:

```
make tools   # once: go2rtc, ONNX Runtime and both models, checked by SHA-256
make run     # this Mac only: http://localhost:8470
make phone   # also reachable from the home network, so a phone can be the camera
make test
```

## Not there yet

Following with pan/tilt and speaking through network cameras (ONVIF), HomeKit cameras.

## License

Doggofon is free software under the [GNU Affero General Public License, version 3](LICENSE). You may use, change and
pass it on. If you pass on a changed version or let others use it over a network, you have to offer its source code, too.
The work of others in it is listed in [NOTICE](NOTICE).
