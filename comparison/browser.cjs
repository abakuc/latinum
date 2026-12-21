const connected = process.argv.includes('--connected') ? require('./connected.cjs') : null
// Disposable browser challenge. No real authenticator or account is used.
const { chromium } = require('playwright-core')
const assert = require('node:assert/strict')
const { spawn } = require('node:child_process')
const fs = require('node:fs')
const { tmpdir } = require('node:os')
const { join } = require('node:path')
const { once } = require('node:events')
const { createInterface } = require('node:readline')
const address = 'http://localhost:8791'
const dir = fs.mkdtempSync(join(tmpdir(), 'latinum-test-'))
const scope = t => (connected ? (t === 'north' ? 'north/gbp7' : 'south/usd7') : t + '/gbp')
let server, browser, issuer, desktop
async function start() {
  server = spawn(process.execPath, ['server.mjs', dir, ...(connected ? ['--connected'] : [])], {
    cwd: __dirname,
    env: {
      ...process.env,
      LATINUM_CONFIG: join(
        __dirname,
        connected ? '../config.yml' : '../approval/testdata/original.yml',
      ),
    },
    stdio: ['ignore', 'pipe', 'inherit'],
  })
  const [ready] = await once(server.stdout, 'data')
  assert(ready.toString().includes(address))
  console.log('started', server.pid)
}
async function stop() {
  const ended = once(server, 'exit')
  server.kill('SIGKILL')
  assert.equal((await ended)[1], 'SIGKILL')
  server = null
}
const input = process.argv.includes('--barriers') ? createInterface({ input: process.stdin }) : null
async function barrier(step) {
  if (!input) return
  console.log('observe', step, dir)
  const [reply] = await once(input, 'line')
  assert.equal(reply, 'continue')
}
async function connect(actor, person, draft) {
  issuer.as(person)
  const url = await actor.p.evaluate(async draft => {
    const res = await fetch('/connect', {
      method: 'POST',
      headers: { 'content-type': 'application/json' },
      body: JSON.stringify({ draft }),
    })
    return (await res.json()).url
  }, draft)
  assert(url)
  const result = await actor.p.goto(url)
  assert.equal(result.url(), address + '/')
  assert(result.ok())
}
async function run() {
  if (process.argv.includes('--federated'))
    issuer = await (
      await import('./issuer.test-support.mjs')
    ).startIssuer(dir, [scope('north'), scope('south')])
  await start()
  await connected?.start(dir)
  browser = await chromium.launch({ executablePath: process.env.CHROME_BIN })
  const actors = {}
  if (connected) {
    const landing = await browser.newPage()
    await landing.goto(address)
    await landing.locator('#login').waitFor()
    assert(await landing.evaluate(async () => {
      const faces = await document.fonts.load('15px "Katagami Sans"', "Latinum")
      return faces.length > 0 && getComputedStyle(document.body).fontFamily.includes("Katagami Sans")
    }))
    await connected.accessibility(landing)
    await landing.close()
  }
  const invites = JSON.parse(fs.readFileSync(join(dir, 'invitations.json')))
  for (const tenant of ['north', 'south'])
    for (const person of ['owner', 'deputy', 'alice', 'bob', 'carol']) {
      const launch = process.argv.includes('--desktop') && tenant === 'north' && person === 'bob'
      if (launch) desktop = await require('./window.cjs')(dir)
      const p = launch ? desktop : await browser.newPage({ viewport: { width: 390, height: 840 } })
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
      await p.goto(address)
      const who = { tenant: connected ? scope(tenant) : tenant, person }
      const command = async (body, flags = {}) =>
        p.evaluate(
          async ({ body, flags }) => {
            async function api(path, body) {
              const res = await fetch('/' + path, {
                method: 'POST',
                headers: { 'content-type': 'application/json' },
                body: JSON.stringify(body),
              })
              if (!res.ok) return null
              return res.json()
            }
            const begin = await api('begin', body)
            if (!begin) return null
            const cred = await (body.action === 'register'
              ? SimpleWebAuthnBrowser.startRegistration({ optionsJSON: begin.options })
              : SimpleWebAuthnBrowser.startAuthentication({ optionsJSON: begin.options }))
            const packet = { ticket: begin.ticket, credential: cred }
            if (flags.tamper) packet.action = 'activate'
            const result = await api('finish', packet)
            if (await api('finish', packet)) throw Error('replayed assertion')
            return result
          },
          { body, flags },
        )
      const key = tenant + '/' + person
      const token = invites[who.tenant + '/' + person]
      assert(token)
      assert(await command({ ...who, action: 'register', token }))
      assert.equal(await command({ ...who, action: 'register', token }), null)
      const login = async () => assert(await command({ ...who, action: 'login' }))
      await login()
      actors[key] = { command, login, p }
    }
  const act = (t, name) => actors[t + '/' + name]
  for (const t of ['north', 'south']) {
    const owner = act(t, 'owner'),
      deputy = act(t, 'deputy')
    const setup = {
      action: 'draft',
      provider: 'passkey',
      makers: 'operations',
      reviewers: 'treasury',
    }
    if (issuer) Object.assign(setup, { provider: 'work', makers: 'payments', reviewers: 'finance' })
    assert.equal(await owner.command(setup, { tamper: true }), null)
    const { draft } = await owner.command(setup)
    if (issuer) {
      assert.equal(await owner.command({ action: 'test', draft: draft.id }), null)
      for (const name of ['alice', 'bob', 'carol']) await connect(act(t, name), name, true)
    }
    assert(await owner.command({ action: 'test', draft: draft.id }))
    const activation = { action: 'activate', draft: draft.id }
    assert.equal(await owner.command(activation), null)
    assert(await deputy.command(activation))
    const maker = act(t, 'alice')
    const one = {
      action: 'submit',
      id: 'one',
      amount: connected ? (t === 'north' ? '600000000' : '1') : t === 'north' ? '6000' : '2500',
      payee: 'supplier',
    }
    assert.equal(await maker.command(one), null)
    await maker.login()
    if (issuer) {
      assert.equal(await maker.command(one), null)
      await connect(maker, 'alice', false)
    }
    assert(await maker.command(one))
    if (t === 'north') assert(await maker.command({ ...one, id: 'two' }))
    await maker.p.reload()
    await maker.p.locator('.row-link strong').filter({ hasText: 'supplier' }).first().waitFor()
    assert(await maker.p.evaluate(() => document.body.scrollWidth <= innerWidth))
  }
  await barrier('waiting')
  await stop()
  await start()
  for (const t of ['north', 'south']) {
    for (const person of ['bob', 'carol']) {
      await act(t, person).login()
      if (issuer) await connect(act(t, person), person, false)
    }
    const bob = act(t, 'bob'),
      carol = act(t, 'carol')
    await bob.p.reload()
    await bob.p.locator('.row-link strong').filter({ hasText: 'supplier' }).first().waitFor()
    const list = await bob.p.evaluate(async () => (await fetch('/queue')).json())
    assert.equal(list.notices.length, t === 'north' ? 2 : 1)
    assert.equal(list.scope, scope(t))
    const cmds = list.items.map(({ id, seal }) => ({ id, seal, action: 'approve' }))
    assert(await bob.command({ action: 'read', id: 'one' }))
    assert.equal(await bob.command({ ...cmds[0], seal: 'changed' }), null)
    for (const c of cmds) assert(await bob.command(c))
    if (t === 'north') {
      // Different browser contexts use separate authenticators. Prepare the
      // assertions sequentially on Carol's authenticator, race their completion.
      const results = await carol.p.evaluate(async cmds => {
        const post = (path, body) =>
          fetch('/' + path, {
            method: 'POST',
            headers: { 'content-type': 'application/json' },
            body: JSON.stringify(body),
          })
        const ready = []
        for (const c of cmds) {
          const start = await (await post('begin', c)).json()
          ready.push({
            ticket: start.ticket,
            credential: await SimpleWebAuthnBrowser.startAuthentication({
              optionsJSON: start.options,
            }),
          })
        }
        return Promise.all(ready.map(async x => (await post('finish', x)).ok))
      }, cmds)
      assert.equal(results.filter(Boolean).length, 1)
    }
  }
  await connected?.challenge(dir, act)
  await stop()
  await barrier('released')
  console.log(
    'verified registration, replay rejection, activation, restart, scoped inbox and competing assertions',
  )
}
run()
  .catch(e => {
    console.error(e)
    process.exitCode = 1
  })
  .finally(async () => {
    if (server?.exitCode === null && !server.signalCode) await stop()
    await connected?.stop()
    await desktop?.context().close()
    if (browser) await browser.close()
    issuer?.close()
    input?.close()
    fs.rmSync(dir, { recursive: true, force: true })
    console.log('cleaned', !fs.existsSync(dir))
  })
