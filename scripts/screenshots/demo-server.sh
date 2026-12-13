#!/usr/bin/env bash
# Runs the demo SSH server that store screenshots connect to, until Ctrl-C.
#
#   scripts/screenshots/demo-server.sh
#
# Its tmux sessions run on their own server (tmux -L tmiix-demo) with a demo
# home directory, so your own tmux sessions and files never show up. It listens
# on 127.0.0.1:2222, which simulators reach as 127.0.0.1 and the Android
# emulator as 10.0.2.2.
set -euo pipefail
unset TMUX

here=$(cd "$(dirname "$0")" && pwd)
repo=$(cd "$here/../.." && pwd)
state="$repo/build/screenshots/demo"
home="$state/home"
real_tmux=$(command -v tmux)

[ -d "$home" ] && chmod -R u+w "$home"
rm -rf "$home" "$state/bin"
mkdir -p "$state/bin"
cp -R "$here/demo-home" "$home"
cp "$repo/snippets.go" "$home/app/"

# Every tmux command, including the app's over SSH, goes to the demo server.
cat > "$state/bin/tmux" <<WRAPPER
#!/bin/sh
unset TMUX
exec "$real_tmux" -L tmiix-demo -f "$home/.tmux.conf" "\$@"
WRAPPER
chmod +x "$state/bin/tmux"
tmux="$state/bin/tmux"

# Build before HOME changes, so Go uses its usual caches.
(cd "$repo" && go build -o "$state/bin/demo-sshd" scripts/screenshots/demo-sshd.go)

if [ ! -f "$state/host_key" ]; then
  ssh-keygen -q -t ed25519 -N '' -C demo-host -f "$state/host_key"
  ssh-keygen -q -t ed25519 -N '' -C deploy@phone -f "$state/client_key"
fi

export HOME="$home" SHELL=/bin/bash PATH="$state/bin:$PATH" BASH_SILENCE_DEPRECATION_WARNING=1

socket=$("$tmux" start-server \; display-message -p '#{socket_path}' 2> /dev/null || true)
case "$socket" in
  */tmiix-demo) ;;
  *) echo "Refusing to continue: tmux would use $socket" >&2; exit 1 ;;
esac
# Only the demo sessions, by name: never stop a tmux server.
for s in web deploy logs db; do "$tmux" kill-session -t "=$s" 2> /dev/null || true; done

"$tmux" new-session -d -s web -n editor -x 160 -y 48 -c "$home/app"
"$tmux" send-keys -t web:editor 'vim snippets.go +285' Enter
"$tmux" new-window -t web -n server -c "$home/app"
"$tmux" send-keys -t web:server '~/serve.sh' Enter
"$tmux" new-window -t web -n shell -c "$home/app"
"$tmux" send-keys -t web:shell 'ls -la' Enter
"$tmux" select-window -t web:editor
"$tmux" new-session -d -s deploy -n release -x 160 -y 48 -c "$home/app"
"$tmux" send-keys -t deploy:release '~/deploy.sh' Enter
"$tmux" new-session -d -s logs -n app -x 160 -y 48 -c "$home/app"
"$tmux" send-keys -t logs:app '~/serve.sh' Enter
"$tmux" new-session -d -s db -n psql -x 160 -y 48 -c "$home/app"
"$tmux" ls

echo "Demo SSH server on 127.0.0.1:2222 (Ctrl-C to stop)"
exec "$state/bin/demo-sshd" 127.0.0.1:2222 "$state/host_key" "$state/client_key.pub"
