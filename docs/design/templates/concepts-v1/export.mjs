/** Export generated concepts to their documented viewport without creative image changes. */
import { createRequire } from 'node:module'
import { readFile, writeFile } from 'node:fs/promises'
import { fileURLToPath } from 'node:url'
import path from 'node:path'

const base = path.dirname(fileURLToPath(import.meta.url))
const require = createRequire(path.resolve(base, '../../../../web/package.json'))
const { chromium } = require('@playwright/test')
const manifest = JSON.parse(await readFile(path.join(base, 'generation.json'), 'utf8'))
const browser = await chromium.launch({ headless: true })
const results = []
try {
  for (const entry of manifest.concepts) {
    const bytes = await readFile(path.join(base, 'sources', `${entry.key}.png`))
    const width = bytes.readUInt32BE(16)
    const height = bytes.readUInt32BE(20)
    const target = entry.viewport
    const ratioDifference = Math.abs((width / height) / (target.width / target.height) - 1)
    if (ratioDifference > 0.01) {
      results.push({ key: entry.key, status: 'needs-correct-aspect', source: { width, height }, target })
      continue
    }
    const page = await browser.newPage({ viewport: target, deviceScaleFactor: 1 })
    await page.setContent('<!doctype html><html><body style="margin:0"><canvas></canvas></body></html>')
    const png = await page.evaluate(async ({ encoded, width, height }) => {
      const source = new Image()
      source.src = `data:image/png;base64,${encoded}`
      await source.decode()
      const canvas = document.querySelector('canvas')
      canvas.width = width
      canvas.height = height
      canvas.getContext('2d').drawImage(source, 0, 0, width, height)
      return canvas.toDataURL('image/png').split(',')[1]
    }, { encoded: bytes.toString('base64'), ...target })
    const output = path.join(base, `${entry.key}.png`)
    await writeFile(output, Buffer.from(png, 'base64'))
    await page.close()
    results.push({ key: entry.key, status: 'exported', source: { width, height }, output: path.basename(output), ...target })
  }
} finally {
  await browser.close()
}
await writeFile(path.join(base, 'exports.json'), JSON.stringify(results, null, 2) + '\n')
process.stdout.write(JSON.stringify(results, null, 2) + '\n')
