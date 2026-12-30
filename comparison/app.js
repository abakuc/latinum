const el = id => document.getElementById(id)
const val = id => el(id).value
let active
function format(w, value) {
  const n = BigInt(value)
  const unit = 10n ** BigInt(w.scale)
  const frac = (n % unit).toString().padStart(w.scale, '0').replace(/0+$/, '').padEnd(2, '0')
  const prefix = w.currency === 'GBP' ? '£' : w.currency + ' '
  return prefix + (n / unit).toLocaleString('en-GB') + '.' + frac
}
const cash = n => format(active, n)
const drawer = el('drawer'),
  content = el('content'),
  actions = el('actions')
let queue,
  snapshot,
  user,
  workspaceApp,
  binding,
  sequence = 0,
  edition = 0,
  dirty = false,
  checks = []
let opener, refreshTimer
function message(text, bad = false) {
  const box = el(drawer.open ? 'feedback' : 'status')
  box.textContent = text
  box.className = bad ? 'error' : ''
}
function add(parent, tag, text) {
  const x = document.createElement(tag)
  x.textContent = text
  parent.append(x)
  return x
}
function button(parent, text, fn) {
  add(parent, 'button', text).onclick = fn
}
async function api(path, data) {
  const headers = binding ? { 'X-Latinum-Context': binding } : {}
  if (data) headers['Content-Type'] = 'application/json'
  const r = await fetch('/' + path, {
    headers,
    method: data ? 'POST' : 'GET',
    body: data ? JSON.stringify(data) : undefined,
  })
  if (!r.ok) throw Error('Denied. Check your sign-in, permissions, mapping and remaining limit.')
  return r.json()
}
function signOut() {
  disconnect()
  sequence++
  clearTimeout(refreshTimer)
  closeDrawer()
  queue = snapshot = workspaceApp = user = binding = active = null
  checks = []

  unmountWithin(el('desk'))
  el('desk').replaceChildren(document.createElement('div'))
  el('desk').firstChild.id = 'mount'
  el('identity').textContent = el('user').textContent = el('status').textContent = ''
  el('pending').replaceChildren()
  el('mapping').textContent = el('live').textContent = ''
  el('provider').value = 'passkey'
  el('makers').value = 'operations'
  el('reviewers').value = 'treasury'
  el('session').hidden = el('desk').hidden = true
  el('entry').hidden = false
  document.body.classList.remove('authenticated')
}
let acting = false
async function act(cmd) {
  if (acting) return
  const issued = binding
  const version = edition
  if (drawer.open) drawer.querySelector('.drawer-body').inert = true
  acting = true
  document.body.setAttribute('aria-busy', 'true')
  let sent = false
  try {
    const x = cmd.programme ? await api('transfers', cmd.programme) : await api('begin', cmd)

    const register = cmd.action === 'register'
    const credential = await (register
      ? SimpleWebAuthnBrowser.startRegistration({ optionsJSON: x.options })
      : SimpleWebAuthnBrowser.startAuthentication({ optionsJSON: x.options }))
    if (binding !== issued || version !== edition)
      throw Error('The session or instruction changed. Review it again.')
    sent = true
    const r = await api('finish', { ticket: x.ticket, credential })
    if (register) {
      el('token').value = ''
      el('enrol').open = false
      el('login').focus()
      return message('Passkey registered. Sign in to continue.')
    }
    if (r.reauthenticate) {
      signOut()
      return message('Configuration changed. Sign in again.')
    }
    closeDrawer()
    message('')
    await refresh()
  } catch (e) {
    message(
      sent && e instanceof TypeError
        ? 'Outcome unknown. Refresh and check the original reference before acting.'
        : e.message,
      true,
    )
  } finally {
    drawer.querySelector('.drawer-body').inert = false
    acting = false
    document.body.removeAttribute('aria-busy')
  }
}
async function connect(draft) {
  try {
    location.assign((await api('connect', { draft })).url)
  } catch (e) {
    message(e.message, true)
  }
}
const displayName = id => active.members.find(m => m.id === id)?.name ?? id
const iso = ms => new Date(ms).toISOString().slice(0, 10)
const stamp = ms => new Date(ms).toISOString().slice(0, 19).replace('T', ' ') + ' UTC'
const postedTime = p => Number(BigInt(p.timestamp) / 1000000n)
const row = (key, cells, day = '', status = '', extra = '') => ({
  key,
  cells,
  day,
  status,
  search: cells.join(' ') + ' ' + key + ' ' + extra,
})
const grid = (name, action, headings, rows, dated = false) => ({
  name,
  action,
  headings,
  rows,
  dated,
})
const describe = x =>
  x.status !== 'refused' && snapshot?.history.some(h => h.operation === x.id && !h.status)
    ? 'Settled'
    : ({
        open: 'Awaiting review',
        released: 'Approved · awaiting confirmation',
        refused: 'Refused by the ledger · closed',
        cancelled: 'Cancelled',
        expired: 'Expired',
        rejected: 'Rejected',
        superseded: 'Superseded',
      }[x.status] ?? x.status)
const signedCash = n => (n < 0n ? '−' + cash(-n) : cash(n))
const accountTotal = a =>
  (BigInt(a.credits) - BigInt(a.debits)) * (a.normal === 'credit' ? 1n : -1n)
function presentation() {
  const s = queue,
    d = snapshot,
    now = Date.now(),
    today = iso(now)
  const items = [...s.items].reverse()
  const transferGrid = (name, items) =>
    grid(
      name,
      'transfer',
      ['Reference', 'Created (UTC)', 'Template', 'Requested by', 'Amount', 'Status'],
      items.map(x =>
        row(
          x.id,
          [
            x.plan?.reference ?? x.id + ' · ' + x.payee,
            stamp(x.created).slice(0, 16),
            x.plan?.template ?? 'Payment',
            displayName(x.maker),
            cash(x.amount),
            describe(x),
          ],
          iso(x.created),
          describe(x),
          JSON.stringify(x.plan?.metadata ?? {}),
        ),
      ),
      true,
    )
  const open = items.filter(x => x.status === 'open')
  const settled = items.filter(x => describe(x) === 'Settled')
  const used =
    cash(s.spent) +
    ' of ' +
    cash(s.limit) +
    (s.active?.alwaysDual
      ? ' used · Two independent reviewers required on every transfer'
      : ' used · Two reviewers from ' + cash(s.limit / 2) + ' cumulative spend')
  const grids = [
    transferGrid('Transfers', items),
    transferGrid('Approvals', open),
    transferGrid(
      'Decisions',
      items.filter(x => x.status !== 'open'),
    ),
    transferGrid('Settled transfers', settled),
    grid(
      'Evidence',
      'evidence',
      ['Reference', 'Date (UTC)', 'Approvals', 'Status'],
      items.map(x =>
        row(
          x.id,
          [
            x.plan?.reference ?? x.id,
            iso(x.created),
            x.votes.length + ' of ' + x.required,
            describe(x),
          ],
          iso(x.created),
          describe(x),
        ),
      ),
      true,
    ),
    grid(
      'Members',
      '',
      ['Name', 'Role'],
      active.members.map(m => row(m.id, [m.name, titles[m.role]])),
    ),
    grid(
      'Policies',
      '',
      ['Control', 'Current rule'],
      [
        row('limit', ['Exposure', cash(s.limit) + ' per rolling day']),
        row('floor', [
          'Review',
          s.active?.alwaysDual
            ? 'Two reviewers on every transfer'
            : 'One independent reviewer below ' + cash(s.limit / 2) + ', two from that threshold',
        ]),
        row('identity', ['Authentication', s.active?.provider ?? 'Inactive']),
        row('release', ['Release', 'Passkey confirmation and exact instruction seal']),
      ],
    ),
    grid(
      'Checks',
      'checkDetail',
      ['Observed (UTC)', 'Revision', 'Result'],
      checks.map(x =>
        row(x.id, [stamp(x.time), String(x.revision), x.status], iso(x.time), x.status),
      ),
      true,
    ),
  ]
  if (d) {
    const accounts = d.accounts.map(a =>
      row(a.address, [
        a.address,
        a.type,
        cash(a.debits),
        cash(a.credits),
        signedCash(accountTotal(a)),
      ]),
    )
    for (const name of ['Accounts', 'Trial balance'])
      grids.push(
        grid(name, 'account', ['Account', 'Type', 'Debits', 'Credits', 'Balance'], accounts),
      )
    grids.push(
      grid(
        'Chart',
        'account',
        ['Address', 'Normal side', 'Type', 'Account ID'],
        [...d.accounts]
          .sort((a, b) => a.address.localeCompare(b.address))
          .map(a => row(a.address, [a.address.split(':').join('  /  '), a.normal, a.type, a.id])),
      ),
    )
    grids.push(
      grid(
        'Reconciliation',
        '',
        ['Check', 'Observation'],
        [
          row('revision', ['Ledger revision', String(d.revision)]),
          row('postings', ['Posted entries', String(d.entries.length)]),
          row('trial', ['Trial balance', cash(d.debits) + ' each side']),
          row('accounts', ['Accounts checked', String(d.accounts.length)]),
          row('delivery', [
            'CDC delivery',
            d.provider
              ? d.provider + ' · ' + Object.keys(d.receipts).length + ' receipts'
              : 'Unavailable in this profile',
          ]),
        ],
      ),
    )
  }
  return {
    grids,
    today,
    week: iso(now - 6 * 86400000),
    month: iso(now - 29 * 86400000),
    start: s.admin ? 'Settings' : user.role === 'reviewer' ? 'Approvals' : 'Overview',
    role: titles[user.role],
    label: active.name + ' / ' + active.currency,
    balance: d ? cash(d.available) : 'Unknown',
    stamp: d ? stamp(d.asOf) : 'No current snapshot',
    observation: d ? 'Reconciled · revision ' + d.revision : 'Ledger status unknown',
    used,
    waiting: open.length,
    settled: settled.length,
    notice: s.notices.filter(n => !n.read).length,
    admin: s.admin,
    enabled: s.enabled,
    maker: user.role === 'maker',
    connected: s.connected,
    ready: !!d,
    trial: d ? 'Debits ' + cash(d.debits) + '  ·  Credits ' + cash(d.credits) : 'Unknown',
    standalone: false,
  }
}
const { mount, unmountWithin } = AbakucUI.islands(
  Elm.Workspace,
  () => binding,
  ([action, key]) => dispatch(action, key),
)
let updates
function disconnect() {
  updates?.close()
  updates = null
}
function observe() {
  if (updates || !window.EventSource) return
  const stream = new EventSource('/updates')
  updates = stream
  stream.addEventListener('expired', () => {
    if (updates === stream) signOut()
  })
  stream.addEventListener('invalidate', () => {
    if (updates === stream && !acting) refresh(true)
  })
  // Re-read after reconnect. The stream has no event history or financial data.
  stream.onerror = () => {
    stream.onopen = () => {
      if (updates === stream && !acting) refresh(true)
    }
  }
}
window.addEventListener('pagehide', disconnect)
function draw() {
  const flags = presentation()
  el('alerts').textContent = 'Inbox · ' + flags.notice
  if (workspaceApp) workspaceApp.ports.receive.send(flags)
  else workspaceApp = mount(el('mount'), flags)
  let panel = el('domain-view')
  if (!snapshot?.domain) {
    panel?.remove()
    return
  }
  if (!panel) {
    panel = add(el('desk'), 'details', '')
    panel.id = 'domain-view'
    add(panel, 'summary', 'Installed domain · Read-only snapshot')
    add(panel, 'pre', '')
  }
  panel.lastChild.textContent = snapshot.domain
}
async function refresh(background = false, record = false) {
  if (background && acting) {
    refreshTimer = setTimeout(() => refresh(true), 1500)
    return
  }
  const token = ++sequence
  clearTimeout(refreshTimer)
  let s, d
  try {
    s = await api('queue')
  } catch {
    if (token === sequence) signOut()
    return
  }
  if (token !== sequence) return
  const w = workspaces.find(w => w.scope === s.scope)
  const context = s.scope + '|' + s.person + '|' + s.generation
  if (!w || (binding && context !== binding)) {
    signOut()
    return
  }
  const first = !queue
  active = w
  user = w.members.find(x => x.id === s.person)
  el('session').hidden = el('desk').hidden = false
  el('entry').hidden = true
  document.body.classList.add('authenticated')
  el('identity').textContent = w.name + ' · ' + w.currency
  el('user').textContent = user.name + ' · ' + titles[user.role]
  if (s.needsLogin) {
    disconnect()
    closeDrawer()
    queue = snapshot = workspaceApp = null
    checks = []
    unmountWithin(el('desk'))
    el('desk').replaceChildren()
    button(el('desk'), 'Sign in with Work', () => connect(false))
    return
  }
  binding = context
  if (s.enabled && s.connected) {
    if (first || record) {
      try {
        if (record) await api('reconciliation', {})
        const history = await api('reconciliation')
        if (token !== sequence) return
        if (history.scope !== s.scope) throw Error()
        checks = history.checks
      } catch {
        if (token === sequence)
          message('Reconciliation history unavailable. Check the current revision.', true)
      }
    }
    try {
      const data = await api('ledger')
      if (
        data.scope === s.scope &&
        data.revision === s.revision &&
        data.scale === w.scale &&
        data.currency === w.currency &&
        data.debits === data.credits &&
        data.evidence
      )
        d = data
    } catch {}
  }
  if (token !== sequence) return
  if (
    !first &&
    drawer.open &&
    (s.revision !== queue.revision ||
      (snapshot?.evidence !== d?.evidence && !(drawer.dataset.pending && !snapshot && d)))
  ) {
    if (!el('admin').hidden && !dirty) {
      queue = s
      admin()
    } else if (
      el('admin').hidden &&
      el('composer').hidden &&
      el('heading').textContent !== 'Simulate transfer'
    ) {
      closeDrawer()
    }
    invalidate()
    if (!el('composer').hidden) {
      el('ledger-change').hidden = false
      el('preview').disabled = true
      el('submit').textContent = 'Check entries'
    } else message('Ledger changed. Check the latest details before acting.', true)
    for (const control of actions.querySelectorAll('[data-decision]')) control.disabled = true
  }
  queue = s
  snapshot = d
  if (!el('ledger-change').hidden) el('review-change').disabled = s.connected && !d
  draw()
  if (s.connected && s.enabled) observe()
  else disconnect()
  if (first && s.admin && !s.enabled) admin()
  refreshTimer = setTimeout(() => refresh(true), s.enabled && s.connected && !d ? 1200 : 12000)
}
function admin() {
  const s = queue,
    workspace = active
  if (!s.admin) return
  openDrawer('Identity provider')
  el('admin').hidden = false
  el('pending').replaceChildren()
  const displayName = id => workspace.members.find(m => m.id === id)?.name ?? id
  const names = role =>
    workspace.members
      .filter(m => m.role === role)
      .map(m => m.name)
      .join(', ')
  if (s.admin) {
    el('settings').open = !s.draft && !s.enabled
    const cfg = s.draft ?? s.active
    el('dual').value = cfg?.alwaysDual ? 'always' : 'rolling'
    el('provider').value = cfg?.provider ?? 'passkey'
    el('makers').value = cfg?.makers ?? 'operations'
    el('reviewers').value = cfg?.reviewers ?? 'treasury'
    el('provider').options[1].disabled = !workspace.work
    el('settings').hidden = !!s.draft && s.draft.by !== s.person
    el('mapping').dataset.team =
      'Payment operators · ' + names('maker') + '   /   Reviewers · ' + names('reviewer')
    preview()
  }
  el('live').textContent = s.enabled
    ? 'Active · ' +
      s.active.provider +
      (s.active.alwaysDual ? ' · Always two reviewers' : ' · Rolling threshold')
    : 'Inactive · no payments available'
  if (s.admin && s.draft) {
    const d = s.draft,
      box = el('pending')
    add(
      box,
      'p',
      d.provider +
        ' · ' +
        d.makers +
        ' → payment operator · ' +
        d.reviewers +
        ' → reviewer · proposed by ' +
        displayName(d.by) +
        (d.alwaysDual ? ' · Always two reviewers' : ' · Rolling threshold'),
    )
    const identity = add(box, 'details', '')
    add(identity, 'summary', 'Connection ID')
    add(identity, 'code', d.id)
    add(
      box,
      'p',
      d.tested
        ? 'Tested. A different administrator must activate this draft within five minutes.'
        : 'Open separate browser profiles for ' +
            names('maker') +
            ', ' +
            names('reviewer') +
            '. Each must sign in within five minutes of the test.' +
            (d.provider === 'work' ? ' Each must also test Work sign-in.' : ''),
    )
    if (d.tested && d.until <= Date.now())
      add(box, 'p', 'Test expired. The original administrator must test this connection again.')
    if (d.by !== s.person && !d.tested)
      add(box, 'p', 'Waiting for the original administrator to test this draft.')
    if (d.by === s.person)
      button(box, 'Test connection', () => act({ action: 'test', draft: d.id }))
    else if (d.tested && d.until > Date.now())
      button(box, 'Activate tested mapping', () => act({ action: 'activate', draft: d.id }))
  }
  if (s.admin && s.enabled)
    button(el('pending'), 'Disable payments', () => act({ action: 'disable' }))
}
function closeDrawer() {
  edition++
  dirty = false
  drawer.close()
  unmountWithin(content)
  content.replaceChildren()
  actions.replaceChildren()
  for (const id of ['key', 'reference', 'original', 'payee']) el(id).value = ''
  for (const id of ['legs', 'tags', 'review']) el(id).replaceChildren()
  for (const id of ['admin', 'composer', 'discard']) el(id).hidden = true
  el('ledger-change').hidden = true
  el('feedback').textContent = ''
  opener?.focus()
  opener = null
}
function dismiss() {
  if (acting) return
  if (!dirty) return closeDrawer()
  el('discard').hidden = false
  el('keep').focus()
}
function openDrawer(title, wide = false) {
  delete drawer.dataset.pending
  if (!drawer.open) opener = document.activeElement
  edition++
  dirty = false
  el('ledger-change').hidden = true
  el('feedback').textContent = ''
  el('discard').hidden = el('composer').hidden = el('admin').hidden = true
  el('heading').textContent = title
  el('context').textContent = active.name + ' / ' + active.currency
  drawer.className = wide ? 'expanded' : ''
  unmountWithin(content)
  content.replaceChildren()
  actions.replaceChildren()
  drawer.showModal()
  drawer.querySelector('.drawer-body').scrollTop = 0
  el('close').focus()
  syncSize()
}
const syncSize = AbakucUI.drawer(drawer, el('expand'), el('full'), el('close'), dismiss)
el('discard-yes').onclick = closeDrawer
el('keep').onclick = () => (el('discard').hidden = true)
drawer.oninput = e => {
  if (e.target.closest('#composer,#admin,[data-edit]')) dirty = true
}
window.addEventListener('beforeunload', e => {
  if (dirty) {
    e.preventDefault()
    e.returnValue = true
  }
})
function action(label, fn, primary = false) {
  const b = add(actions, 'button', label)
  b.onclick = fn
  if (primary) b.className = 'primary ak-action'
  return b
}
function fact(box, label, value) {
  const line = add(box, 'div', '')
  line.className = 'spread fact'
  add(line, 'span', label)
  add(line, 'strong', value)
}
function copy(box, label, value) {
  if (!value) return
  const block = add(box, 'div', '')
  block.className = 'copy'
  add(block, 'code', value)
  button(block, 'Copy ' + label, async () => {
    try {
      await navigator.clipboard.writeText(value)
      message('Copied ' + label)
    } catch {
      message('Select the value to copy it manually.', true)
    }
  })
}
function account(address) {
  const a = snapshot?.accounts.find(x => x.address === address)
  if (!a) return message('Account snapshot unavailable. Refresh to check again.', true)
  openDrawer(address)
  const tabs = add(content, 'div', '')
  tabs.className = 'tabs'
  const body = add(content, 'div', '')
  function tab(name, render) {
    const b = add(tabs, 'button', name)
    b.onclick = () => {
      for (const t of tabs.children) t.setAttribute('aria-pressed', String(t === b))
      unmountWithin(body)
      body.replaceChildren()
      render()
    }
  }
  tab('Details', () => {
    const target = add(body, 'div', 'Loading account…')
    const context = binding
    const { evidence, revision } = snapshot
    const current = AbakucUI.ticket(target, () => binding)
    const valid = () => current() && snapshot?.evidence === evidence && queue?.revision === revision
    const failed = () => {
      if (valid()) target.textContent = 'Account unavailable. Refresh the ledger and try again.'
    }
    htmx
      .ajax('GET', '/fragments/accounts/' + address, {
        source: target,
        target,
        headers: {
          'X-Latinum-Context': context,
          'X-Latinum-Evidence': evidence,
          'X-Latinum-Revision': String(revision),
        },
        handler: (_, { xhr }) => {
          if (!valid()) return
          if (xhr.status === 401 || xhr.status === 403) return signOut()
          if (
            xhr.status !== 200 ||
            xhr.getResponseHeader('X-Latinum-Evidence') !== evidence ||
            xhr.getResponseHeader('Content-Type') !== 'text/html; charset=utf-8'
          )
            return failed()
          htmx.swap(target, xhr.responseText, {
            swapStyle: 'innerHTML',
            swapDelay: 0,
            settleDelay: 0,
          })
          target.querySelector('[data-copy-id]').onclick = async () => {
            if (!valid()) return
            try {
              await navigator.clipboard.writeText(a.id)
              if (valid()) message('Copied account ID')
            } catch {
              if (valid()) message('Select the value to copy it manually.', true)
            }
          }
        },
      })
      .catch(failed)
  })
  tab('Statement', () => {
    let running = 0n
    const rows = snapshot.entries
      .filter(p => p.debit === address || p.credit === address)
      .map(p => {
        const debit = p.debit === address
        running += BigInt(p.amount) * (debit === (a.normal === 'debit') ? 1n : -1n)
        const ms = postedTime(p)
        const ref = p.transferId ?? ''
        const link = queue.items.some(x => x.id === ref) ? ref : ''
        return row(
          link,
          [
            ref || 'Funding',
            stamp(ms).slice(0, 16),
            debit ? p.credit : p.debit,
            debit ? cash(p.amount) : '—',
            debit ? '—' : cash(p.amount),
            signedCash(running),
          ],
          iso(ms),
          '',
          p.settlementId,
        )
      })
      .reverse()
    const statement = grid(
      'Statement',
      'transfer',
      ['Transfer', 'Posted (UTC)', 'Other account', 'Debits', 'Credits', 'Running balance'],
      rows,
      true,
    )
    mount(add(body, 'div', ''), {
      ...presentation(),
      grids: [statement],
      standalone: true,
      start: 'Statement',
    })
  })
  tab('Evidence', () => {
    fact(body, 'Revision', snapshot.revision)
    fact(body, 'Reconciled', stamp(snapshot.asOf))
    copy(body, 'snapshot digest', snapshot.evidence)
  })
  tabs.firstChild.click()
  if (user.role === 'maker' && queue.enabled && a.normal === 'credit')
    action(
      'New transfer →',
      () => compose('payment', '', address === 'escrow' ? 'beneficiary' : address),
      true,
    )
}
function postingList(parent, lines) {
  const table = add(parent, 'table', '')
  const head = add(add(table, 'thead', ''), 'tr', '')
  for (const label of ['Debit', 'Credit', 'Amount']) add(head, 'th', label)
  const body = add(table, 'tbody', '')
  for (const p of lines) {
    const tr = add(body, 'tr', '')
    for (const value of [p.debit, p.credit, cash(p.amount)]) add(tr, 'td', value)
  }
}
function inspect(id, evidence = false) {
  const x = queue.items.find(item => item.id === id)
  if (!x) return message('No visible transfer with this reference.', true)
  const posted = snapshot?.history.find(h => h.operation === id)
  openDrawer(x.plan?.reference ?? id)
  // The first ledger observation at this revision leaves the sealed review unchanged.
  if (x.status === 'open') drawer.dataset.pending = 'true'
  const version = edition
  const cols = add(content, 'div', '')
  cols.className = 'columns'
  const left = add(cols, 'div', ''),
    right = add(cols, 'div', '')
  add(left, 'h2', cash(x.amount))
  fact(left, 'Status', describe(x))
  fact(left, 'Transfer ID', id)
  fact(left, 'Template', x.plan?.template ?? 'Quick payment')
  if (!x.plan) fact(left, 'Payee reference', x.payee)
  if (x.plan?.original)
    button(left, 'Original · ' + x.plan.original, () => inspect(x.plan.original))
  for (const [key, value] of Object.entries(x.plan?.metadata ?? {})) fact(left, key, value)
  add(left, 'h3', 'Approval history')
  const list = add(left, 'ol', '')
  list.className = 'timeline'
  add(list, 'li', 'Requested by ' + displayName(x.maker) + ' · ' + stamp(x.created))
  for (const voter of x.votes) add(list, 'li', 'Approved by ' + displayName(voter))
  if (posted && !posted.status) add(list, 'li', 'Settled · ' + stamp(postedTime(posted)))
  if (x.status === 'refused') add(list, 'li', 'Refused by the ledger · closed by an administrator')
  fact(left, 'Approvals', x.votes.length + ' of ' + x.required)
  if (x.status === 'open') fact(left, 'Review by', stamp(x.expires))
  add(right, 'h3', 'Postings')
  postingList(
    right,
    x.plan?.postings ?? [{ debit: 'escrow', credit: 'beneficiary', amount: x.amount }],
  )
  const records = add(right, 'details', '')
  add(records, 'summary', 'Ledger records')
  for (const p of posted?.postings ?? []) {
    fact(records, p.debit + ' → ' + p.credit, p.amount + ' units')
    copy(records, 'reservation', p.reservationId)
    copy(records, 'settlement', p.settlementId)
    fact(records, 'Ledger / code', p.ledger + ' / ' + p.code)
    fact(records, 'Debit ID', p.debitId)
    fact(records, 'Credit ID', p.creditId)
    fact(records, 'Reservation flags', p.reservationFlags)
    fact(records, 'Settlement flags', p.settlementFlags)
    fact(records, 'Timestamp', p.timestamp)
  }
  if (!posted) add(records, 'p', 'Settlement unconfirmed.')
  const proof = add(right, 'details', '')
  add(proof, 'summary', 'Transfer evidence')
  copy(proof, 'instruction seal', x.seal)
  const result = add(proof, 'div', '')
  proof.ontoggle = async () => {
    if (!proof.open) return
    result.textContent = 'Checking…'
    try {
      const e = await api('transfers/' + id + '/evidence')
      if (
        version !== edition ||
        e.seal !== x.seal ||
        e.transfer.revision !== queue.revision ||
        e.transfer.evidence !== snapshot.evidence
      )
        throw Error()
      result.replaceChildren()
      fact(result, 'Observation', e.observation)
      fact(result, 'Delivery', e.delivery?.provider ?? 'Unavailable')
      copy(result, 'snapshot digest', e.transfer.evidence)
      for (const receipt of e.delivery?.receipts ?? []) {
        copy(result, 'reservation receipt', receipt.reservation)
        copy(result, 'settlement receipt', receipt.settlement)
      }
    } catch {
      result.textContent = 'Evidence unavailable for this revision. Refresh to check again.'
    }
  }
  proof.open = evidence
  if (x.status === 'open' && !queue.admin && !x.votes.includes(user.id)) {
    for (const name of x.maker === user.id
      ? ['cancel']
      : user.role === 'reviewer'
        ? ['reject', 'approve']
        : []) {
      const b = action(
        name === 'cancel' ? 'Cancel transfer' : name === 'reject' ? 'Reject' : 'Approve',
        () => act({ action: name, id, seal: x.seal }),
        name === 'approve',
      )
      b.dataset.decision = name
    }
  }
  if (posted && user.role === 'maker' && x.plan && !x.plan.original) {
    action('Refund', () => compose('refund', id, x.plan.postings[0].credit))
    action('Reverse', () => compose('reversal', id))
  }
}
async function loadChecks() {
  const guard = binding
  try {
    const history = await api('reconciliation')
    if (guard === binding && queue && history.scope === queue.scope) {
      checks = history.checks
      draw()
    }
  } catch {
    if (guard === binding) message('Reconciliation history unavailable.', true)
  }
}
function dispatch(cmd, key) {
  if (!queue || acting) return
  switch (cmd) {
    case 'navigate':
      window.scrollTo(0, 0)
      if (key === 'Reconciliation') loadChecks()
      break
    case 'new':
      compose()
      break
    case 'simulate':
      simulate()
      break
    case 'admin':
      admin()
      break
    case 'chart':
      chart()
      break
    case 'transfer':
      inspect(key)
      break
    case 'evidence':
      inspect(key, true)
      break
    case 'account':
      account(key)
      break
    case 'check':
      refresh(false, true)
      break
    case 'checkDetail': {
      const check = checks.find(x => x.id === key)
      if (!check) return
      openDrawer('Reconciliation check')
      fact(content, 'Observed', stamp(check.time))
      fact(content, 'Revision', check.revision)
      fact(content, 'Status', check.status)
      if (check.digest) {
        fact(content, 'Snapshot', stamp(check.asOf))
        fact(content, 'Accounts', check.accounts)
        fact(content, 'Posted entries', check.entries)
        fact(
          content,
          'CDC receipts',
          check.provider ? check.receipts + ' · ' + check.provider : 'Unavailable',
        )
        fact(content, 'Posted debits', cash(check.amount))
        fact(content, 'Posted credits', cash(check.amount))
        copy(content, 'snapshot digest', check.digest)
      }
      break
    }
    case 'pair': {
      openDrawer('Pair read-only viewer')
      add(
        content,
        'p',
        'Enter this one-use code in your terminal or offline viewer within 30 seconds.',
      )
      const code = add(content, 'output', '')
      code.id = 'code'
      const version = edition
      api('pair', {})
        .then(r => {
          if (edition === version) {
            code.textContent = r.code
            setTimeout(() => (code.textContent = 'Expired'), 30000)
          }
        })
        .catch(() => {
          if (edition === version) message('Pairing unavailable.', true)
        })
      break
    }
    case 'inbox': {
      openDrawer('Inbox')
      if (queue.work) button(content, 'Test Work sign-in for draft', () => connect(true))
      if (!queue.notices.length) add(content, 'p', 'No notifications yet.')
      for (const n of queue.notices) {
        const line = add(content, 'div', '')
        line.className = 'spread'
        button(line, n.id, () => inspect(n.id))
        if (!n.read) button(line, 'Mark read', () => act({ action: 'read', id: n.id }))
        else add(line, 'span', 'Read')
      }
      break
    }
  }
}
function field(parent, label, id, options) {
  const line = add(parent, 'label', label)
  const input = add(line, options ? 'select' : 'input', '')
  if (id) input.id = id
  for (const item of options ?? []) input.add(new Option(item, item))
  return input
}
function chart() {
  if (!queue.admin) return
  openDrawer('Register an account')
  add(
    content,
    'p',
    'Prepare a chart entry for the operator. Add it under accounts in this workspace’s config.yml and restart. No opening balance is assigned.',
  )
  const name = field(content, 'Account address', 'address')
  const kind = field(content, 'Account type', 'kind', [
    'asset',
    'liability',
    'equity',
    'revenue',
    'expense',
  ])
  const result = add(content, 'div', '')
  function show() {
    result.replaceChildren()
    if (
      !/^[a-z][a-z0-9-]{0,23}(:[a-z0-9-]{1,24}){1,4}$/.test(name.value) ||
      name.value.length > 64 ||
      snapshot?.accounts.some(a => a.address === name.value)
    )
      return add(result, 'p', 'Use a new address such as liabilities:customers:rom.')
    copy(result, 'chart entry', JSON.stringify(name.value) + ': ' + kind.value)
  }
  name.oninput = kind.onchange = show
  show()
}
function units(input) {
  const digits = AbakucUI.digits(input, active.scale)
  if (digits === null || input.split('.')[0].length > 3)
    throw Error('Enter an amount with up to ' + active.scale + ' decimal places.')
  const n = BigInt(digits)
  if (n <= 0n || n > BigInt(queue.limit))
    throw Error('Enter a positive amount within the rolling limit.')
  return n.toString()
}
function simulate() {
  openDrawer('Simulate transfer', true)
  const cols = add(content, 'div', '')
  cols.className = 'columns'
  const form = add(cols, 'div', ''),
    out = add(cols, 'div', '')
  add(form, 'h3', queue.admin ? 'Proposed policy' : 'Active policy')
  const dual = queue.admin
    ? field(form, 'Independent review', 'sim-policy', ['Rolling threshold', 'Always two reviewers'])
    : null
  if (dual) {
    dual.selectedIndex = queue.active?.alwaysDual ? 1 : 0
    form.dataset.edit = 'policy'
    if (queue.enabled && !queue.draft)
      action('Save for separate activation', () => {
        const cfg = queue.active
        act({
          action: 'draft',
          provider: cfg.provider,
          makers: cfg.makers,
          reviewers: cfg.reviewers,
          alwaysDual: dual.selectedIndex === 1,
        })
      })
    add(
      form,
      'p',
      'Saving creates a mapping draft. Test it in Settings. A different administrator must activate it. Activation supersedes open transfers.',
    )
  }
  const member = field(
    form,
    'Operator',
    'operator',
    active.members
      .filter(
        m => m.role === 'maker' && (queue.admin || user.role === 'reviewer' || m.id === user.id),
      )
      .map(m => m.id),
  )
  for (const opt of member.options) opt.textContent = displayName(opt.value)
  const amount = field(form, 'Amount · ' + active.currency, 'simulation-amount')
  const destination = field(form, 'Credit account', 'simulation-target', destinations())
  add(out, 'h3', 'Decision')
  const result = add(out, 'p', 'No financial instruction will be submitted.')
  form.oninput = () => {
    edition++
    result.textContent = 'Run again to check these values.'
  }
  action(
    'Run simulation',
    async () => {
      const version = ++edition
      try {
        const response = await api('simulate', {
          operator: member.value,
          amount: units(amount.value),
          credit: destination.value,
          alwaysDual: dual ? dual.selectedIndex === 1 : undefined,
        })
        if (version === edition)
          result.textContent =
            response.required + ' independent approval(s) required. No funds have moved.'
      } catch (e) {
        if (version === edition) result.textContent = e.message
      }
    },
    true,
  )
}
const destinations = () =>
  snapshot?.accounts
    .filter(a => a.normal === 'credit' && a.address !== 'escrow')
    .map(a => a.address) ?? ['beneficiary']
function invalidate() {
  edition++
  if (el('composer').hidden) return
  el('review').textContent =
    'Preview to verify the exact postings and approval requirement. No funds have moved.'
  const confirm = el('confirm')
  if (confirm) {
    confirm.disabled = true
    confirm.onclick = null
  }
}
function addLeg(account) {
  const line = add(el('legs'), 'div', '')
  line.className = 'leg ak-fields'
  const refund = val('template') === 'refund'
  const select = field(line, refund ? 'Debit account' : 'Credit account', '', destinations())
  if (account && destinations().includes(account)) select.value = account
  if (select.options.length > 4 && val('template') !== 'quick') {
    const picker = field(line, 'Find account', '')
    picker.type = 'search'
    picker.placeholder = 'Name or address'
    line.prepend(picker.parentElement)
    picker.oninput = () => AbakucUI.filterOptions(select, picker.value)
  }
  const input = field(line, 'Amount · ' + active.currency, '')
  input.inputMode = 'decimal'
  input.placeholder = '0.00'
  if (val('template') === 'quick') select.disabled = true
  if (el('legs').children.length > 1)
    button(line, 'Remove', () => {
      line.remove()
      invalidate()
      dirty = true
      el('append').disabled = false
    })
  el('append').disabled = el('legs').children.length >= 16
}
function setup(account) {
  invalidate()
  const t = val('template')
  const quick = t === 'quick',
    back = t === 'refund' || t === 'reversal'
  el('legs').replaceChildren()
  el('origin-field').hidden = !back
  el('ref-field').hidden = quick
  el('payee-field').hidden = !quick
  el('metadata').hidden = quick
  el('append').hidden = t !== 'split' && t !== 'refund'
  el('direction').textContent = back
    ? 'Credit escrow from the original posting accounts.'
    : 'Debit account · Escrow'
  if (t !== 'reversal') addLeg(account)
  if (t === 'split') addLeg(destinations().find(a => a !== valOrFirst()))
  el('preview').hidden = quick
  el('submit').hidden = !quick
  el('confirm').hidden = quick
  el('review').hidden = quick
}
function valOrFirst() {
  return el('legs').querySelector('select').value
}
function compose(template = 'payment', original = '', account = 'beneficiary') {
  if (!queue.enabled || user.role !== 'maker') return
  openDrawer('New transfer', template === 'split')
  el('composer').hidden = false
  el('key').value = crypto.randomUUID().replaceAll('-', '')
  el('original').value = original
  el('payee').value = el('reference').value = ''
  el('tags').replaceChildren()
  el('metadata').open = false
  for (const opt of el('template').options)
    opt.disabled = active.scale !== 7 && opt.value !== 'quick'
  el('template').value = active.scale === 7 ? template : 'quick'
  action('Cancel', dismiss)
  action('Preview transfer', previewTransfer).id = 'preview'
  action('Submit for approval →', null, true).id = 'confirm'
  action(
    'Submit with passkey',
    () => {
      try {
        const amount = units(el('legs').querySelector('input').value)
        if (!/^[A-Za-z0-9 -]{1,48}$/.test(val('payee').trim()))
          throw Error('Enter a payee reference using letters, numbers, spaces and hyphens.')
        if (!el('ledger-change').hidden) return
        act({ action: 'submit', id: val('key'), payee: val('payee').trim(), amount })
      } catch (e) {
        message(e.message, true)
      }
    },
    true,
  ).id = 'submit'
  setup(account)
  el('template').focus()
}
el('review-change').onclick = () => {
  if (el('composer').hidden || (queue.connected && !snapshot)) return
  invalidate()
  el('ledger-change').hidden = true
  el('preview').disabled = false
  el('submit').textContent = 'Submit with passkey'
  el('review').hidden = false
  el('review').textContent = 'Ledger revision ' + queue.revision +
    (snapshot ? ' · Available ' + cash(snapshot.available) : '') +
    '. Review your entries before continuing.'
}
el('composer').oninput = invalidate
el('template').onchange = () => setup()
el('append').onclick = () => {
  if (el('legs').children.length < 16) addLeg()
  dirty = true
  invalidate()
}
el('tag').onclick = () => {
  if (el('tags').children.length >= 8) return message('Up to eight fields are available.', true)
  const line = add(el('tags'), 'div', '')
  line.className = 'leg ak-fields'
  field(line, 'Key', '').maxLength = 64
  field(line, 'Value', '').maxLength = 64
  button(line, 'Remove', () => {
    line.remove()
    dirty = true
    invalidate()
  })
  dirty = true
  invalidate()
}
async function previewTransfer() {
  if (!el('ledger-change').hidden) return
  invalidate()
  const version = edition
  message('')
  try {
    const template = val('template')
    const request = { template, reference: val('reference') }
    if (!/^[a-z0-9-]{1,32}$/.test(val('key')))
      throw Error('Use lowercase letters, numbers and hyphens for the transfer ID.')
    if (!request.reference) throw Error('Enter a unique reference.')
    if (['refund', 'reversal'].includes(template)) request.original = val('original')
    if (template !== 'reversal')
      request.postings = Array.from(el('legs').children, line => {
        const account = line.querySelector('select').value,
          amount = units(line.querySelector('input[inputmode=decimal]').value)
        return template === 'refund'
          ? { debit: account, credit: 'escrow', amount }
          : { debit: 'escrow', credit: account, amount }
      })
    const fields = Array.from(el('tags').children, line =>
      Array.from(line.querySelectorAll('input'), x => x.value),
    )
    if (fields.length) {
      request.metadata = Object.fromEntries(fields)
      if (Object.keys(request.metadata).length !== fields.length)
        throw Error('Use distinct metadata keys.')
    }
    const command = { transferId: val('key'), request }
    const p = await api('transfers/preview', command)
    if (version !== edition || p.plan.scope !== queue.scope) return
    const box = el('review')
    drawer.classList.add('expanded')
    syncSize()
    requestAnimationFrame(() => box.scrollIntoView({ block: 'nearest' }))
    box.replaceChildren()
    fact(box, 'Reference', p.plan.reference)
    postingList(box, p.plan.postings)
    fact(box, 'Total', cash(p.plan.amount))
    if (snapshot) {
      add(box, 'h3', 'Estimated balances after settlement')
      for (const account of p.plan.accounts) {
        const current = snapshot.accounts.find(x => x.id === account.id)
        let total = accountTotal(current)
        for (const leg of p.plan.postings) {
          if (leg.credit === account.address) total += BigInt(leg.amount)
          if (leg.debit === account.address) total -= BigInt(leg.amount)
        }
        fact(box, account.address, signedCash(total))
      }
    }
    fact(box, 'Template revision', p.plan.templateRevision)
    fact(box, 'Required approvals', p.required)
    add(box, 'p', presentation().used)
    add(box, 'p', 'No funds have moved.')
    const confirm = el('confirm')
    const ready = () => AbakucUI.canConfirm(!!p.digest, version === edition, p.plan.scope === queue?.scope)
    confirm.disabled = !ready()
    confirm.onclick = () => {
      if (!ready()) return
      invalidate()
      act({ action: 'submit', programme: { ...command, templateRevision: p.plan.templateRevision, previewDigest: p.digest } })
    }
  } catch (e) {
    if (version === edition) message(e.message, true)
  }
}
el('workspace').onclick = () => {
  openDrawer('Switch workspace')
  add(content, 'p', 'Switching signs you out. Authenticate again to access the selected ledger.')
  for (const w of workspaces)
    button(content, w.name + ' · ' + w.currency, async () => {
      await api('logout', {})
      signOut()
      el('tenant').value = w.identity
      selectWorkspace()
      el('person').focus()
    })
}
el('user').onclick = () => {
  openDrawer(user.name)
  fact(content, 'Role', titles[user.role])
  fact(content, 'Workspace', active.name)
  fact(content, 'Currency', active.currency)
  fact(content, 'Precision', active.scale)
  if (queue?.admin) action('Manage access', admin)
}
el('alerts').onclick = () => dispatch('inbox')
el('refresh').onclick = () => refresh()
el('logout').onclick = async () => {
  try {
    await api('logout', {})
  } finally {
    signOut()
    location.reload()
  }
}
for (const action of ['login', 'register'])
  el(action).onclick = () =>
    act({ action, tenant: val('tenant'), person: val('person'), token: val('token') })
el('draft').onclick = () =>
  act({
    action: 'draft',
    provider: val('provider'),
    makers: val('makers'),
    reviewers: val('reviewers'),
    alwaysDual: val('dual') === 'always',
  })
function preview() {
  const groups = val('provider') === 'work' ? ['payments', 'finance'] : ['operations', 'treasury']
  const ok =
    val('provider') === 'work'
      ? val('makers') !== val('reviewers') &&
        ['makers', 'reviewers'].every(k => /^[a-zA-Z0-9._:@-]{1,80}$/.test(val(k)))
      : val('makers') === groups[0] && val('reviewers') === groups[1]
  el('draft').disabled = !ok
  el('mapping').textContent = ok
    ? el('mapping').dataset.team || ''
    : 'No valid pairing under these ledger grants.'
}
el('provider').onchange = () => {
  const groups = val('provider') === 'work' ? ['payments', 'finance'] : ['operations', 'treasury']
  el('makers').value = groups[0]
  el('reviewers').value = groups[1]
  preview()
}
el('makers').oninput = el('reviewers').oninput = preview

const titles = { admin: 'Administrator', maker: 'Payment operator', reviewer: 'Reviewer' }
const descriptions = {
  admin:
    'Configure sign-in. A second administrator must activate it. Administrators cannot send or approve payments.',
  maker: 'Request a payment and track it. You cannot approve your own request.',
  reviewer: 'Check the payee and amount, then approve or reject using your own passkey.',
}
let workspaces = []
function selectMember() {
  const w = workspaces[el('tenant').selectedIndex]
  const m = w.members[el('person').selectedIndex]
  el('token').value = ''
  el('invite').textContent = val('tenant') + '/' + m.id
  el('role').replaceChildren()
  add(el('role'), 'b', titles[m.role])
  add(el('role'), 'span', descriptions[m.role])
  el('login').textContent = 'Sign in as ' + m.name
}
function selectWorkspace() {
  const w = workspaces[el('tenant').selectedIndex]
  el('person').replaceChildren()
  for (const m of w.members) el('person').add(new Option(m.name + ' · ' + titles[m.role], m.id))
  const names = role => w.members.filter(m => m.role === role).map(m => m.name)
  const example = format(w, 60n * 10n ** BigInt(w.scale))
  el('exampleCode').textContent = w.currency
  el('exampleValue').textContent = example
  el('exampleMaker').textContent = names('maker')[0] + ' requests ' + example + ' from escrow.'
  el('exampleReview').textContent =
    names('reviewer').slice(0, 2).join(' and ') + ' each confirm with a passkey.'
  selectMember()
}
el('tenant').onchange = selectWorkspace
el('person').onchange = selectMember
async function start() {
  try {
    workspaces = (await api('workspaces')).workspaces
    for (const w of workspaces)
      el('tenant').add(new Option(w.name + ' · ' + w.currency, w.identity))
    selectWorkspace()
    await refresh()
  } catch {
    message('Cannot load the workspace. Check the sandbox and reload.', true)
  }
}
document.addEventListener('click', e => {
  if (e.target.matches('td') && !window.getSelection()?.toString())
    e.target.closest('tr')?.querySelector('.row-link')?.click()
})
start()
