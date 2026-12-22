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
    registrar: true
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
let server, browser, desktop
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
    if (person === 'sam' && process.env.LATINUM_TEST_DESKTOP)
      desktop = await require('./window.cjs')(home)
    const p =
      person === 'sam' && desktop
        ? desktop
        : await browser.newPage({ viewport: { width: 1280, height: 850 } })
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
    if (p !== desktop) await p.goto('http://localhost:8791')
    await p.selectOption('#person', person)
    if (person === 'sam') assert.equal(await p.locator('#role b').innerText(), 'Payment operator')
    assert.equal(await p.locator('#tenant option').count(), 1)
    assert.equal(await p.locator('#person option').count(), people.length)
    await p.locator('#enrol summary').click()
    await p.fill('#token', invites['south/eur7/' + person])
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
    assert.equal(await p.locator('#new').isVisible(), p === maker)
    assert.equal(await p.locator('[data-nav=Settings]').isVisible(), i < 2)
  }
  const register = (p, path, data) => p.evaluate(async ({ path, data }) => {
    const a = await (await fetch('/queue')).json()
    const r = await fetch(path, {
      method: 'POST',
      headers: {
        'Content-Type': 'application/json',
        'X-Latinum-Context': [a.scope, a.person, a.generation].join('|'),
      },
      body: JSON.stringify(data),
    })
    return { status: r.status, body: await r.json() }
  }, { path, data })
  let registration
  const create = { requestId: 'new-book', currency: 'JPY' }
  if (process.env.PROFILE_EVIDENCE) {
    assert.equal((await register(maker, '/ledgers', create)).status, 403)
    assert.equal((await register(admin, '/ledgers', { ...create, balance: '1' })).status, 400)
    const book = await register(admin, '/ledgers', create)
    assert.equal(book.status, 200)
    assert.equal(book.body.scope, 'south/jpy7')
    assert.equal(book.body.scale, 7)
    assert.equal((await register(admin, '/ledgers', { ...create, currency: 'CAD' })).status, 409)
    const entry = { ...create, ledger: String(book.body.ledger), address: 'asset:cash', type: 'asset' }
    const account = await register(admin, '/accounts', entry)
    assert.equal(account.status, 200)
    assert.equal(account.body.account.normal, 'debit')
    assert.deepEqual(await register(second, '/accounts', entry), account)
    assert.equal((await register(admin, '/accounts', { ...entry, type: 'expense' })).status, 409)
    assert.equal((await register(admin, '/accounts', { ...entry, ledger: '101' })).status, 400)
    const race = await Promise.all(['one', 'two'].map(requestId =>
      register(admin, '/accounts', { ...entry, requestId, address: 'asset:other' })))
    assert.deepEqual(race.map(r => r.status).sort(), [200, 409])
    registration = { book, account, entry, race }
  }
  const simulate = async (p, alwaysDual) =>
    p.evaluate(async alwaysDual => {
      const r = await fetch('/simulate', {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ operator: 'sam', credit: 'beneficiary', amount: '1', alwaysDual }),
      })
      return { status: r.status, ...(await r.json()) }
    }, alwaysDual)
  assert.equal((await simulate(admin, true)).required, 2)
  assert.equal((await simulate(admin, false)).required, 1)
  assert.equal((await simulate(maker, true)).status, 403)
  assert.equal(
    await maker.evaluate(
      async () =>
        (await fetch('/queue', { headers: { 'X-Latinum-Context': 'south/eur7|dana|1' } })).status,
    ),
    403,
  )
  await maker.click('#new')
  await maker.selectOption('#template', 'quick')
  await maker.fill('#key', 'invoice-1042')
  await maker.fill('#payee', 'Paperworks')
  // Delay a read without changing ledger data, then present an older local
  // revision. Both refreshes must preserve the amount error. No POST is allowed.
  const attempted = []
  const record = r => {
    if (r.method() === 'POST' && /\/(begin|finish|transfers)$/.test(r.url())) attempted.push(r.url())
  }
  maker.on('request', record)
  await maker.fill('#legs input', '0')
  await maker.click('#submit')
  await maker.evaluate(async () => {
    const original = window.fetch
    let release
    const wait = new Promise(resolve => { release = resolve })
    window.fetch = async (...args) => {
      const response = await original(...args)
      if (response.url.endsWith('/queue')) await wait
      return response
    }
    try {
      const pending = refresh(true)
      document.querySelector('#submit').click()
      release()
      await pending
    } finally {
      window.fetch = original
    }
  })
  assert.match(await maker.locator('#feedback').innerText(), /Enter/)
  await maker.evaluate(async () => {
    queue = { ...queue, revision: -1 }
    await refresh(true)
  })
  assert.match(await maker.locator('#feedback').innerText(), /Enter/)
  assert.match(await maker.locator('#ledger-change').innerText(), /Ledger changed/)
  assert.equal(await maker.locator('#ledger-change').isVisible(), true)
  assert.equal(await maker.locator('#confirm').isDisabled(), true)
  await maker.fill('#legs input', '1')
  await maker.click('#submit')
  assert.deepEqual(attempted, [])
  maker.off('request', record)
  await maker.click('#review-change')
  assert.equal(await maker.locator('#ledger-change').isVisible(), false)
  console.log('Composer kept invalid amount and revision warning without financial calls')
  for (const invalid of ['0.00000001', '1.00000000', '1e1', '0', '-1', '100.0000001']) {
    await maker.fill('#legs input', invalid)
    await maker.click('#submit')
    assert.match(await maker.locator('#feedback').innerText(), /Enter/)
  }
  await first.evaluate(async () => {
    const source = new EventSource('/updates')
    window.invalidation = new Promise(resolve => {
      const timer = setTimeout(() => {
        source.close()
        resolve('timeout')
      }, 10000)
      source.addEventListener('invalidate', e => {
        clearTimeout(timer)
        source.close()
        resolve(e.data)
      })
    })
    await new Promise((resolve, reject) => {
      source.onopen = resolve
      source.onerror = () => reject(Error('update stream unavailable'))
    })
  })
  await maker.fill('#legs input', '60.0001')
  await click(maker, maker.locator('#submit'))
  await maker
    .locator('[data-grid=Transfers] tbody')
    .getByText('EUR 60.0001', { exact: true })
    .waitFor()
  assert.match(await maker.locator('[data-grid=Transfers]').innerText(), /EUR 60.0001/)
  assert.equal(await first.evaluate(() => window.invalidation), '{}')
  // The other decision invalidates this reviewer's old drawer. Wait for the
  // exact revision on screen before inspecting the next instruction.
  const openReview = async (reviewer, reference) => {
    const revision = await reviewer.evaluate(async () => (await (await fetch('/queue')).json()).revision)
    assert(Number.isSafeInteger(revision))
    await reviewer.click('[data-nav=Overview]')
    await reviewer.click('#refresh')
    await reviewer.locator('.stamp').filter({ hasText: new RegExp('^Reconciled · revision ' + revision + ' ') }).waitFor()
    await reviewer.click('[data-nav=Approvals]')
    await reviewer.locator('[data-grid=Approvals] .row-link').filter({ hasText: reference }).click()
  }
  for (const reviewer of [first, last]) {
    await openReview(reviewer, 'invoice-1042')
    await click(reviewer, reviewer.getByRole('button', { name: 'Approve', exact: true }))
  }
  await maker.click('#refresh')
  await maker.locator('[data-grid=Transfers] .pill').filter({ hasText: 'Settled' }).waitFor()
  assert.match(
    await maker.locator('[data-grid=Transfers]').innerText(),
    /EUR 60.0001[\s\S]*Settled/,
  )
  const snapshot = await maker.evaluate(async () => (await fetch('/ledger')).json())
  assert.equal(snapshot.scale, 7)
  assert.equal(snapshot.currency, 'EUR')
  assert.equal(snapshot.history[0].amount, '600001000')
  assert.equal(snapshot.funding, '100000000000')
  assert.equal(BigInt(snapshot.received) + BigInt(snapshot.available), BigInt(snapshot.funding))
  await ledger.accessibility(maker)
  if (process.env.LATINUM_SHOTS)
    await maker.screenshot({ path: join(process.env.LATINUM_SHOTS, 'overview.png') })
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
    for (const templateRevision of [0, 2, null, '1']) {
      assert.equal((await call('/transfers/preview', { ...command, templateRevision })).status, 403)
    }
    command.templateRevision = 1
    const preview = await call('/transfers/preview', command)
    assert.equal(preview.status, 200, JSON.stringify(preview))
    assert.equal(preview.body.plan.templateRevision, 1)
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
    assert.equal(await submit({ ...command, templateRevision: 2 }), 403)
    assert.equal(await submit({ ...command, request: { ...request, reference: 'changed' } }), 403)
    if (transferId === 'purchase') {
      await maker.click('#new')
      await maker.selectOption('#template', 'split')
      await maker.fill('#key', transferId)
      await maker.fill('#reference', request.reference)
      await maker.locator('#legs input').nth(0).fill('9.80')
      await maker.locator('#legs input').nth(1).fill('0.20')
      await maker.click('#metadata summary')
      await maker.click('#tag')
      await maker.locator('#tags input').nth(0).fill('channel')
      await maker.locator('#tags input').nth(1).fill('shop')
      await maker.click('#metadata summary')
      await maker.click('#expand')
      await maker.click('#full')
      await maker.click('#full')
      await maker.click('#expand')
      await maker.click('#preview')
      await maker.locator('#confirm:enabled').waitFor()
      await ledger.accessibility(maker)
      if (process.env.LATINUM_SHOTS)
        await maker.screenshot({ path: join(process.env.LATINUM_SHOTS, 'split.png') })
      await click(maker, maker.locator('#confirm'))
    } else if (transferId === 'refund-1') {
      await maker.click('#refresh')
      await maker.click('#new')
      await maker.selectOption('#template', 'refund')
      await maker.fill('#key', transferId)
      await maker.fill('#reference', request.reference)
      await maker.fill('#original', request.original)
      await maker.fill('#legs input', '0.0001')
      await maker.click('#preview')
      await maker.locator('#confirm:enabled').waitFor()
      assert.match(await maker.innerText('#review'), /beneficiary\s+escrow\s+EUR 0.0001/)
      await maker.fill('#legs input', '1')
      assert(await maker.isDisabled('#confirm'))
      await maker.fill('#legs input', '0.0001')
      await maker.click('#preview')
      await click(maker, maker.locator('#confirm'))
    } else assert.equal(await submit(command), 200)
    assert.equal(await submit(command), 200)
    for (const reviewer of [first, last]) {
      await openReview(reviewer, request.reference)
      const row = reviewer.locator('#drawer')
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
          registration,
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
  await maker.click('#refresh')
  await maker
    .locator('[data-grid=Transfers] tbody tr')
    .filter({ hasText: 'R3' })
    .filter({ hasText: 'Settled' })
    .waitFor()
  assert.equal(report.accounts.find(a => a.address === 'escrow').debitsPending, '0')
  assert.equal(reversed.postings[0].ledger, 202)
  assert.equal(reversed.postings[0].code, 3)
  const escrow = maker.locator('[data-grid=Accounts] .row-link').filter({ hasText: 'escrow' })
  const details = maker.locator('#drawer').getByText('Account details', { exact: true })
  await escrow.click()
  await details.waitFor()
  await maker.getByRole('button', { name: 'Copy account ID' }).waitFor()
  assert.deepEqual(
    await maker.evaluate(async () => {
      const q = await (await fetch('/queue')).json()
      const headers = {
        'HX-Request': 'true',
        'X-Latinum-Context': [q.scope, q.person, q.generation].join('|'),
        'X-Latinum-Revision': String(q.revision),
        'X-Latinum-Evidence': 'stale',
      }
      const path = '/fragments/accounts/escrow'
      return [(await fetch(path)).status, (await fetch(path, { headers })).status]
    }),
    [403, 409],
  )
  await maker.keyboard.press('Escape')
  // Hold a real account response until its tab has been replaced.
  let release, intercepted
  const ready = new Promise(resolve => {
    intercepted = resolve
  })
  const gate = new Promise(resolve => {
    release = resolve
  })
  await maker.route(
    '**/fragments/accounts/escrow',
    async route => {
      const response = await route.fetch()
      intercepted()
      await gate
      await route.fulfill({ response })
    },
    { times: 1 },
  )
  await escrow.click()
  await ready
  await maker.getByRole('button', { name: 'Statement', exact: true }).click()
  const finished = maker.waitForResponse(r => r.url().endsWith('/fragments/accounts/escrow'))
  release()
  await (await finished).finished()
  await maker.locator('[data-grid=Statement]').waitFor()
  assert.equal(await details.count(), 0)
  async function checkIslands(count) {
    assert.deepEqual(
      await maker.evaluate(() => {
        const broker = window.GoHTMXElmBroker
        broker.mountAll(document)
        broker.mountAll(document)
        return [
          broker.apps.size,
          document.querySelectorAll('.elm-island').length,
          document.querySelectorAll('.elm-island[data-props]').length,
          [...broker.apps.values()].every(x => x.node.isConnected),
          Object.keys(broker.state).length,
          broker.lastSSE.size,
        ]
      }),
      [count, count, 0, true, 0, 0],
    )
  }
  for (let i = 0; i < 3; i++) {
    await checkIslands(2)
    await maker.getByRole('button', { name: 'Details', exact: true }).click()
    await checkIslands(1)
    await maker.getByRole('button', { name: 'Statement', exact: true }).click()
  }
  await checkIslands(2)
  await maker.click('#expand')
  const grid = maker.locator('[data-grid=Statement]')
  const next = grid.getByRole('button', { name: 'Next' })
  const prev = grid.getByRole('button', { name: 'Prev' })
  const observations = []
  const rows = grid.locator('tbody tr')
  async function observePage(action, page, count) {
    try {
      await grid.getByText('Page ' + page + ' of 2', { exact: true }).waitFor()
    } finally {
      const observation = await maker.evaluate(() => {
        const host = document.querySelector('[data-grid=Statement]')
        const paging = host?.querySelector('.paging')
        return {
          expanded: document.querySelector('#drawer.expanded[open]') !== null,
          page: paging?.querySelector('span:not([aria-live])')?.textContent ?? null,
          rows: host?.querySelectorAll('tbody tr').length ?? null,
          disabled: Array.from(paging?.querySelectorAll('button') ?? [], b => b.disabled),
        }
      })
      observations.push({ action, ...observation })
      if (process.env.PROFILE_EVIDENCE)
        fs.writeFileSync(process.env.PROFILE_EVIDENCE + '.pages.json', JSON.stringify(observations))
    }
    assert.equal(await rows.count(), count)
    assert.equal(await prev.isDisabled(), page === 1)
    assert.equal(await next.isDisabled(), page === 2)
    return rows.allTextContents()
  }
  // The pager moves with the drawer. Wait for the real CSS transition,
  // including the case where reduced motion suppresses it altogether.
  await maker.locator('#drawer.expanded[open]').evaluate(async dialog => {
    await Promise.all(dialog.getAnimations().map(animation => animation.finished))
  })
  const firstPage = await observePage('expanded', 1, 5)
  await next.click()
  const secondPage = await observePage('pointer-next', 2, 2)
  await prev.press('Enter')
  assert.deepEqual(await observePage('keyboard-prev', 1, 5), firstPage)
  await next.press('Space')
  assert.deepEqual(await observePage('keyboard-next', 2, 2), secondPage)
  await grid.getByRole('searchbox').fill('purchase')
  await grid.getByText('2 records').waitFor()
  await grid.getByRole('button', { name: 'Clear' }).click()
  await grid.getByText('7 records').waitFor()
  const day = new Date(Number(BigInt(reversed.postings[0].timestamp) / 1000000n))
    .toISOString()
    .slice(0, 10)
  await grid.getByLabel('From (UTC)').fill('2100-01-01')
  await grid.getByLabel('Through (UTC)').fill(day)
  await grid.getByRole('alert').waitFor()
  assert.equal(await grid.locator('tbody tr').count(), 0)
  await grid.getByLabel('From (UTC)').fill(day)
  await grid.getByText('correction', { exact: true }).first().waitFor()
  await grid.getByLabel('Date range').selectOption({ label: 'Last 7 days' })
  await grid.getByLabel('Rows').selectOption('10')
  await grid.locator('tbody tr').nth(6).waitFor()
  await grid.getByText('Page 1 of 1').waitFor()
  assert.deepEqual(await rows.allTextContents(), firstPage.concat(secondPage))
  assert.equal(await grid.locator('tbody tr').count(), 7)
  await ledger.accessibility(maker)
  if (process.env.LATINUM_SHOTS)
    await maker.screenshot({ path: join(process.env.LATINUM_SHOTS, 'statement.png') })
  await maker.keyboard.press('Escape')
  await checkIslands(1)
  await maker.click('[data-nav=Policies]')
  await maker.getByRole('button', { name: 'Simulate transfer' }).click()
  await maker.fill('#simulation-amount', '1')
  await maker.getByRole('button', { name: 'Run simulation' }).click()
  await maker.getByText(/2 independent approval/).waitFor()
  await maker.keyboard.press('Escape')
  assert.equal(
    (await call('/simulate', { operator: 'dana', amount: '1', credit: 'beneficiary' })).status,
    403,
  )
  assert.equal((await call('/queue')).body.revision, report.revision)
  await maker.click('[data-nav=Reconciliation]')
  await maker.getByRole('button', { name: 'Check ledger' }).click()
  await maker.locator('[data-grid=Checks] tbody').getByText('Reconciled').waitFor()
  assert.equal((await call('/reconciliation')).body.checks[0].digest, report.evidence)
  await maker.click('#new')
  await maker.fill('#reference', 'preserved')
  await maker.keyboard.press('Escape')
  await maker.click('#keep')
  assert.equal(await maker.inputValue('#reference'), 'preserved')
  await maker.keyboard.press('Escape')
  await maker.click('#discard-yes')
  assert.equal((await call('/ledger')).body.available, snapshot.available)
  await ledger.stop()
  await barrier('closed')
  await ledger.start(home)
  if (registration) {
    assert.deepEqual(await register(admin, '/accounts', registration.entry), registration.account)
  }
  for (let i = 0; i < 40; i++) {
    if ((await call('/trial-balance')).status === 200) break
    await new Promise(resolve => setTimeout(resolve, 250))
  }
  assert.equal((await call('/trial-balance')).body.evidence, report.evidence)
  await maker.click('#workspace')
  await maker.locator('#drawer').getByRole('button', { name: 'Studio · EUR' }).click()
  await maker.locator('#person').waitFor()
  await checkIslands(0)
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
    await desktop?.context().close()
    await browser?.close()
    await ledger.stop()
    await stop()
    fs.rmSync(home, { recursive: true, force: true })
  })
