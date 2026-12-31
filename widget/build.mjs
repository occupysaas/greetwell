// Builds widget/dist/loader.js and widget/dist/widget.js using Vite's bundler
// (zero extra npm dependencies) and enforces the W1 gzip size budgets:
//   - loader.js <= 3 KiB (3072 B) gzip
//   - widget.js <= 25 KiB (25600 B) gzip
import { mkdirSync, readFileSync, writeFileSync } from 'node:fs'
import { dirname, resolve } from 'node:path'
import { fileURLToPath } from 'node:url'
import { gzipSync } from 'node:zlib'
import { build } from '../web/node_modules/vite/dist/node/index.js'

const here = dirname(fileURLToPath(import.meta.url))
const distDir = resolve(here, 'dist')
mkdirSync(distDir, { recursive: true })

export const LOADER_GZIP_LIMIT = 3 * 1024 // 3 KiB
export const WIDGET_GZIP_LIMIT = 25 * 1024 // 25 KiB

const targets = [
  { entry: resolve(here, 'src/loader.ts'), file: 'loader.js', limit: LOADER_GZIP_LIMIT },
  { entry: resolve(here, 'src/widget.ts'), file: 'widget.js', limit: WIDGET_GZIP_LIMIT },
]

for (const t of targets) {
  await build({
    configFile: false,
    logLevel: 'silent',
    build: {
      emptyOutDir: false,
      outDir: distDir,
      minify: true,
      target: 'es2020',
      lib: {
        entry: t.entry,
        formats: ['iife'],
        name: t.file === 'loader.js' ? 'GreetwellLoader' : 'GreetwellWidget',
        fileName: () => t.file,
      },
      rollupOptions: {
        output: {
          inlineDynamicImports: true,
        },
      },
    },
  })
  const fullPath = resolve(distDir, t.file)
  const raw = readFileSync(fullPath)
  const gz = gzipSync(raw, { level: 9 }).byteLength
  const status = gz <= t.limit ? 'OK' : 'EXCEEDED'
  console.log(`widget/${t.file}: ${raw.byteLength} B raw, ${gz} B gzip (limit ${t.limit} B) [${status}]`)
  if (gz > t.limit) {
    throw new Error(`widget/${t.file} gzip size ${gz} B exceeds budget of ${t.limit} B`)
  }
}

// Keep .gitkeep intact so fresh checkouts can always embed widget/dist.
writeFileSync(resolve(distDir, '.gitkeep'), '')
