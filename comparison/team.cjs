// Exercise a non-default directory entirely through the visible payment controls.
const { chromium } = require('playwright-core')
const { spawn, spawnSync } = require('node:child_process')
const { once } = require('node:events')
const fs = require('node:fs')
const { join } = require('node:path')
const { tmpdir } = require('node:os')
const assert = require('node:assert/strict')
const ledger = require('./connected.cjs')
const home = fs.mkdtempSync(join(tmpdir(), 'latinum-team-'))
const file = join(home, 'config.yml')
const people = ['mina', 'rui', 'sam', 'dana', 'jo']
const seed = `workspaces:
  - scope: south/eur7
    name: Studio
    accounts: { "revenue:fees": revenue }
    members:
      - {id: mina, name: Mina, role: admin}
      - {id: rui, name: Rui, role: admin}
      - {id: sam, name: Sam, role: operations}
      - {id: dana, name: Dana, role: reviewer}
      - {id: jo, name: Jo, role: reviewer}
`
const args = ['server.mjs', home, '--connected']
const options = { cwd: __dirname, env: { ...process.env, LATINUM_CONFIG: file } }
let server, browser
const input = process.argv.includes('--barriers')
  ? require('node:readline').createInterface({ input: process.stdin })
  : null
async function barrier(step) {
  if (!input) return
  console.log('observe', step, home)
  const [reply] = await once(input, 'line')
  assert.equal(reply, 'continue')
}
async function click(page, button) {
  const [response] = await Promise.all([
    page.waitForResponse(r => r.url().endsWith('/finish')),
    button.click(),
  ])
  assert(response.ok())
  await page.locator('body[aria-busy]').waitFor({ state: 'detached' })
}
async function start() {
  server = spawn(process.execPath, args, { ...options, stdio: ['ignore', 'pipe', 'inherit'] })
  await Promise.race([
    once(server.stdout, 'data'),
    once(server, 'exit').then(() => {
      throw Error('gateway failed')
    }),
  ])
}
async function stop() {
  if (!server || server.exitCode !== null) return
  const done = once(server, 'exit')
  server.kill()
  await done
  server = null
}
async function run() {
  fs.writeFileSync(file, seed)
  await start()
  await ledger.start(home)
  const tokenFile = join(home, 'invitations.json')
  const invites = JSON.parse(fs.readFileSync(tokenFile))
  assert.deepEqual(
    Object.keys(invites),
    people.map(p => 'south/eur7/' + p),
  )
  browser = await chromium.launch({ executablePath: process.env.CHROME_BIN })
  const pages = []
  for (const person of people) {
    const p = await browser.newPage({ viewport: { width: 1280, height: 850 } })
    p.setDefaultTimeout(10000)
    const dev = await p.context().newCDPSession(p)
    await dev.send('WebAuthn.enable')
    await dev.send('WebAuthn.addVirtualAuthenticator', {
      options: {
        protocol: 'ctap2',
        transport: 'internal',
        hasResidentKey: true,
        hasUserVerification: true,
        isUserVerified: true,
        automaticPresenceSimulation: true,
      },
    })
    await p.goto('http://localhost:8791')
    await p.selectOption('#person', person)
    if (person === 'sam') assert.equal(await p.locator('#role b').innerText(), 'Payment operator')
    assert.equal(await p.locator('#tenant option').count(), 1)
    assert.equal(await p.locator('#person option').count(), people.length)
    await p.locator('#enrol summary').click()
    await p.fill('#token', invites['south/eur7/' + person])
    await click(p, p.locator('#register'))
    await click(p, p.locator('#login'))
    pages.push(p)
  }
  const [admin, second, maker, first, last] = pages
  await click(admin, admin.locator('#draft'))
  await click(admin, admin.getByRole('button', { name: 'Test connection' }))
  await second.click('#refresh')
  await click(second, second.getByRole('button', { name: 'Activate tested mapping' }))
  for (const [i, p] of pages.entries()) {
    await p.reload()
    await p.selectOption('#person', people[i])
    await click(p, p.locator('#login'))
    assert.equal(await p.locator('#submit').isVisible(), p === maker)
    assert.equal(await p.locator('#admin').isVisible(), i < 2)
  }
  await maker.fill('#key', 'invoice-1042')
  await maker.fill('#payee', 'Paperworks')
  for (const invalid of ['0.00000001', '1.00000000', '1e1', '0', '-1', '100.0000001']) {
    await maker.fill('#amount', invalid)
    await maker.click('#submit')
    assert.match(await maker.locator('#status').innerText(), /Enter/)
  }
  await maker.fill('#amount', '60.0001')
  await click(maker, maker.locator('#submit'))
  assert.match(await maker.locator('#items').innerText(), /EUR 60.0001/)
  for (const reviewer of [first, last]) {
    await reviewer.click('#refresh')
    await reviewer.locator('#notices article').waitFor()
    await click(reviewer, reviewer.getByRole('button', { name: 'Approve', exact: true }))
  }
  await maker.click('#refresh')
  await maker.locator('#history article').waitFor()
  assert.match(await maker.locator('#history').innerText(), /EUR 60.0001 · settled/)
  const snapshot = await maker.evaluate(async () => (await fetch('/ledger')).json())
  assert.equal(snapshot.scale, 7)
  assert.equal(snapshot.currency, 'EUR')
  assert.equal(snapshot.history[0].amount, '600001000')
  assert.equal(snapshot.funding, '100000000000')
  assert.equal(BigInt(snapshot.received) + BigInt(snapshot.available), BigInt(snapshot.funding))
  await ledger.accessibility(maker)
  // Use the same passkeys with a named split, partial refund and exact reversal.
  const call = (path, data) =>
    maker.evaluate(
      async ({ path, data }) => {
        const r = await fetch(
          path,
          data
            ? {
                method: 'POST',
                headers: { 'Content-Type': 'application/json' },
                body: JSON.stringify(data),
              }
            : {},
        )
        return { status: r.status, body: await r.json() }
      },
      { path, data },
    )
  const post = (debit, credit, amount) => ({ debit, credit, amount })
  const transfer = async (transferId, request) => {
    const command = { transferId, request }
    const preview = await call('/transfers/preview', command)
    assert.equal(preview.status, 200, JSON.stringify(preview))
    command.previewDigest = preview.body.digest
    assert.equal(preview.body.required, 2)
    const submit = async payload =>
      maker.evaluate(async body => {
        const post = async (path, data) =>
          fetch(path, {
            method: 'POST',
            headers: { 'Content-Type': 'application/json' },
            body: JSON.stringify(data),
          })
        const start = await (await post('/transfers', body)).json()
        const credential = await SimpleWebAuthnBrowser.startAuthentication({
          optionsJSON: start.options,
        })
        return (await post('/finish', { ticket: start.ticket, credential })).status
      }, payload)
    assert.equal(await submit({ ...command, request: { ...request, reference: 'changed' } }), 403)
    if (transferId === 'refund-1') {
      await maker.click('#refresh')
      await maker.click('#programme summary')
      await maker.selectOption('#template', 'refund')
      await maker.fill('#plan-id', transferId)
      await maker.fill('#reference', request.reference)
      await maker.fill('#original', request.original)
      await maker.fill('#units', '0.0001')
      await maker.click('#preview')
      await maker.locator('#confirm:enabled').waitFor()
      assert.match(await maker.innerText('#review'), /beneficiary → escrow · EUR 0.0001/)
      await maker.fill('#units', '1')
      assert(await maker.isDisabled('#confirm'))
      await maker.fill('#units', '0.0001')
      await maker.click('#preview')
      await click(maker, maker.locator('#confirm'))
    } else assert.equal(await submit(command), 200)
    assert.equal(await submit(command), 200)
    for (const reviewer of [first, last]) {
      await reviewer.click('#refresh')
      const row = reviewer.locator('#items article').filter({ hasText: transferId + ' · ' })
      await click(reviewer, row.getByRole('button', { name: 'Approve', exact: true }))
    }
    for (let i = 0; i < 40; i++) {
      const read = await call('/transfers/' + transferId + '/evidence')
      if (read.status === 200 && read.body.transfer.status === 'settled') {
        assert.equal(read.body.approvals.length, 2)
        assert.equal(read.body.observation, 'unqualified')
        if (process.env.LATINUM_BROKER) {
          assert.equal(read.body.delivery.provider, process.env.PROFILE)
          assert.equal(read.body.delivery.receipts.length, read.body.transfer.postings.length)
          for (const leg of read.body.delivery.receipts)
            for (const digest of [leg.reservation, leg.settlement])
              assert.match(digest, /^[0-9a-f]{64}$/)
        }
        return read.body.transfer
      }
      await new Promise(resolve => setTimeout(resolve, 250))
    }
    throw Error('unreconciled ' + transferId)
  }
  const split = await transfer('purchase', {
    template: 'split',
    reference: 'INV-1',
    metadata: { channel: 'shop' },
    postings: [
      post('escrow', 'beneficiary', '98000000'),
      post('escrow', 'revenue:fees', '2000000'),
    ],
  })
  assert.equal(split.postings.length, 2)
  await transfer('refund-1', {
    template: 'refund',
    reference: 'R1',
    original: 'purchase',
    postings: [post('beneficiary', 'escrow', '1000')],
  })
  assert.equal(
    (
      await call('/transfers/preview', {
        transferId: 'too-much',
        request: {
          template: 'refund',
          reference: 'R2',
          original: 'purchase',
          postings: [post('beneficiary', 'escrow', '98000000')],
        },
      })
    ).status,
    403,
  )
  const reversed = await transfer('correction', {
    template: 'reversal',
    reference: 'R3',
    original: 'purchase',
  })
  assert.equal(reversed.amount, '99999000')
  assert.equal((await call('/accounts/revenue:fees/statement')).body.entries.length, 2)
  const report = (await call('/trial-balance')).body
  assert.equal(report.debits, report.credits)
  if (process.env.PROFILE_EVIDENCE)
    fs.writeFileSync(
      process.env.PROFILE_EVIDENCE,
      JSON.stringify(
        {
          profile: process.env.PROFILE,
          report,
          split,
          reversed,
          snapshot: (await call('/ledger')).body,
        },
        null,
        2,
      ),
    )
  assert.equal(report.debits, '100800001000')
  assert.equal((await call('/ledger')).body.available, snapshot.available)
  await ledger.stop()
  await barrier('closed')
  await ledger.start(home)
  for (let i = 0; i < 40; i++) {
    if ((await call('/trial-balance')).status === 200) break
    await new Promise(resolve => setTimeout(resolve, 250))
  }
  assert.equal((await call('/trial-balance')).body.evidence, report.evidence)
  await ledger.stop()
  await barrier('closed')
  fs.writeFileSync(
    file,
    seed.replace('name: Sam', 'name: Max').replace('name: Studio', 'name: Exchange'),
  )
  await stop()
  await start()
  assert.deepEqual(JSON.parse(fs.readFileSync(tokenFile)), invites)
  await maker.goto('http://localhost:8791')
  assert.equal(
    await maker.locator('#person option[value=sam]').innerText(),
    'Max · Payment operator',
  )
  assert.equal(await maker.locator('#tenant option').innerText(), 'Exchange · EUR')
  assert.equal(await maker.locator('#tenant').inputValue(), 'south/eur7')
  await stop()
  fs.writeFileSync(file, seed.replace('sam', 'different'))
  const changed = spawnSync(process.execPath, args, { ...options, timeout: 3000, encoding: 'utf8' })
  assert.equal(changed.status, 1)
  assert.match(changed.stderr, /differs from the initial/)
  console.log('Custom team created, activated, approved, settled and retained. Remapping refused.')
}
run()
  .catch(e => {
    console.error(e)
    process.exitCode = 1
  })
  .finally(async () => {
    input?.close()
    await browser?.close()
    await ledger.stop()
    await stop()
    fs.rmSync(home, { recursive: true, force: true })
  })
