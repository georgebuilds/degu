#!/usr/bin/env node
// Stage the Vite single-file bundle and local single-threaded @ffmpeg/core
// assets into the Go embed directory.
//
// Wails' `frontend:build` doesn't pass through a shell, so chained commands
// (`npm run build && cp …`) get mangled — extra args land on the final
// program. This script wraps all staging steps so Wails (and the Makefile, and
// CI) can call a single executable.

import { execSync } from 'node:child_process'
import { createHash } from 'node:crypto'
import { copyFileSync, mkdirSync, readFileSync, rmSync } from 'node:fs'
import { dirname, resolve } from 'node:path'

const root = resolve(import.meta.dirname, '..')
const dist = resolve(root, 'dist/index.html')
const target = resolve(root, 'internal/server/static/index.html')
const ffmpegSrcDir = resolve(root, 'node_modules/@ffmpeg/core/dist/esm')
const ffmpegDstDir = resolve(root, 'internal/server/static/ffmpeg')
const scopeSrc = readFileSync(resolve(root, 'src/lib/video-trim-scope.ts'), 'utf8')
const ffmpegFiles = [
  'ffmpeg-core.js',
  'ffmpeg-core.wasm',
]

execSync('npm run build', { stdio: 'inherit', cwd: root })

mkdirSync(dirname(target), { recursive: true })
copyFileSync(dist, target)

rmSync(ffmpegDstDir, { recursive: true, force: true })
mkdirSync(ffmpegDstDir, { recursive: true })
for (const file of ffmpegFiles) {
  const srcPath = resolve(ffmpegSrcDir, file)
  const digest = createHash('sha256').update(readFileSync(srcPath)).digest('hex')
  if (!scopeSrc.includes(digest)) {
    throw new Error(
      `embed: SHA-256 mismatch for ${file} (${digest}) — update FFMPEG_CORE_SHA256 in src/lib/video-trim-scope.ts`,
    )
  }
  copyFileSync(srcPath, resolve(ffmpegDstDir, file))
}

console.log(`embed: staged ${dist} → ${target}`)
console.log(`embed: staged @ffmpeg/core (${ffmpegFiles.join(', ')}) → ${ffmpegDstDir}`)
