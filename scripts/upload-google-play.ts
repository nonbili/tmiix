#!/usr/bin/env bun
// Builds a signed release AAB and uploads it to a Google Play track.
//
//   GOOGLE_PLAY_JSON_KEY=~/.gradle/nonbili-sa.json scripts/upload-google-play.ts [track]
//
// The track defaults to production. SKIP_BUILD=1 uploads build/bin/tmiix.aab as
// it is; GOOGLE_PLAY_UPLOAD_METADATA=1 also uploads the listing text.
import { resolve } from 'node:path'
import {
  changelogSource,
  ensureFile,
  envFlag,
  fail,
  repoRoot,
  requireFastlane,
  run,
  versionInfo,
  writePlayReleaseNotes,
} from './release-utils'

const track = Bun.argv[2] ?? process.env.GOOGLE_PLAY_TRACK ?? 'production'
const aab = process.env.AAB_PATH ?? resolve(repoRoot, 'build/bin/tmiix.aab')
const jsonKey = process.env.GOOGLE_PLAY_JSON_KEY ?? process.env.SUPPLY_JSON_KEY
if (!jsonKey && !process.env.GOOGLE_PLAY_JSON_KEY_DATA) fail('set GOOGLE_PLAY_JSON_KEY to the Play service account JSON file.')
if (jsonKey) await ensureFile(jsonKey, `Google Play service account JSON not found: ${jsonKey}`)
await requireFastlane()

const { version, buildNumber } = await versionInfo()
const source = changelogSource(version)
await ensureFile(source, `Changelog not found: ${source}`)
await writePlayReleaseNotes(source, resolve(repoRoot, `fastlane/metadata/android/en-US/changelogs/${buildNumber}.txt`))

if (!envFlag('SKIP_BUILD', false)) {
  // arm64 for phones and tablets, x86_64 for Chromebooks.
  await run(['wails3', 'task', 'android:bundle:fat'])
}
await ensureFile(aab, `AAB not found: ${aab}`)

console.log(`Uploading Tmiix ${version} (${buildNumber}) to the ${track} track...`)
await run(['bundle', 'exec', 'fastlane', 'android', 'upload_aab'], {
  AAB_PATH: aab,
  GOOGLE_PLAY_TRACK: track,
  GOOGLE_PLAY_JSON_KEY: jsonKey,
})
