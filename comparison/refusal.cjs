// Close a release the ledger refused, end to end through the console and the
// identity gateway with passkeys, against an isolated development replica
// (specs/refusal, #102). Synthetic directory and amounts only.
const { chromium } = require('playwright-core')
const { spawn, spawnSync } = require('node:child_process')
const { once } = require('node:events')
const fs = require('node:fs')
const { join } = require('node:path')
const { tmpdir } = require('node:os')
const assert = require('node:assert/strict')
const root = process.env.LATINUM_TOOLS
const home = fs.mkdtempSync(join(tmpdir(), 'latinum-refusal-'))
fs.chmodSync(home, 0o700)
const file = join(home, 'config.yml')
const scope = 'south/eur7'
const people = ['mina', 'rui', 'sam', 'dana', 'jo']
fs.writeFileSync(
  file,
  `workspaces:
  - scope: ${scope}
    name: Studio
    members:
      - {id: mina, name: Mina, role: admin}
      - {id: rui, name: Rui, role: admin}
      - {id: sam, name: Sam, role: operations}
      - {id: dana, name: Dana, role: reviewer}
      - {id: jo, name: Jo, role: reviewer}
`,
)
let server, worker, browser
const log = []
async function startGateway() {
  server = spawn(process.execPath, ['server.mjs', home, '--connected'], {
    cwd: __dirname,
    env: { ...process.env, LATINUM_CONFIG: file },
    stdio: ['ignore', 'pipe', 'inherit'],
  })
  await Promise.race([
    once(server.stdout, 'data'),
    once(server, 'exit').then(() => {
      throw Error('gateway failed')
    }),
  ])
}
// The sender, with its log kept so the test can wait for the recorded refusal.
async function startSender() {
  worker = spawn(join(root, 'sandbox'), [home, join(root, 'tigerbeetle'), join(__dirname, 'decisions.wasm')], {
    stdio: ['ignore', 'pipe', 'pipe'],
  })
  worker.stderr.on('data', b => {
    log.push(b.toString())
    process.stderr.write(b)
  })
  await new Promise((resolve, reject) => {
    const timer = setTimeout(() => reject(Error('sandbox timeout')), 35000)
    worker.once('exit', () => reject(Error('sandbox stopped')))
    worker.stdout.once('data', line => {
      clearTimeout(timer)
      if (line.toString().includes('sandbox ready')) resolve()
      else reject(Error('unexpected readiness'))
    })
  })
}
async function stopSender() {
  if (worker && worker.exitCode === null && !worker.signalCode) {
    const done = once(worker, 'exit')
    worker.kill('SIGTERM')
    await done
  }
  worker = null
}
// Drain or void the scope's escrow account with the sender stopped.
function fixture(action, leave = '') {
  const r = spawnSync(join(root, 'refusal.test'), ['-test.run', '^TestRefusalFixture$', '-test.v', '-test.count=1'], {
    env: {
      ...process.env,
      LATINUM_REFUSAL_FIXTURE: action,
      LATINUM_REFUSAL_HOME: home,
      LATINUM_REFUSAL_SCOPE: scope,
      LATINUM_REFUSAL_LEAVE: leave,
      LATINUM_TIGERBEETLE: join(root, 'tigerbeetle'),
    },
    encoding: 'utf8',
  })
  assert.equal(r.status, 0, r.stdout + r.stderr)
  assert.match(r.stdout, new RegExp('refusal fixture ' + action + ' done'))
}
async function click(page, button) {
  const [response] = await Promise.all([
    page.waitForResponse(r => r.url().endsWith('/finish')),
    button.click(),
  ])
  assert(response.ok())
  await page.locator('body[aria-busy]').waitFor({ state: 'detached' })
}
const read = (page, path) =>
  page.evaluate(async path => {
    const r = await fetch(path)
    return { status: r.status, body: r.status === 200 ? await r.json() : null }
  }, path)
const queue = async page => (await read(page, '/queue')).body
async function ledgerView(page) {
  for (let i = 0; i < 120; i++) {
    const r = await read(page, '/ledger')
    if (r.status === 200) return r.body
    assert.equal(r.status, 503)
    await new Promise(resolve => setTimeout(resolve, 250))
  }
  throw Error('ledger view never reconciled')
}
// The console's own close path: begin, the passkey ceremony, then finish.
// Returns the status of the last gateway step reached: a refusal may come at
// begin or, after the passkey ceremony, at finish.
async function close(page, item) {
  const steps = []
  const record = r => {
    if (/\/(begin|finish)$/.test(r.url()) && r.request().method() === 'POST') steps.push(r)
  }
  page.on('response', record)
  try {
    await page.evaluate(({ id, seal }) => act({ action: 'close', id, seal }), item)
    await page.locator('body[aria-busy]').waitFor({ state: 'detached' })
  } finally {
    page.off('response', record)
  }
  assert(steps.length > 0, 'no close request reached the gateway')
  const last = steps[steps.length - 1]
  if (last.url().endsWith('/begin')) assert.notEqual(last.status(), 200)
  return last.status()
}
async function run() {
  await startGateway()
  await startSender()
  const invites = JSON.parse(fs.readFileSync(join(home, 'invitations.json')))
  browser = await chromium.launch({ executablePath: process.env.CHROME_BIN })
  const pages = []
  for (const person of people) {
    const p = await browser.newPage({ viewport: { width: 1280, height: 850 } })
    p.setDefaultTimeout(10000)
    p.on('pageerror', e => console.error(e))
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
    await p.locator('#enrol summary').click()
    await p.fill('#token', invites[scope + '/' + person])
    await click(p, p.locator('#register'))
    await click(p, p.locator('#login'))
    await p.locator('.canvas').waitFor()
    pages.push(p)
  }
  const [admin, second, maker, first, last] = pages
  await click(admin, admin.locator('#draft'))
  await admin.getByRole('button', { name: 'Identity provider', exact: true }).click()
  await click(admin, admin.getByRole('button', { name: 'Test connection' }))
  await second.keyboard.press('Escape')
  await second.click('#refresh')
  await second.getByRole('button', { name: 'Identity provider', exact: true }).click()
  await click(second, second.getByRole('button', { name: 'Activate tested mapping' }))
  for (const [i, p] of pages.entries()) {
    await p.reload()
    await p.selectOption('#person', people[i])
    await click(p, p.locator('#login'))
    await p.locator('.canvas').waitFor()
  }
  const funded = await ledgerView(maker)
  assert.equal(funded.history.length, 0)
  // Leave 0.1 EUR in escrow, so the ledger refuses a 60.0001 EUR hold.
  await stopSender()
  fixture('drain', '1000000')
  await startSender()
  const compose = async (key, amount) => {
    await maker.click('#refresh')
    await maker.click('#new')
    await maker.selectOption('#template', 'quick')
    await maker.fill('#key', key)
    await maker.fill('#payee', 'Paperworks')
    await maker.fill('#legs input', amount)
  }
  const pay = async (key, amount, composed = false) => {
    if (!composed) await compose(key, amount)
    await click(maker, maker.locator('#submit'))
    for (const reviewer of [first, last]) {
      // The quorum depends on the amount and the day's charges.
      if ((await queue(reviewer)).items.find(x => x.id === key)?.status === 'released') break
      // Wait until the console holds the current revision before opening the
      // instruction. The ledger view may be unavailable while escrow is drained.
      const revision = (await queue(reviewer)).revision
      assert(Number.isSafeInteger(revision))
      await reviewer.click('[data-nav=Overview]')
      await reviewer.click('#refresh')
      // The console's policy refuses eval, so poll with evaluate.
      for (let i = 0; (await reviewer.evaluate(() => queue?.revision)) !== revision; i++) {
        assert(i < 40, 'console never reached revision ' + revision)
        await new Promise(resolve => setTimeout(resolve, 250))
      }
      await reviewer.click('[data-nav=Approvals]')
      await reviewer.locator('[data-grid=Approvals] .row-link').filter({ hasText: key }).click()
      await click(reviewer, reviewer.locator('#drawer').getByRole('button', { name: 'Approve', exact: true }))
    }
  }
  await pay('invoice-1', '60.0001')
  for (let i = 0; !log.join('').includes('was refused by the ledger'); i++) {
    assert(i < 120, 'the ledger never refused the release')
    await new Promise(resolve => setTimeout(resolve, 250))
  }
  const before = await queue(admin)
  const released = before.items.find(x => x.id === 'invoice-1')
  assert.equal(released.status, 'released')
  assert.equal(released.votes.length, 2)
  // The maker and a reviewer are refused; neither is an administrator.
  for (const p of [maker, first]) {
    assert.notEqual(await close(p, released), 200)
    assert.equal((await queue(p)).items.find(x => x.id === 'invoice-1').status, 'released')
  }
  // An administrator who is not the maker closes it with a passkey.
  assert.equal(await close(admin, released), 200)
  const after = await queue(admin)
  const closed = after.items.find(x => x.id === 'invoice-1')
  assert.equal(closed.status, 'refused')
  // Nothing is deleted: the item, its votes and seal stay, and the charge
  // still counts toward the 24-hour limit.
  assert.equal(after.items.length, before.items.length)
  assert.deepEqual(closed.votes, released.votes)
  assert.equal(closed.seal, released.seal)
  assert.equal(after.spent, before.spent)
  // A second close of the same release is refused.
  assert.notEqual(await close(second, closed), 200)
  await admin.click('#refresh')
  await admin.click('[data-nav=Transfers]')
  await admin.locator('[data-grid=Transfers] .pill').filter({ hasText: 'Refused by the ledger · closed' }).waitFor()
  await admin.locator('[data-grid=Transfers] .row-link').filter({ hasText: 'invoice-1' }).click()
  await admin.locator('#drawer').getByText('Refused by the ledger · closed by an administrator').waitFor()
  await admin.keyboard.press('Escape')
  // Return the drained funds; reconciliation then reports the closed release.
  await stopSender()
  fixture('void')
  await startSender()
  const reconciled = await ledgerView(admin)
  const refusedRow = reconciled.history.find(h => h.operation === 'invoice-1')
  assert.equal(refusedRow.status, 'refused')
  assert.equal(reconciled.received, '0')
  assert.equal(reconciled.available, reconciled.funding)
  const report = await read(admin, '/transfers/invoice-1')
  assert.equal(report.status, 200)
  assert.equal(report.body.status, 'refused')
  // The refused charge still counts toward the 100 EUR daily limit (decision 3),
  // so a second 60.0001 EUR instruction is refused. 30 EUR fits.
  await compose('invoice-2', '60.0001')
  const [limited] = await Promise.all([
    maker.waitForResponse(r => /\/(begin|finish)$/.test(r.url()) && r.request().method() === 'POST' && !r.ok()),
    maker.click('#submit'),
  ])
  assert(!limited.ok())
  await maker.locator('body[aria-busy]').waitFor({ state: 'detached' })
  assert.match(await maker.locator('#feedback').innerText(), /remaining limit/)
  // A later release in the same scope settles exactly once.
  await maker.fill('#legs input', '30')
  await pay('invoice-2', '30', true)
  let settled
  for (let i = 0; i < 120; i++) {
    const view = (await read(maker, '/ledger')).body
    if (view?.history.some(h => h.operation === 'invoice-2' && !h.status)) {
      settled = view
      break
    }
    await new Promise(resolve => setTimeout(resolve, 250))
  }
  assert(settled, 'later release never settled')
  assert.equal(settled.received, '300000000')
  assert.equal(settled.history.filter(h => h.operation === 'invoice-2').length, 1)
  assert.equal(settled.history.find(h => h.operation === 'invoice-1').status, 'refused')
  console.log('Verified refused release closed through the console with passkeys: maker, reviewer and repeat close refused, nothing deleted, later release settled once')
}
run()
  .then(
    () => 0,
    e => {
      console.error(e)
      return 1
    },
  )
  .then(async code => {
    await browser?.close()
    await stopSender()
    if (server && server.exitCode === null) {
      const done = once(server, 'exit')
      server.kill()
      await done
    }
    fs.rmSync(home, { recursive: true, force: true })
    process.exit(code)
  })
