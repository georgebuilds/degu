import assert from 'node:assert/strict'
import { createHash } from 'node:crypto'
import { createReadStream } from 'node:fs'
import { readFile, readdir, writeFile } from 'node:fs/promises'
import { join } from 'node:path'
import { pathToFileURL } from 'node:url'

export function assetNames(tag, platforms) {
  assert.match(tag, /^v\d+\.\d+\.\d+$/)
  const names = []
  if (platforms.includes('mac')) names.push(`degu-${tag}-darwin-arm64.zip`, `degu-cli-${tag}-darwin-arm64`)
  if (platforms.includes('linux')) names.push(`degu-${tag}-linux-amd64.tar.gz`, `degu-cli-${tag}-linux-amd64`, `degu-cli-${tag}-linux-arm64`)
  if (platforms.includes('windows')) names.push(`degu-${tag}-windows-amd64.zip`, `degu-cli-${tag}-windows-amd64.exe`)
  return names
}

export async function verifyAssets(dir, tag, platforms) {
  const names = assetNames(tag, platforms)
  assert.ok(names.length > 0, 'Select at least one release platform')
  assert.deepEqual((await readdir(dir)).sort(), names.flatMap(name => [name, name + '.sha256']).sort())
  for (const name of names) {
    const checksum = await readFile(join(dir, name + '.sha256'), 'utf8')
    const match = /^([a-f0-9]{64}) [ *]([^\r\n]+)\r?\n?$/.exec(checksum)
    assert.equal(match?.[2], name, `Expected a checksum record for ${name}`)
    const hash = createHash('sha256')
    for await (const chunk of createReadStream(join(dir, name))) hash.update(chunk)
    assert.equal(hash.digest('hex'), match[1], `Checksum mismatch for ${name}`)
  }
}

export function releaseNotes(tag, platforms) {
  const lines = [
    `# degu ${tag}`, '',
    'Drop degu into a media folder and open it. Tags and other library metadata live next to your files in `degu.db`.', '',
  ]
  if (platforms.includes('mac')) lines.push(
    '## macOS (Apple Silicon, macOS 12 or later)', '',
    `Download and unzip \`degu-${tag}-darwin-arm64.zip\`. Drag \`degu.app\` into your media folder using Finder.`,
    `The app is ad-hoc signed. Clear quarantine with \`xattr -cr degu.app\` (or \`xattr -cr degu-cli-${tag}-darwin-arm64\` for the CLI) before opening it.`, '',
  )
  if (platforms.includes('linux')) lines.push(
    '## Linux (x86_64 GUI and x86_64/arm64 CLI)', '',
    `Extract \`degu-${tag}-linux-amd64.tar.gz\` into your media folder and run \`./degu\`.`,
    'The desktop app requires GTK 3 and WebKitGTK 4.1. On hosts that restrict unprivileged user namespaces, [allow the installed executable to start the WebKit sandbox](https://github.com/wailsapp/wails/issues/6172).', '',
  )
  if (platforms.includes('windows')) lines.push(
    '## Windows (x64)', '',
    `Extract \`degu-${tag}-windows-amd64.zip\` into your media folder and open \`degu.exe\` with WebView2 installed.`,
    'Windows artifacts are unsigned. Verify the download against its published `.sha256` sidecar.', '',
  )
  lines.push(
    '## Headless CLI', '',
    'Run the `degu-cli-*` binary from your media folder or pass the folder as a path. Verify the downloaded binary against its `.sha256` sidecar.', '',
  )
  return lines.join('\n')
}

if (process.argv[1] && import.meta.url === pathToFileURL(process.argv[1]).href) {
  const [, , dir, tag, notes] = process.argv
  const platforms = ['mac', 'linux', 'windows'].filter(platform => process.env[`INCLUDE_${platform.toUpperCase()}`] === 'true')
  await verifyAssets(dir, tag, platforms)
  await writeFile(notes, process.env.NOTES || releaseNotes(tag, platforms))
}
