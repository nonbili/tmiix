#!/usr/bin/env bun
// Builds an App Store IPA and uploads it to App Store Connect.
//
//   APP_STORE_KEY_ID=… APP_STORE_ISSUER_ID=… APP_STORE_KEY_FILEPATH=~/.gradle/nonbili-as.p8 \
//     scripts/upload-app-store.ts
//
// IOS_SUBMIT_FOR_REVIEW=1 also submits it for review (IOS_AUTOMATIC_RELEASE=1
// releases it once approved). SKIP_BUILD=1 uploads build/ios/.generated/tmiix.ipa as it is.
import { resolve } from 'node:path'
import {
  changelogSource,
  ensureFile,
  envFlag,
  fail,
  repoRoot,
  requireEnv,
  requireFastlane,
  run,
  versionInfo,
  writeAppleReleaseNotes,
} from './release-utils'

const ipa = process.env.IPA_PATH ?? resolve(repoRoot, 'build/ios/.generated/tmiix.ipa')
const profile = resolve(repoRoot, 'build/ios/.generated/appstore.mobileprovision')
requireEnv('APP_STORE_KEY_ID')
requireEnv('APP_STORE_ISSUER_ID')
if (!process.env.APP_STORE_KEY_FILEPATH && !process.env.APP_STORE_KEY) fail('set APP_STORE_KEY_FILEPATH or APP_STORE_KEY.')
if (process.env.APP_STORE_KEY_FILEPATH) {
  await ensureFile(process.env.APP_STORE_KEY_FILEPATH, `App Store Connect API key not found: ${process.env.APP_STORE_KEY_FILEPATH}`)
}
await requireFastlane()

const { version, buildNumber } = await versionInfo()
const source = changelogSource(version)
await ensureFile(source, `Changelog not found: ${source}`)
await writeAppleReleaseNotes(source, resolve(repoRoot, 'fastlane/metadata/ios/en-US/release_notes.txt'))

if (!envFlag('SKIP_BUILD', false)) {
  await run(['bundle', 'exec', 'fastlane', 'ios', 'signing'])
  await run(['wails3', 'task', 'ios:package', `PROVISIONING_PROFILE=${profile}`])
}
await ensureFile(ipa, `IPA not found: ${ipa}`)

console.log(`Uploading Tmiix ${version} (${buildNumber}) to App Store Connect...`)
await run(['bundle', 'exec', 'fastlane', 'ios', 'upload_ipa'], {
  IPA_PATH: ipa,
  IOS_APP_VERSION: version,
  IOS_BUILD_NUMBER: buildNumber,
  IOS_SUBMIT_FOR_REVIEW: envFlag('IOS_SUBMIT_FOR_REVIEW', false) ? '1' : '0',
  IOS_AUTOMATIC_RELEASE: envFlag('IOS_AUTOMATIC_RELEASE', false) ? '1' : '0',
})
