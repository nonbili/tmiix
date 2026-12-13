# Tmiix on Android, iPhone and iPad

Tmiix on mobile connects to your SSH servers and their tmux sessions.

## Servers and keys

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

## Locking

Tmiix locks after 5 minutes in the background, or when you choose
**Lock now** in the app menu. Locking forgets unlocked keys, closes connections
and clears terminals. Remote tmux sessions keep running, but plain shells end.
Reconnecting asks for the key's passphrase again, so give every key one:
locking cannot protect an unencrypted key. Change the delay with
`auto_lock_minutes` in `settings.toml`; 0 disables it.

On Android, you can unlock with your fingerprint or face instead: select
**Use biometrics next time** when typing the passphrase. Any face or fingerprint
enrolled on the device then unlocks the key, but its PIN, pattern or password
does not. After a new one is enrolled, Tmiix asks for the passphrase again.
Turn this off in **SSH keys**.

## The key row

The bar below the terminal has keys such as Tab, Enter and the arrows, which work
without opening the keyboard; scroll it sideways for more. Double-tap **Ctrl** to
lock it, or long press it to send Ctrl+C. Double-tap **^D** to exit Claude Code.
Choose **Key row** in the app menu to add or remove keys, drag them into another
order, or change their height and the gap between them. You can also add
combinations such as Ctrl+R there, and have the keys wrap into several rows
instead of scrolling.

## tmux windows and panes

In a tmux tab, the button at the start of the bar lists the windows, and a long
press on it goes back to the last one.
Swiping left or right on the terminal switches panes. On a phone-sized screen the
active pane is zoomed to fill it; the button at the end of the bar shows all
panes. tmux shares a zoom between its clients, so Tmiix undoes its own when the
tab closes or the connection ends.

## Port forwarding

Tap the arrows next to a server in the sidebar to open **Port forwards**. Each
forward listens on `localhost` on your device, and the server connects onward
to the remote host and port, so another app on the device, such as a browser or
an RDP client, can reach a service on the server. On Android, forwards keep
running in the background, with a notification, until you stop them or lock
Tmiix by hand.
