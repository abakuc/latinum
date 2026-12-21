// Disposable process challenge. Only receives the browser test's private directory.
const { spawn, spawnSync } = require('node:child_process')
const { once } = require('node:events')
const { join } = require('node:path')
const assert = require('node:assert/strict')
let worker
async function start(dir) {
  const root = process.env.LATINUM_TOOLS
  worker = spawn(
    join(root, 'sandbox'),
    [dir, join(root, 'tigerbeetle'), join(__dirname, 'decisions.wasm')],
    {
      stdio: ['ignore', 'pipe', 'inherit'],
    },
  )
  await new Promise((resolve, reject) => {
    const timer = setTimeout(() => reject(Error('sandbox timeout')), 35000)
    worker.once('exit', () => {
      clearTimeout(timer)
      reject(Error('sandbox stopped'))
    })
    worker.stdout.once('data', line => {
      clearTimeout(timer)
      if (line.toString().includes('sandbox ready')) resolve()
      else reject(Error('unexpected readiness'))
    })
  })
}
async function stop() {
  if (worker && worker.exitCode === null && !worker.signalCode) {
    const done = once(worker, 'exit')
    worker.kill('SIGTERM')
    await done
  }
}
async function inspect(page, tenant, expected) {
  let snapshot
  for (let i = 0; i < 40; i++) {
    const reply = await page.evaluate(async () => {
      const response = await fetch('/ledger')
      return { status: response.status, body: await response.json() }
    })
    if (reply.status === 200) {
      snapshot = reply.body
      break
    }
    assert.equal(reply.status, 503)
    await new Promise(resolve => setTimeout(resolve, 250))
  }
  assert(snapshot)
  assert.equal(snapshot.scope, tenant === 'north' ? 'north/gbp7' : 'south/usd7')
  assert.equal(snapshot.history.length, 1)
  const id = snapshot.history[0].operation
  const lookup = await page.evaluate(async id => {
    const list = await (await fetch('/transfers')).json()
    const transfer = await (await fetch('/transfers/' + id)).json()
    const missing = (await fetch('/transfers/missing')).status
    const scoped = (await fetch('/transfers?scope=south')).status
    return { list, transfer, missing, scoped }
  }, id)
  assert.equal(lookup.missing, 404)
  assert.equal(lookup.scoped, 403)
  assert.deepEqual(
    lookup.list.transfers.find(t => t.transferId === id),
    {
      ...lookup.transfer,
      asOf: lookup.list.transfers[0].asOf,
    },
  )
  assert.equal(lookup.transfer.scope, snapshot.scope)
  assert.equal(lookup.transfer.transferId, id)
  assert.equal(lookup.transfer.status, 'settled')
  assert.equal(lookup.transfer.settlementId, snapshot.history[0].settlement)
  assert.equal(lookup.transfer.amount, snapshot.received)
  assert.match(
    await page.locator('#identity').innerText(),
    tenant === 'north' ? /Ferenginar Treasury · GBP/ : /Tower of Commerce · USD/,
  )
  assert.equal(snapshot.scale, 7)
  assert.equal(snapshot.currency, tenant === 'north' ? 'GBP' : 'USD')
  assert.equal(snapshot.received, tenant === 'north' ? '600000000' : '1')
  assert.equal(BigInt(snapshot.available) + BigInt(snapshot.received), 100000000000n)
  assert.equal(snapshot.history[0].amount, snapshot.received)
  assert.notEqual(snapshot.history[0].reservation, snapshot.history[0].settlement)
  assert.match(snapshot.evidence, /^[a-f0-9]{64}$/)
  await page.reload()
  await page.locator('[data-nav="Overview"]').click()
  const recent = page.locator('[data-grid=Transfers]')
  await recent.locator('tbody').getByText('Settled', { exact: true }).waitFor()
  await accessibility(page)
  const accounts = page.locator('[data-grid=Accounts]')
  await accounts.getByRole('searchbox').fill('escrow')
  await accounts.locator('tbody tr').first().waitFor()
  await accounts.getByText('1 record', { exact: true }).waitFor()
  assert.equal(await accounts.locator('tbody tr').count(), 1)
  await accounts.locator('.row-link').focus()
  await page.keyboard.press('Enter')
  await page.locator('#drawer').waitFor()
  await page.locator('#drawer').getByText('Account details', { exact: true }).waitFor()
  await page.keyboard.press('Escape')
  assert(await accounts.locator('.row-link').evaluate(x => x === document.activeElement))
  assert.equal(await accounts.getByRole('searchbox').inputValue(), 'escrow')
  await page.getByRole('button', { name: 'Pair viewer' }).focus()
  await page.keyboard.press('Enter')
  await page
    .locator('#code')
    .filter({ hasText: /^[A-Za-z0-9_-]{43}$/ })
    .waitFor()
  const code = await page.locator('#code').textContent()
  const run = () =>
    spawnSync(join(process.env.LATINUM_TOOLS, 'terminal'), [], {
      input: code + '\n',
      encoding: 'utf8',
      timeout: 5000,
    })
  const first = run()
  assert.equal(first.status, 0, first.stderr)
  assert(first.stdout.includes(snapshot.evidence))
  assert.equal(
    snapshot.organisation,
    tenant === 'north' ? 'Ferenginar Treasury' : 'Tower of Commerce',
  )
  assert(first.stdout.includes(snapshot.organisation))
  assert(first.stdout.includes(tenant === 'north' ? 'GBP 60.0000000' : 'USD 0.0000001'))
  assert.notEqual(run().status, 0)
  assert.equal(await page.evaluate(async () => (await fetch('/ledger?scope=south')).status), 403)
  await page.keyboard.press('Escape')
  // Pairing opens a drawer. Inspect the shared view after dismissing it.
  if (expected) {
    const panel = page.locator('#domain-view')
    await panel.locator('summary').click()
    assert.equal(await panel.locator('pre').textContent(), expected)
    assert.equal(snapshot.domain, expected)
    assert(first.stdout.includes(expected))
    await accessibility(page)
  } else {
    assert.equal(snapshot.domain, undefined)
    assert.equal(await page.locator('#domain-view').count(), 0)
    assert(!first.stdout.includes('Installed domain'))
  }
  return snapshot
}
async function challenge(dir, act) {
  const north = act('north', 'bob').p
  const south = act('south', 'bob').p
  const pkg = process.env.LATINUM_TEST_PACKAGE
  const expected = pkg ? ({
    escrow: 'escrow 1.0.0\nDeal 1\nOrganisation 0\nProject 0\ndeal sample\n',
    marketplace: 'marketplace 1.0.0\nMarketplace 0\nMerchant 1\nOrder 0\nmerchant sample\n',
  })[pkg] : undefined
  if (pkg) assert(expected)
  const initial = await inspect(north, 'north', expected)
  if (expected) {
    const second = act('north', 'carol').p
    await second.reload()
    await second.locator('[data-nav=Overview]').waitFor()
    const peer = await inspect(second, 'north')
    assert.equal(peer.evidence, initial.evidence)
  }
  const other = await inspect(south, 'south')
  assert.notEqual(initial.history[0].settlement, other.history[0].settlement)
  await stop()
  assert.equal(await north.evaluate(async () => (await fetch('/ledger')).status), 503)
  assert.equal(await north.evaluate(async () => (await fetch('/transfers')).status), 503)
  await start(dir)
  const recovered = await inspect(north, 'north', expected)
  assert.equal(recovered.evidence, initial.evidence)
  await north.locator('#logout').click()
  await north.locator('#login').waitFor()
  assert.equal(await north.locator('#domain-view').count(), 0)
  if (pkg) console.log(
    'Verified installed snapshot, scoped absence, pairing, restart and logout',
    pkg,
    process.argv.includes('--desktop') ? 'desktop' : 'web',
  )
  assert.equal(await north.evaluate(async () => (await fetch('/ledger')).status), 403)
  assert.equal(await north.evaluate(async () => (await fetch('/transfers/one')).status), 403)
  console.log(
    'Verified two scoped reservations, settlements, reconciliation, restart and one-use pairing',
  )
}
module.exports = { start, stop, challenge }

async function accessibility(page) {
  await page.evaluate(require('axe-core').source)
  const result = await page.evaluate(async () => {
    const report = await axe.run(document, {
      runOnly: {
        type: 'tag',
        values: ['wcag2a', 'wcag2aa', 'wcag21a', 'wcag21aa', 'wcag22aa'],
      },
    })
    return report.violations.map(v => [v.id, v.nodes.map(n => n.target)])
  })
  assert.deepEqual(result, [])
}
module.exports.accessibility = accessibility
