#!/usr/bin/env bash
# Usage: toolchain-info.sh SDK INFO_PLIST
# Adds the SDK and Xcode keys that Xcode writes into every app's Info.plist.
# App Store Connect checks them to tell which SDK an app was built with.
set -euo pipefail

sdk=$1 plist=$2
set_key() {
  /usr/libexec/PlistBuddy -c "Delete :$1" "$plist" 2> /dev/null || true
  /usr/libexec/PlistBuddy -c "Add :$1 string $2" "$plist"
}

sdk_version=$(xcrun --sdk "$sdk" --show-sdk-version)
xcode_version=$(xcodebuild -version | awk '/^Xcode/ {print $2}')
IFS=. read -r major minor patch <<< "$xcode_version"
set_key DTPlatformName "$sdk"
set_key DTPlatformVersion "$sdk_version"
set_key DTPlatformBuild "$(xcrun --sdk "$sdk" --show-sdk-build-version)"
set_key DTSDKName "$sdk$sdk_version"
set_key DTSDKBuild "$(xcrun --sdk "$sdk" --show-sdk-build-version)"
set_key DTXcode "$(printf '%02d%d%d' "$major" "${minor:-0}" "${patch:-0}")"
set_key DTXcodeBuild "$(xcodebuild -version | awk '/^Build version/ {print $3}')"
set_key DTCompiler com.apple.compilers.llvm.clang.1_0
set_key BuildMachineOSBuild "$(sw_vers -buildVersion)"
