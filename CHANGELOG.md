# Changes

What is new in each version, and what to watch out for when updating. The release takes its text from here.

## 0.23.0

- An app for the Apple Watch, installed together with the one for the iPhone: how the dog is, live picture and sound some seconds late, all cameras, the time so far, a voice for the dog, and starting and stopping
- Notifications about sounds and moods come with a picture. Apple only gets a random number; the devices fetch the picture from your server, which keeps the last 50 in memory
- Complications for the watch face show the state of the dog and when it was last known
- What is new for the people who use Doggofon now stands in the settings, in the web interface and in the apps

## 0.22.0

- iPhone and iPad: events without a recording now just say so after the camera, no longer with a whole sentence behind a comma
- Web interface: the line for the median of the week has its proper sign below the charts again
- Without a connected camera, the start page says so instead of just "No picture"
- A short break in the connection no longer empties the page and no longer says that Doggofon cannot be reached
- The heading of the start page is smaller and adapts to the length of the text. While nothing is recorded it says that Doggofon is paused, no longer that somebody is home
- Long names of dogs no longer push the settings off the page or hide the logo in the app
- The cameras below the live picture are small pictures now, and those that are not connected wait behind one line
- Cameras that are not connected no longer keep the server busy: with eight of them it started seven programs a second just to ask

## 0.21.0

- The installation guide now uses Docker Compose, with a quick run for a first look and a list of all settings. The script is still there
- Doggofon has a website, https://doggofon.app (in German)
- The name next to the logo has letters of its own, in the web interface and in the app for iPhone and iPad
- With the new app, new servers set up their notifications at `push.doggofon.app`. Nothing changes for servers that already send them

**Coming from 0.20.0:** nothing to do besides the update.

## 0.20.0

The first public version.

- Live picture and sound, a timeline with short clips, and a rating of how calm the dog was
- Network cameras (ONVIF and RTSP), and phones, tablets or Macs as cameras
- Accounts for the whole family, with a passkey or a password
- Notifications on iPhone and iPad, set up from the app
- A script that installs, updates, checks and backs up Doggofon

**Coming from 0.18.0 or 0.19.0:** those were trial versions with other names for all settings, so updating does not work.
Set Doggofon up again.
