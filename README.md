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

## iOS debug build

Tmiix on iOS and iPadOS connects to remote SSH servers. With Xcode installed and
a development provisioning profile for the app id (or a team wildcard) that
lists the device, run:

```sh
DEVICE_ID=<udid> wails3 task ios:run:device
```

## Android debug build

Tmiix on Android connects to remote SSH servers. Install the Android SDK
platform-tools, API 36, build-tools 36.0.0, NDK r29, and a JDK (21 works).
Set `ANDROID_HOME` and `JAVA_HOME`, then run:

```sh
DEVICE_ID=<adb-serial> wails3 task android:run:device
```

The task builds the arm64 debug APK at `build/bin/tmiix.apk` and installs it
as `jp.nonbili.tmiix`. Use `wails3 task android:run` for an emulator.

Open **SSH keys** in the app menu to create or import a private key.
Copy or share its public key, then add that public key to the server's
authorized keys. Use **Add SSH server** to enter the host, port, SSH username,
and key. **Default** uses the usual identity filenames, or your only key if it
has another name. Desktop builds show these controls when
`ssh_backend = "native"`.

On first connection, compare the displayed host-key fingerprint with a
trusted copy before selecting **Trust**. Tmiix remembers trusted hosts and
rejects changed keys. After verifying a legitimate rekey with the server
owner, remove the saved key in **Known hosts** and reconnect to review the
new fingerprint. Encrypted identities use the app's passphrase dialog.

On Android, Tmiix locks after 5 minutes in the background, or when you choose
**Lock now** in the app menu. Locking forgets unlocked keys, closes connections
and clears terminals. Remote tmux sessions keep running, but plain shells end.
Reconnecting asks for the key's passphrase again, so give every key one:
locking cannot protect an unencrypted key. Change the delay with
`auto_lock_minutes` in `settings.toml`; 0 disables it.

To unlock with your fingerprint or face instead, select **Use biometrics next
time** when typing the passphrase. Any face or fingerprint enrolled on the device
then unlocks the key, but its PIN, pattern or password does not. After a new one
is enrolled, Tmiix asks for the passphrase again. Turn this off in **SSH keys**.

The bar below the terminal has keys such as Tab, Enter and the arrows, which work
without opening the keyboard; scroll it sideways for more. Double-tap **Ctrl** to
lock it, or long press it to send Ctrl+C. Double-tap **^D** to exit Claude Code.
Choose **Key row** in the app menu to add or remove keys, drag them into another
order, or change their height and the gap between them. You can also add
combinations such as Ctrl+R there, and have the keys wrap into several rows
instead of scrolling.
In a tmux tab, the button at the start of the bar lists the windows, and a long
press on it goes back to the last one.
Swiping left or right on the terminal switches panes. On a phone-sized screen the
active pane is zoomed to fill it; the button at the end of the bar shows all
panes. tmux shares a zoom between its clients, so Tmiix undoes its own when the
tab closes or the connection ends.

Android keeps `servers.json` and `settings.toml` under the app's private
`files/` directory, with private keys and `known_hosts` under `files/ssh/`.
Debug builds can also be provisioned with `adb shell run-as jp.nonbili.tmiix`.
