# How Doggofon works

## Overview

- **go2rtc** receives each camera once and feeds the analysis and the live view (WebRTC). Its
  control interface can start programs, so it only listens on 127.0.0.1.
- **ffmpeg** turns the stream into 16 kHz sound, small grey pictures and short rolling segments.
- **YAMNet** (Google, Apache-2.0) recognises dog sounds; which classes count and from which score
  is data: `internal/sound/groups.json`. `go run ./cmd/soundcheck file.wav …` shows the scores.
- **Movement** is the share of changed pixels. While something moves, **YOLOX-Tiny** (Megvii, Apache-2.0) looks
  once a second for the dog and for people, so somebody walking by does not count as the dog being restless.
  When it is unclear who moved, it says so and counts it as movement.
- `internal/watch` makes episodes out of single measurements. **Missing picture or sound is
  always a gap and never counts as calm**, also when Doggofon itself was not running.
- Events, curves and clips lie in `data/` (SQLite and MP4). Camera addresses contain passwords;
  they stay in `data/` with mode 0600 and are never returned by the API.

## Reactions

For everything Doggofon notices you choose what happens: count, record a clip, or also notify. Besides the dog there
are other sounds such as coughing, the doorbell or a smoke alarm; they are off by default and never count
against the dog's calm. Kinds, thresholds, names and messages are data in `internal/sound/groups.json`, the
other texts in `internal/text`. Reactions only happen during a session.

A dog sound below -45 dBFS only counts when a second one follows within five seconds: raised that far,
rustling next to the microphone sounds like a dog now and then. A dog in the picture only counts as moving
once it has left its place in two pictures in a row, so a soft toy on the sofa or a hand in front of it does
not. `go run ./cmd/soundcheck -windows <file>` and `go run ./cmd/sightcheck <file>` print what the models find.

From all cameras together Doggofon derives what the dog is doing (resting, probably asleep after 15 calm minutes,
walking around, barking …, or unknown as soon as a camera loses its signal). Changes can be notified, and the
app shows the current state as a Live Activity, which says so when Doggofon has not been heard from for 21 minutes.

## What counts as calm

People choose a profile (strict, balanced, tolerant) or rate every behaviour themselves. They can also make states
of their own from what Doggofon notices, such as "howls three times within ten minutes": while such a state applies, its
name is shown, its rating wins over the profile, and it can send a message. All numbers, also those of earlier
sessions, follow the current choice. Resting is always calm, a missing signal never is. A camera that delivered
nothing during the whole session is left out, as long as another one worked. Profiles and templates are in
`internal/watch/states.go`.

An admin sets the dog's name on the administration page. With a sign-in provider,
`OIDC_ADMIN_GROUP` limits who is an admin; without it, everybody who may sign in is.

## Labels and names

An event can carry labels that say what was going on ("Postman"), and a time alone can have a name ("Concert").
The history searches both, together with the kinds of events: "concert barks" finds the barking during the
concert. A label that is in use keeps its spelling. Deleting a recording also deletes its labels.

Recordings can be archived: they leave the history, but still count for the progress and are found by the search.
The archive is one tap away in the history and gives them back.

## Progress and training

The progress page shows for every time alone how long it was calm until the first dog sound and the calm share,
with the median of each week. Steps, the doorbell, knocking and other movement noticed shortly before a dog sound
are listed as possible triggers and offered as a label; they are hints, not proof.

A training is a time alone with a target. From the last trainings Doggofon suggests the next length: a little longer
after a calm one, shorter after a loud one, up to the goal. It notifies when the target is reached. The rules are
in `internal/watch/training.go`; they do not replace a dog trainer.

When a time alone ends, Doggofon can send a report, which can also be shared as text.

## Soothing

People can record their voice and play it to the dog, by hand or by itself after a sound of the dog (off by
default, at most five times per session with a pause in between, because a voice without a person upsets some
dogs). It plays on devices that film with Doggofon; the speakers of network cameras are not supported yet.

## Kinds of cameras

A kind of camera is a driver in `internal/camera`: it says what has to be entered, checks it and
tells where picture and sound come from. Turning, zooming and stored places are optional. The web
page builds its form from the driver, so a new kind needs a driver, its texts
(`camera.<kind>...` in `internal/text`) and one line in `cmd/doggofon/main.go`. Every driver has to pass
`cameratest.Driver`; `cameratest.Sim` is a simulated camera that turns and zooms.

`ONVIF` finds the stream of most network cameras and turns them; the driver of a single model, such
as `C230`, embeds it and changes what is special. A camera without an open protocol
is a `Streamer`: `internal/furbo` signs in at Furbo and fetches the picture itself, with the maker's
library locked away in a process of its own (Linux only, see `NOTICE`). To see what a new camera can do:

    DOGGOFON_CAMERA_PASSWORD=... go run ./cmd/onvifcheck -turn <host> <user>

If the camera does not turn, `-probe` tries several spellings of the command and `-v` prints every
exchange.

`internal/steer` turns cameras: by hand, to stored places and after the dog. A turning camera must
not count as a moving dog, so Doggofon measures how late a turn shows in the picture. It compares each
frame with the one before to know where the camera looks and how fast it turns, so it finds the
dog also while the camera turns and corrects the turn on the way. During a test ("Test it with
me") every step is written to the log. The dog is followed only while it is alone and for ten
seconds after it moved;
soft toys look like dogs but never move. `cmd/simcam` is a camera with a real stream that turns in
a painted room, to try all this without a motor.

## iPhone and iPad app

In `apple/` (XcodeGen, `xcodegen generate`; the signing team goes into `apple/Local.xcconfig`). It shows
everything and can be a camera itself. The microphone is used without Apple's voice processing, which would
remove barking. `apple/scripts/testflight.sh` uploads a build to TestFlight (`testflight.sh mac` that for the Mac). iOS stops the camera when the app is not in front; the sound goes on and Doggofon shows "No picture".

The target `DoggofonWatch` is the app for the Apple Watch. watchOS has no WebRTC, so it plays the
segments from which the clips are cut as HLS (`/api/cameras/{id}/live.m3u8`), about eight seconds
late and without further encoding. The iPhone hands over its sign-in; after that the watch talks to
the server by itself.

Notifications about sounds and moods have a picture. The server takes it at that moment, keeps the last 50 in memory and
sends only a random ID through Apple. On the iPhone `DoggofonNotice`, an extension of the app, gets the picture before iOS
shows the notification; the watch app gets it itself. `DoggofonFace` holds the complications. They ask the server every
15 minutes, as often as watchOS allows, and right away when a notification arrives or the app sees a change.

The target `DoggofonMac` turns a Mac with Apple silicon into a camera (macOS 15 or newer), or into several with USB
cameras, and does nothing else. All of them send the same sound; Doggofon counts what several cameras hear once.
It sits in the menu bar, films on without its window and keeps the Mac awake, but not with the lid closed.
The sound comes from the microphone chosen in the system settings.

## Container image

`deploy/` has what somebody needs to run Doggofon on a computer of their own: the compose file and
its settings, the guides, and a script that does the same by asking. The guides and the script take the compose file from the newest release on GitHub, so it always fits the image.

GitHub builds the image for it, `ghcr.io/tyesty/doggofon`, for Intel/AMD and ARM: pushing a tag such as `v0.21.0` is a release, with the
text from `CHANGELOG.md` and the two files from `deploy/`. [CONTRIBUTING.md](../CONTRIBUTING.md) has the steps.
The same workflow (`.github/workflows/release.yml`) can be started by hand to build and check everything without publishing.
This image is without ThroughTek's library for Furbo cameras, which may not be passed on (see `NOTICE`).

Until a release, changes run on the own server as test versions: `make image VERSION=0.20.0-test1 HOST=<ssh host>` builds them on
that Docker host with limited memory, with support for Furbo. They are called `doggofon-furbo` and never uploaded. For a Furbo, the server also needs `DOGGOFON_FURBO_LOGIN`,
`DOGGOFON_FURBO_KEY` and `DOGGOFON_FURBO_LICENSE`, which are not part of Doggofon. With `share` as third argument,
`scripts/build-image.sh` builds the image for other people instead, and with `local` as host it does so on this machine.

The licenses of everything in the image are collected by `scripts/licenses.sh`; `scripts/check-image.sh` refuses an image without them.
The apps carry theirs in `apple/App/Licenses.txt`, to be renewed together with the version of WebRTC.

## Tests

`make test`. Files in `testdata/*.mp4` can be added as a test camera; the folder is not part of
the repository. The sounds used for tuning come from ESC-50 (CC BY-NC).
