#!/usr/bin/env bash
# Writes the demo servers, SSH key and snippets into OUT_DIR, the app's data
# directory. HOST is how the device reaches demo-server.sh.
#
#   scripts/screenshots/seed.sh OUT_DIR HOST
set -euo pipefail

out=$1 host=$2
state="$(cd "$(dirname "$0")/../.." && pwd)/build/screenshots/demo"
[ -f "$state/client_key" ] || { echo "Run scripts/screenshots/demo-server.sh first" >&2; exit 1; }

mkdir -p "$out/ssh" "$out/snippets/Deploy" "$out/snippets/Diagnostics"
cat > "$out/servers.json" <<JSON
[
  {"name": "web-01", "host": "$host", "user": "deploy", "port": 2222, "identityFile": "id_ed25519", "color": "#10b981"},
  {"name": "staging", "host": "$host", "user": "deploy", "port": 2222, "identityFile": "id_ed25519", "color": "#f59e0b"}
]
JSON
cp "$state/client_key" "$out/ssh/id_ed25519"
cp "$state/client_key.pub" "$out/ssh/id_ed25519.pub"
chmod 600 "$out/ssh/id_ed25519"
printf '[%s]:2222 %s\n' "$host" "$(cut -d' ' -f1,2 "$state/host_key.pub")" > "$out/ssh/known_hosts"

printf 'tab = "new-tab"\ntarget = "web-01"\n' > "$out/snippets/Deploy/.tmiix.toml"
printf '~/deploy.sh\n' > "$out/snippets/Deploy/release.sh"
printf 'git pull --rebase && make build\n' > "$out/snippets/Deploy/pull and build.sh"
printf 'journalctl -u app -n 100 -f\n' > "$out/snippets/Deploy/follow logs.sh"
printf 'tab = "current-tab"\n' > "$out/snippets/Diagnostics/.tmiix.toml"
printf 'df -h && free -m\n' > "$out/snippets/Diagnostics/disk and memory.sh"
printf 'ss -tlnp\n' > "$out/snippets/Diagnostics/listening ports.sh"
printf 'uptime\n' > "$out/snippets/Diagnostics/uptime.sh"
