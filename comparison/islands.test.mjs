import test from 'node:test'
import assert from 'node:assert/strict'
import { createHash } from 'node:crypto'
import { readFileSync } from 'node:fs'

// Public v1.0.0, upstream commit and paths in local/islands.md.
test('gohtmxelm broker and MIT notice match the reviewed release', () => {
  for (const [file, digest] of [
    ['gohtmxelm-broker.js', '180da1d27161fcf870f84acda4d86c3a2ee4630d353877b7b1c3960759c4ae17'],
    ['gohtmxelm.LICENSE', '4f5bfb262ca8d867999b75d3a2de474fc1650cf7076e9112e879c8ab5f02d731'],
  ]) {
    const bytes = readFileSync(new URL('./vendor/' + file, import.meta.url))
    assert.equal(createHash('sha256').update(bytes).digest('hex'), digest, file)
  }
})

test('vendored components match the reviewed design-system distribution', () => {
  const base = new URL('./vendor/design-system/', import.meta.url)
  const manifest = JSON.parse(readFileSync(new URL('manifest.json', base)))
  assert.equal(manifest.name, '@abakuc/design-system')
  assert.equal(manifest.version, '0.2.0')
  const entries = Object.entries(manifest.files).filter(([path]) => path.startsWith('components/'))
  assert.equal(entries.length, 5)
  for (const [name, digest] of entries) {
    const bytes = readFileSync(new URL(name.slice('components/'.length), base))
    assert.equal(createHash('sha256').update(bytes).digest('hex'), digest, name)
  }
})
