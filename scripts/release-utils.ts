import { dirname, resolve } from 'node:path'

export const repoRoot = resolve(import.meta.dir, '..')

export const fail = (message: string): never => {
  console.error(`Error: ${message}`)
  process.exit(1)
}

export const envFlag = (name: string, defaultValue: boolean) => {
  const value = process.env[name]
  return value == null || value === '' ? defaultValue : value !== '0'
}

export const requireEnv = (name: string) => process.env[name] || fail(`${name} is required.`)

export const ensureFile = async (path: string, message: string) => {
  if (!(await Bun.file(path).exists())) fail(message)
}

// The version is build/config.yml's, which the desktop builds use too. Android's
// versionCode, in build/android/app/build.gradle, is also the iOS build number.
export const versionInfo = async () => {
  const config = await Bun.file(resolve(repoRoot, 'build/config.yml')).text()
  const gradle = await Bun.file(resolve(repoRoot, 'build/android/app/build.gradle')).text()
  const version = config.match(/^ {2}version: "([^"]+)"/m)?.[1] ?? fail('No version in build/config.yml')
  const buildNumber = gradle.match(/^def appVersionCode = (\d+)/m)?.[1] ?? fail('No appVersionCode in build/android/app/build.gradle')
  return { version, buildNumber }
}

// The release's changelog, shared with the desktop release notes.
export const changelogSource = (version: string) => resolve(repoRoot, `changelogs/v${version}.txt`)

// App Review rejects release notes that name another platform (guideline 2.3.10).
const otherPlatforms = /\b(android|google play|f-droid|linux|flatpak|appimage|snap|desktop|macos|dmg)\b/i
const appleOtherPlatforms = (line: string) => otherPlatforms.test(line) || /\bWindows\b/.test(line)
const playOtherPlatforms = (line: string) => /\b(ios|ipad|ipados|iphone|app store|testflight)\b/i.test(line)

const writeNotes = async (source: string, destination: string, drop: (line: string) => boolean, limit: number) => {
  const lines = (await Bun.file(source).text()).split('\n')
  for (const line of lines.filter(drop)) console.log(`Dropping from release notes: ${line}`)
  const text = lines.filter((line) => !drop(line)).join('\n').trim()
  if (!text) fail(`No release notes left in ${source}`)
  if (text.length > limit) fail(`Release notes from ${source} are ${text.length} characters; the store allows ${limit}`)
  await Bun.$`mkdir -p ${dirname(destination)}`
  await Bun.write(destination, `${text}\n`)
}

export const writeAppleReleaseNotes = (source: string, destination: string) =>
  writeNotes(source, destination, appleOtherPlatforms, 4000)

export const writePlayReleaseNotes = (source: string, destination: string) =>
  writeNotes(source, destination, playOtherPlatforms, 500)

export const run = async (command: string[], env: Record<string, string | undefined> = {}) => {
  console.log(`$ ${command.join(' ')}`)
  const subprocess = Bun.spawn(command, {
    cwd: repoRoot,
    env: { ...process.env, ...env },
    stdout: 'inherit',
    stderr: 'inherit',
    stdin: 'inherit',
  })
  const exitCode = await subprocess.exited
  if (exitCode !== 0) fail(`Command failed with exit code ${exitCode}: ${command.join(' ')}`)
}

export const commandExists = async (command: string) =>
  (await Bun.spawn(['/bin/sh', '-c', `command -v ${command}`], { stdout: 'ignore', stderr: 'ignore' }).exited) === 0

export const requireFastlane = async () => {
  if (!(await commandExists('bundle'))) fail("bundle not found. Install Ruby's bundler.")
  const check = Bun.spawn(['bundle', 'check'], { cwd: repoRoot, stdout: 'ignore', stderr: 'ignore' })
  if ((await check.exited) !== 0) fail("fastlane is not installed. Run 'bundle config set path .bundle && bundle install' in the repo root.")
}
