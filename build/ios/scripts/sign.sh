#!/usr/bin/env bash
# Usage: sign.sh APP PLATFORM APP_ID TEAM_ID [DEVICE_ID] [PROFILE] [IDENTITY]
set -euo pipefail

app=$1 platform=$2 app_id=$3 team=$4 device=${5:-} profile=${6:-} identity=${7:-}

if [ "$platform" != device ]; then
  codesign --force --sign - "$app"
  exit
fi

tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT

# Profiles list hardware UDIDs; devicectl also names devices by a CoreDevice
# identifier.
if [ -n "$device" ] && xcrun devicectl list devices -j "$tmp/devices.json" > /dev/null 2>&1; then
  i=0
  while id=$(plutil -extract "result.devices.$i.identifier" raw "$tmp/devices.json" 2>/dev/null); do
    udid=$(plutil -extract "result.devices.$i.hardwareProperties.udid" raw "$tmp/devices.json" 2>/dev/null || true)
    if [ -n "$udid" ] && { [ "$id" = "$device" ] || [ "$udid" = "$device" ]; }; then
      device=$udid
      break
    fi
    i=$((i + 1))
  done
fi

# Prefer a profile for the app id over the team wildcard, then the newest.
if [ -z "$profile" ]; then
  best=
  for dir in "$HOME/Library/Developer/Xcode/UserData/Provisioning Profiles" "$HOME/Library/MobileDevice/Provisioning Profiles"; do
    for f in "$dir"/*.mobileprovision; do
      [ -f "$f" ] || continue
      security cms -D -i "$f" > "$tmp/p.plist" 2>/dev/null || continue
      id=$(plutil -extract Entitlements.application-identifier raw "$tmp/p.plist" 2>/dev/null) || continue
      case "$id" in
        "$team.$app_id") rank=2 ;;
        "$team.*") rank=1 ;;
        *) continue ;;
      esac
      [ "$(plutil -extract Entitlements.get-task-allow raw "$tmp/p.plist" 2>/dev/null)" = true ] || continue
      expires=$(plutil -extract ExpirationDate raw "$tmp/p.plist")
      [[ "$expires" > "$(date -u +%Y-%m-%dT%H:%M:%SZ)" ]] || continue
      if [ -n "$device" ] && ! plutil -extract ProvisionedDevices xml1 -o - "$tmp/p.plist" 2>/dev/null | grep -q ">$device<"; then
        continue
      fi
      key="$rank $(plutil -extract CreationDate raw "$tmp/p.plist")"
      if [ -z "$best" ] || [[ "$key" > "$best" ]]; then best=$key profile=$f; fi
    done
  done
  if [ -z "$profile" ]; then
    echo "No development provisioning profile for $team.$app_id${device:+ and device $device}." >&2
    echo "Let Xcode create one, or pass PROVISIONING_PROFILE and CODESIGN_IDENTITY." >&2
    exit 1
  fi
fi
echo "Provisioning profile: $profile"
security cms -D -i "$profile" > "$tmp/p.plist"

# Sign with a certificate of the profile that is in the keychain.
if [ -z "$identity" ]; then
  identities=$(security find-identity -v -p codesigning)
  i=0
  while plutil -extract "DeveloperCertificates.$i" raw "$tmp/p.plist" > "$tmp/cert.b64" 2>/dev/null; do
    sha=$(base64 -d -i "$tmp/cert.b64" | shasum | awk '{print toupper($1)}')
    if grep -q "$sha" <<< "$identities"; then identity=$sha; break; fi
    i=$((i + 1))
  done
  if [ -z "$identity" ]; then
    echo "None of the profile's certificates is in the keychain." >&2
    exit 1
  fi
fi

# A given profile may belong to another team.
team=$(plutil -extract TeamIdentifier.0 raw "$tmp/p.plist")
prefix=$(plutil -extract ApplicationIdentifierPrefix.0 raw "$tmp/p.plist")
# Development profiles let a debugger attach; App Store profiles must not.
get_task_allow=$(plutil -extract Entitlements.get-task-allow raw "$tmp/p.plist")

cp "$profile" "$app/embedded.mobileprovision"
sed -e "s/TEAM_ID\.APP_ID/$prefix.$app_id/g" -e "s/TEAM_ID/$team/g" -e "s/GET_TASK_ALLOW/$get_task_allow/g" \
  "$(dirname "$0")/../entitlements.plist" > "$tmp/entitlements.plist"
# TestFlight needs this entitlement, which App Store profiles grant.
if [ "$(plutil -extract Entitlements.beta-reports-active raw "$tmp/p.plist" 2>/dev/null)" = true ]; then
  plutil -insert beta-reports-active -bool YES "$tmp/entitlements.plist"
fi
codesign --force --sign "$identity" --entitlements "$tmp/entitlements.plist" --timestamp=none "$app"
