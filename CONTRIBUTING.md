# Contributing to Tmiix

## Development

Required: Go 1.26+, [Bun](https://bun.sh/), and [Wails v3](https://v3.wails.io/).
On Linux, install GTK3 and WebKitGTK 4.1 development packages (for example,
`libgtk-3-dev libwebkit2gtk-4.1-dev` on Ubuntu). This project uses Wails' `gtk3`
compatibility backend.

Install the matching CLI (the `gtk3` tag is only needed on Linux):

```sh
go install -tags gtk3 github.com/wailsapp/wails/v3/cmd/wails3@v3.1.0
```

Build and development commands use Wails' standard Taskfile tooling. No
experimental build-system environment variables are required. Application metadata
(including the version) lives in `build/config.yml`.

Run live development mode with:

```sh
wails3 dev
```

## Build

Build the production desktop app:

```sh
wails3 build
```

The resulting binary will be in `build/bin/`.

On macOS, the build produces `build/bin/tmiix.app`.

Run tests with `go test -tags gtk3 ./...` and `cd frontend && bun test`.

## Android

Install the Android SDK platform-tools, API 36, build-tools 36.0.0, NDK r29,
and a JDK (21 works). Set `ANDROID_HOME` and `JAVA_HOME`, then run:

```sh
DEVICE_ID=<adb-serial> wails3 task android:run:device
```

The task builds the arm64 debug APK at `build/bin/tmiix.apk` and installs it
as `jp.nonbili.tmiix`. Use `wails3 task android:run` for an emulator.

Android keeps `servers.json` and `settings.toml` under the app's private
`files/` directory, with private keys and `known_hosts` under `files/ssh/`.
Debug builds can also be provisioned with `adb shell run-as jp.nonbili.tmiix`.

## iOS and iPadOS

With Xcode installed and a development provisioning profile for the app id (or
a team wildcard) that lists the device, run:

```sh
DEVICE_ID=<udid> wails3 task ios:run:device
```

The simulator build is `wails3 task ios:build IOS_PLATFORM=simulator`.

## Store uploads

The upload scripts build a release, then upload it with
[fastlane](https://fastlane.tools). Install it once with
`bundle config set path .bundle && bundle install`.

The version comes from `build/config.yml`. Bump `appVersionCode` in
`build/android/app/build.gradle` for every upload: it is the Android
versionCode and the iOS build number. Release notes come from
`changelogs/v<version>.txt`; store listings live in `fastlane/metadata/`.

```sh
# Google Play (production by default): signs with ANDROID_KEYSTORE_* or the NB_UPLOAD_* Gradle properties.
GOOGLE_PLAY_JSON_KEY=<service-account.json> scripts/upload-google-play.ts [internal|alpha|beta|production]

# App Store Connect: fetches an App Store provisioning profile, builds and uploads the IPA.
APP_STORE_KEY_ID=... APP_STORE_ISSUER_ID=... APP_STORE_KEY_FILEPATH=<key.p8> scripts/upload-app-store.ts
```

`SKIP_BUILD=1` uploads the last build. `IOS_SUBMIT_FOR_REVIEW=1` submits the
iOS build for review. `bundle exec fastlane android upload_listing` and
`bundle exec fastlane ios upload_listing` upload the listing text.

### Store screenshots

`scripts/screenshots/` captures the store screenshots from a demo SSH server
on `127.0.0.1:2222`. That server runs its tmux sessions on their own socket
(`tmux -L tmiix-demo`), apart from your own tmux. It needs
[Maestro](https://maestro.dev), Pillow and the JetBrains Mono font.

```sh
scripts/screenshots/demo-server.sh           # in another terminal
wails3 task ios:build IOS_PLATFORM=simulator # then, for each simulator:
DEVICE_ID=<simulator-udid> scripts/screenshots/capture.sh iphone   # iPhone 6.9"
DEVICE_ID=<simulator-udid> scripts/screenshots/capture.sh ipad     # iPad 13"
DEVICE_ID=<adb-serial> scripts/screenshots/capture.sh android      # after the debug APK build
scripts/screenshots/frame.py iphone          # likewise ipad and android
```

`frame.py` adds the captions from `scripts/screenshots/captions.json` and writes
`fastlane/screenshots/en-US/` (App Store) and
`fastlane/metadata/android/en-US/images/phoneScreenshots/` (Google Play).
`scripts/screenshots/play-graphics.py` makes the Play icon and feature graphic
from `build/appicon.png`. `bundle exec fastlane ios upload_screenshots` and
`bundle exec fastlane android upload_screenshots` replace the store's screenshots.
