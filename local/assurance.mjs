// Run only against synthetic, externally collected snapshot receipts.
// The reference payment scale is distinct from the actual 2500 pence posting.
import { readFileSync, writeFileSync, mkdirSync } from 'node:fs'
import { resolve, join } from 'node:path'
import { spawnSync } from 'node:child_process'
import { createHash } from 'node:crypto'
import assert from 'node:assert/strict'

const [ocaf, observations, output] = process.argv.slice(2).map(x => resolve(x))
const hash = x => createHash('sha256').update(x).digest('hex')
const template = readFileSync(join(ocaf, 'examples/payment.json'))
assert.equal(hash(template), '718fabc5c3f998db3c35a733b92b7db1314ccc87fb6baf254c5c080bae9cb45d')
const source = JSON.parse(readFileSync(observations))
assert.match(source.revision, /^[a-f0-9]{40}$/)
assert(['aws', 'cloudflare', 'gcp', 'postgres'].includes(source.provider))
assert.match(source.snapshot, /^[a-f0-9]{64}$/)
assert.match(source.seal, /^[a-f0-9]{64}$/)
assert.equal(source.maker, 'maker')
assert.equal(source.checker, 'checker')
assert.equal(source.decision, 'release')
mkdirSync(output)
const context = {
  ...JSON.parse(template).context,
  software: source.revision,
  environment: source.provider,
  permissions: source.seal,
  procedure: source.snapshot,
}
const scope = join(output, 'context.json')
writeFileSync(scope, JSON.stringify(context))
const names = { maker: 'Alice', checker: 'Bob' }
for (const [reviewer, amount, expected] of [
  [source.checker, 5000, 'allow'],
  [source.maker, 5000, 'block'],
  [source.checker, 55000, 'block'],
]) {
  const item = JSON.parse(template)
  item.context = context
  item.input = {
    initiator: names[source.maker],
    first: names[reviewer],
    second: 'None',
    pounds: amount,
    override: false,
  }
  item.observed = expected
  const body = JSON.stringify(item),
    pin = hash(body)
  const base = join(output, reviewer + '-' + amount)
  writeFileSync(base + '.json', body)
  function verify(tick) {
    return spawnSync(
      process.execPath,
      ['ocaf.mjs', 'verify', base + '.json', pin, scope, String(tick)],
      { cwd: ocaf, encoding: 'utf8' },
    )
  }
  const live = verify(10),
    expired = verify(100)
  assert.equal(live.status, 0, live.stdout + live.stderr)
  assert.equal(expired.status, 1, expired.stdout + expired.stderr)
  assert.equal(JSON.parse(live.stdout).replayed, expected)
  assert.equal(JSON.parse(live.stdout).assessment, 'supported_synthetic')
  assert.deepEqual(JSON.parse(expired.stdout).reasons, ['outside_validity'])
  writeFileSync(base + '.replay.json', live.stdout)
  writeFileSync(base + '.expired.json', expired.stdout)
  console.log(source.provider, reviewer, amount, expected, pin)
}
