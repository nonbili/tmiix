<h1 align="center">Tmiix</h1>
<div align="center">
  <p>Tmux and SSH session manager</p>
  <img src="build/linux/appicon.png" width="128" alt="Tmiix">
</div>

Tmiix is a terminal with builtin tmux, ssh and snippets support. Tmiix manages local and remote [tmux](https://github.com/tmux/tmux) sessions in a beautiful, intuitive, fast UI.

[<img src="https://img.shields.io/badge/GitHub%20Releases-100000?style=for-the-badge&logo=github"
      alt="Get it on GitHub"
      height="50">](https://github.com/nonbili/tmiix/releases/latest)

## Features

- Manage tmux sessions on local and SSH servers
- Manage shell snippets to run on local and SSH servers
- Paste clipboard image directly into AI coding agent on SSH servers
- UI to upload files to SSH servers
- Keyboard shortcuts to quickly switch sessions
- Fully customizable

## Screenshots

| Quick start |
| --- |
| ![Quick start](screenshots/quick-start.png) |

| Snippets | Session switcher |
| --- | --- |
| ![Snippets](screenshots/snippets.png) | ![Session switcher](screenshots/session-switcher.png) |

| Tmux session | Command palette |
| --- | --- |
| ![Tmux session](screenshots/tmux-session.png) | ![Command palette](screenshots/command-palette.png) |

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

## Android debug build

Tmiix on Android connects to remote SSH servers. Install the Android SDK
platform-tools, API 36, build-tools 36.0.0, NDK r29, and a JDK (21 works).
Set `ANDROID_HOME` and `JAVA_HOME`, then run:

```sh
DEVICE_ID=<adb-serial> wails3 task android:run:device
```

The task builds the arm64 debug APK at `build/bin/tmiix.apk` and installs it
as `jp.nonbili.tmiix`. Use `wails3 task android:run` for an emulator.

On Android, `servers.json` and `settings.toml` live in the app's private
`files/` directory. Put private keys and verified host keys in `files/ssh/`.
The default identity names are `id_ed25519`, `id_ecdsa`, and `id_rsa`.
For a different name, set the server's Identity File to the filename relative
to `files/ssh/`. Specify the SSH username when adding the server.

For debug builds, provision files over an authorized adb connection. These
commands stream them directly into the app's private directory:

```sh
adb shell 'run-as jp.nonbili.tmiix sh -c "umask 077; mkdir -p files/ssh"'
adb shell -T 'run-as jp.nonbili.tmiix sh -c "umask 077; cat > files/ssh/id_ed25519"' < /path/to/private-key
adb shell -T 'run-as jp.nonbili.tmiix sh -c "umask 077; cat > files/ssh/known_hosts"' < /path/to/verified-known_hosts
```

Then add the host in the app, or seed `files/servers.json` using the same
`run-as` pattern. A non-default port needs a `[hostname]:port` entry in
`known_hosts`. The app prompts for encrypted keys and remembers their
decrypted signers in memory for the lifetime of the process. In-app key
import and a first-use host trust prompt are still TODOs. Unknown hosts
are rejected.
