#!/usr/bin/env bash
# Captures the store screenshots on a booted simulator or a running emulator.
# Start scripts/screenshots/demo-server.sh in another terminal first.
#
#   scripts/screenshots/capture.sh iphone|ipad|android
#
# DEVICE_ID picks the simulator (UDID) or emulator (adb serial); otherwise the
# booted iPhone or iPad simulator, or the only adb device, is used. iOS
# captures need the simulator build (wails3 task ios:build IOS_PLATFORM=simulator),
# Android ones the debug APK (wails3 task android:build android:assemble:apk).
#
# Captures go to build/screenshots/captures/<platform>/. Frame them with
# scripts/screenshots/frame.py <platform>.
set -euo pipefail

platform=${1:?usage: capture.sh iphone|ipad|android}
here=$(cd "$(dirname "$0")" && pwd)
repo=$(cd "$here/../.." && pwd)
app_id=jp.nonbili.tmiix
out="$repo/build/screenshots/captures/$platform"
export PATH="$HOME/.maestro/bin:$PATH"
command -v maestro > /dev/null || { echo "Install Maestro: https://maestro.mobile.dev" >&2; exit 1; }
nc -z 127.0.0.1 2222 || { echo "Start scripts/screenshots/demo-server.sh first" >&2; exit 1; }

# Start from the editor window, whatever an earlier run left selected.
"$repo/build/screenshots/demo/bin/tmux" select-window -t web:editor

seed_dir=$(mktemp -d)
trap 'rm -rf "$seed_dir"' EXIT

case "$platform" in
  iphone | ipad)
    family=$([ "$platform" = ipad ] && echo iPad || echo iPhone)
    device=${DEVICE_ID:-$(xcrun simctl list devices booted | grep "$family" | grep -Eo '[0-9A-F-]{36}' | head -1)}
    [ -n "$device" ] || { echo "Boot an $family simulator first" >&2; exit 1; }
    app="$repo/build/ios/.generated/iphonesimulator/tmiix.app"
    [ -d "$app" ] || { echo "Build it first: wails3 task ios:build IOS_PLATFORM=simulator" >&2; exit 1; }
    xcrun simctl uninstall "$device" "$app_id" || true
    xcrun simctl install "$device" "$app"
    data="$(xcrun simctl get_app_container "$device" "$app_id" data)/Library/Application Support"
    "$here/seed.sh" "$data" 127.0.0.1
    xcrun simctl ui "$device" appearance dark
    xcrun simctl status_bar "$device" override --time 9:41 --batteryState charged --batteryLevel 100 \
      --wifiBars 3 --cellularMode active --cellularBars 4 --operatorName ''
    ;;
  android)
    device=${DEVICE_ID:-$(adb devices | awk '/\tdevice$/ {print $1; exit}')}
    [ -n "$device" ] || { echo "Start an emulator first" >&2; exit 1; }
    apk="$repo/build/bin/tmiix.apk"
    [ -f "$apk" ] || { echo "Build it first: wails3 task android:build android:assemble:apk" >&2; exit 1; }
    adb -s "$device" uninstall "$app_id" > /dev/null 2>&1 || true
    adb -s "$device" install "$apk" > /dev/null
    # The emulator reaches the host's 127.0.0.1 as 10.0.2.2.
    "$here/seed.sh" "$seed_dir/files" 10.0.2.2
    chmod -R a+rX "$seed_dir/files"
    adb -s "$device" shell rm -rf /data/local/tmp/tmiix-seed
    adb -s "$device" push "$seed_dir/files" /data/local/tmp/tmiix-seed > /dev/null
    adb -s "$device" shell run-as "$app_id" sh -c "'mkdir -p files && cp -R /data/local/tmp/tmiix-seed/. files/ && chmod 600 files/ssh/id_ed25519'"
    adb -s "$device" shell rm -rf /data/local/tmp/tmiix-seed
    adb -s "$device" shell cmd uimode night yes > /dev/null
    adb -s "$device" shell settings put global sysui_demo_allowed 1
    for command in "clock -e hhmm 0941" "battery -e level 100 -e plugged false" "network -e wifi show -e level 4 -e fully true" "network -e mobile hide" "notifications -e visible false"; do
      adb -s "$device" shell am broadcast -a com.android.systemui.demo -e command $command > /dev/null
    done
    ;;
  *) echo "usage: capture.sh iphone|ipad|android" >&2; exit 1 ;;
esac

capture_dir=$(mktemp -d "$seed_dir/capture.XXXXXX")
(cd "$capture_dir" && maestro --udid "$device" test "$repo/.maestro/screenshots-1.yaml")
# Window switching looks different on phones and tablets: switch it on the server.
"$repo/build/screenshots/demo/bin/tmux" select-window -t web:server
(cd "$capture_dir" && maestro --udid "$device" test "$repo/.maestro/screenshots-2.yaml")
for screen in 01_terminal 02_sessions 03_windows 04_snippets 05_keyrow; do
  [ -s "$capture_dir/$screen.png" ] || { echo "Missing capture: $screen.png" >&2; exit 1; }
done
mkdir -p "$out"
rm -f "$out"/*.png
mv "$capture_dir"/*.png "$out/"
ls "$out"
