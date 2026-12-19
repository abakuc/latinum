const el = id => document.getElementById(id)
const val = id => el(id).value
let active
function format(w, value) {
  const n = BigInt(value)
  const unit = 10n ** BigInt(w.scale)
  const frac = (n % unit).toString().padStart(w.scale, '0').replace(/0+$/, '').padEnd(2, '0')
  const prefix = w.currency === 'GBP' ? '£' : w.currency + ' '
  return prefix + n / unit + '.' + frac
}
const cash = n => format(active, n)
const message = (text, bad = false) => {
  el('status').textContent = text
  el('status').className = bad ? 'error' : ''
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
  const r = await fetch(
    '/' + path,
    data
      ? {
          method: 'POST',
          headers: { 'content-type': 'application/json' },
          body: JSON.stringify(data),
        }
      : {},
  )
  if (!r.ok) throw Error('Denied. Check your sign-in, permissions, mapping and remaining limit.')
  return r.json()
}
function signOut() {
  sequence++
  for (const id of ['plan-id', 'reference', 'original', 'units', 'extra']) el(id).value = ''
  el('programme').open = false
  clearLedger()
  for (const id of ['items', 'pending', 'notices']) el(id).replaceChildren()
  el('identity').textContent = ''
  for (const id of ['key', 'payee', 'amount', 'filter']) el(id).value = ''
  el('desk').hidden = true
  el('entry').hidden = false
}
let acting = false
async function act(cmd) {
  if (acting) return
  acting = true
  document.body.setAttribute('aria-busy', 'true')
  let sent = false
  try {
    const x = cmd.programme ? await api('transfers', cmd.programme) : await api('begin', cmd)

    const register = cmd.action === 'register'
    const credential = await (register
      ? SimpleWebAuthnBrowser.startRegistration({ optionsJSON: x.options })
      : SimpleWebAuthnBrowser.startAuthentication({ optionsJSON: x.options }))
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
    await refresh()
    if (cmd.action === 'submit') {
      for (const id of ['key', 'payee', 'amount']) el(id).value = ''
    }
    message('')
  } catch (e) {
    message(
      sent && e instanceof TypeError
        ? 'Outcome unknown. Refresh and check the original reference before acting.'
        : e.message,
      true,
    )
  } finally {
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
let sequence = 0
function clearLedger() {
  invalidate()
  el('programme').hidden = true
  for (const id of ['trial', 'target', 'second']) el(id).replaceChildren()
  for (const id of ['accounts', 'history', 'result', 'code']) el(id).replaceChildren()
  el('postings').hidden = true
  el('balances').hidden = true
  el('proof').hidden = true
  el('digest').textContent = ''
  el('funding').textContent = ''
  el('pair').disabled = true
}
async function showLedger(s, request, retries = 6) {
  if (request !== sequence) return
  el('balances').hidden = false
  el('result').textContent = 'Checking ledger…'
  let data
  try {
    data = await api('ledger')
  } catch {}
  if (request !== sequence) return
  if (
    !data ||
    data.scope !== s.scope ||
    data.scale !== active.scale ||
    data.currency !== active.currency ||
    data.revision !== s.revision
  ) {
    if (!data && retries > 0) {
      el('result').textContent = 'Waiting for ledger confirmation. No payment will be resubmitted.'
      setTimeout(() => showLedger(s, request, retries - 1), 600)
      return
    }
    el('result').textContent =
      'Outcome unknown. Reconciliation incomplete. Refresh to look up the original references.'
    return
  }
  el('result').textContent = 'Reconciled · ' + new Date(data.asOf).toLocaleString('en-GB')
  el('funding').textContent = 'Funding debit → Escrow credit · ' + cash(data.funding)
  el('digest').textContent = data.evidence + ' · Funding transfer ' + data.fundingId
  el('proof').hidden = false
  for (const [label, value] of [
    ['Escrow', data.available],
    ['Beneficiary', data.received],
  ])
    add(el('accounts'), 'p', label + ' · ' + cash(value))
  el('filter').oninput()
  el('programme').hidden = data.scale !== 7
  add(el('trial'), 'p', 'Debits ' + cash(data.debits) + ' · Credits ' + cash(data.credits))
  for (const account of data.accounts) {
    if (account.normal === 'credit' && account.address !== 'escrow') {
      for (const id of ['target', 'second'])
        el(id).add(new Option(account.address, account.address))
    }
    const details = add(el('trial'), 'details', '')
    add(
      details,
      'summary',
      account.address + ' · Dr ' + cash(account.debits) + ' · Cr ' + cash(account.credits),
    )
    for (const p of data.entries)
      if ([p.debit, p.credit].includes(account.address))
        add(
          details,
          'p',
          (p.transferId ?? 'Funding') + ' · ' + p.debit + ' → ' + p.credit + ' · ' + cash(p.amount),
        )
  }
  el('postings').hidden = !data.history.length
  for (const row of data.history) {
    const label = document.getElementById('state-' + row.operation)
    if (label) {
      label.textContent = 'Settled'
      label.className = 'settled'
    }
    const box = add(
      el('history'),
      'article',
      row.operation + ' · ' + row.payee + ' · ' + cash(row.amount) + ' · settled',
    )
    const proof = add(box, 'details', '')
    add(proof, 'summary', 'Transfer evidence')
    const result = add(proof, 'p', '')
    proof.ontoggle = async () => {
      if (!proof.open) return
      try {
        const e = await api('transfers/' + row.operation + '/evidence')
        if (request !== sequence || e.transfer.evidence !== data.evidence) throw Error()
        result.textContent =
          'Approved by ' +
          e.approvals.join(', ') +
          ' · ' +
          (e.delivery
            ? e.delivery.provider + ' receipts ' + e.delivery.receipts.length
            : 'Local only') +
          ' · Observation ' +
          e.observation +
          ' · Seal ' +
          e.seal
      } catch {
        result.textContent = 'Evidence unavailable for this revision. Refresh to check again.'
      }
    }
    for (const p of row.postings) {
      add(box, 'p', p.debit + ' → ' + p.credit + ' · ' + cash(p.amount))
      add(box, 'p', 'Reservation ' + p.reservationId)
      add(box, 'p', 'Settlement ' + p.settlementId)
    }
  }
  el('pair').disabled = false
}
el('filter').oninput = () => {
  for (const item of el('accounts').children)
    item.hidden = !item.textContent.toLowerCase().includes(val('filter').toLowerCase())
}
el('pair').onclick = async () => {
  const current = sequence
  try {
    const { code } = await api('pair', {})
    if (current !== sequence) return
    el('code').textContent = code
    setTimeout(() => {
      if (el('code').textContent === code) el('code').textContent = ''
    }, 30000)
  } catch {
    signOut()
  }
}
async function refresh() {
  const request = ++sequence
  clearLedger()
  let s
  try {
    s = await api('queue')
    if (request !== sequence) return
  } catch {
    if (request === sequence) signOut()
    return
  }
  const workspace = workspaces.find(w => w.scope === s.scope)
  active = workspace
  el('currency').textContent = workspace.currency
  el('meter').max = s.limit
  el('threshold').textContent =
    'Two reviewers from ' + cash(s.limit / 2) + ' of cumulative spend. One below.'
  const user = workspace?.members.find(m => m.id === s.person)
  el('entry').hidden = true
  el('desk').hidden = false
  for (const id of ['items', 'pending', 'notices']) el(id).replaceChildren()
  el('admin').hidden = !s.admin
  el('payment').hidden = user?.role !== 'maker' || !s.enabled
  el('identity').textContent = s.needsLogin
    ? 'Federated sign-in required'
    : workspace.name + ' · ' + workspace.currency + ' · ' + user.name + ' · ' + titles[user.role]
  el('guide').textContent = ''
  el('queue').hidden = el('budget').hidden = !s.enabled
  el('inbox').hidden = !(s.work || s.needsLogin || s.notices?.length)
  el('title').textContent = s.admin
    ? 'Administration'
    : user?.role === 'reviewer'
      ? 'Payment review'
      : 'Payments'
  el('limit').textContent = ''
  el('meter').value = 0
  if (s.work) button(el('notices'), 'Test Work sign-in for draft', () => connect(true))
  if (s.needsLogin) {
    el('guide').textContent = 'Complete your organisation sign-in to open this ledger.'
    button(el('notices'), 'Sign in with Work', () => connect(false))
    return
  }
  const displayName = id => workspace.members.find(m => m.id === id)?.name ?? id
  const names = role =>
    workspace.members
      .filter(m => m.role === role)
      .map(m => m.name)
      .join(', ')
  el('guide').textContent = s.enabled
    ? {
        maker:
          'Enter a payment below. An independent reviewer must approve it before the ledger moves funds.',
        reviewer:
          'Check each transfer ID, payee and amount. Confirm your decision with your own passkey.',
        admin:
          'You manage sign-in and access. Only payment operators can request payments and only reviewers can approve them.',
      }[user.role]
    : s.admin
      ? 'Activate your team before the first payment. One administrator saves and tests the connection. A different administrator activates it.'
      : 'Payments are paused. Stay signed in while an administrator tests the connection. Sign in again after activation.'
  if (s.admin) {
    el('settings').open = !s.draft && !s.enabled
    el('provider').options[1].disabled = !workspace.work
    el('settings').hidden = !!s.draft && s.draft.by !== s.person
    el('preview').dataset.team =
      'Payment operators · ' + names('maker') + '   /   Reviewers · ' + names('reviewer')
    preview()
  }
  el('live').textContent = s.enabled
    ? 'Active · ' + s.active.provider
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
        displayName(d.by),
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
  el('limit').textContent = cash(s.spent) + ' used of ' + cash(s.limit) + ' in the last 24 hours'
  el('meter').value = s.spent
  for (const n of s.notices) {
    const row = add(el('notices'), 'article', n.id + (n.read ? ' · read' : ' · new'))
    if (!n.read) button(row, 'Mark read', () => act({ action: 'read', id: n.id }))
  }
  for (const x of s.items) {
    const row = add(el('items'), 'article', '')
    const line = add(row, 'div', '')
    line.className = 'line'
    add(line, 'strong', x.id + ' · ' + x.payee)
    add(line, 'strong', cash(x.amount)).className = 'number'
    const facts = add(row, 'p', '')
    const state = add(
      facts,
      'b',
      { open: 'Awaiting review', released: 'Approved · awaiting ledger confirmation' }[x.status] ??
        x.status,
    )
    state.id = 'state-' + x.id
    facts.append(
      ' · ' +
        x.votes.length +
        ' of ' +
        x.required +
        ' approvals · Requested by ' +
        displayName(x.maker),
    )
    if (x.plan) {
      add(
        row,
        'p',
        x.plan.template +
          ' · ' +
          x.plan.reference +
          (x.plan.original ? ' · original ' + x.plan.original : ''),
      )
      for (const p of x.plan.postings)
        add(row, 'p', p.debit + ' → ' + p.credit + ' · ' + cash(p.amount))
      for (const [key, value] of Object.entries(x.plan.metadata ?? {}))
        add(row, 'p', key + ' · ' + value)
    }
    if (x.status === 'open')
      add(row, 'p', 'Review by ' + new Date(x.expires).toLocaleString('en-GB'))
    const details = add(row, 'details', '')
    add(details, 'summary', 'Instruction seal')
    add(details, 'code', x.seal)
    if (s.admin || x.status !== 'open' || x.votes.includes(s.person)) continue
    for (const action of s.person === x.maker
      ? ['cancel']
      : user.role === 'reviewer'
        ? ['approve', 'reject']
        : [])
      button(row, action[0].toUpperCase() + action.slice(1), () =>
        act({ action, id: x.id, seal: x.seal }),
      )
  }
  if (!s.items.length)
    add(
      el('items'),
      'p',
      user.role === 'maker'
        ? 'Submit a request above to track its approval and settlement.'
        : 'No payments yet. Requests appear here after a payment operator submits them.',
    )
  if (s.enabled && s.connected) await showLedger(s, request)
}
for (const action of ['login', 'register'])
  el(action).onclick = () =>
    act({ action, tenant: val('tenant'), person: val('person'), token: val('token') })
el('logout').onclick = async () => {
  await api('logout', {})
  location.reload()
}
el('refresh').onclick = refresh
el('submit').onclick = () => {
  const input = val('amount')
  const [major, minor = ''] = input.split('.')
  if (!/^(0|[1-9][0-9]{0,2})(?:[.][0-9]{1,7})?$/.test(input) || minor.length > active.scale)
    return message('Enter an amount with up to ' + active.scale + ' decimal places.', true)
  const amount = BigInt(major + minor.padEnd(active.scale, '0'))
  const limit = 100n * 10n ** BigInt(active.scale)
  if (amount < 1n || amount > limit)
    return message(
      'Enter ' + cash(1) + ' to ' + cash(limit) + ' within your remaining limit.',
      true,
    )
  if (!/^[a-z0-9-]{1,32}$/.test(val('key')))
    return message('Use lowercase letters, numbers and hyphens for the transfer ID.', true)
  if (!/^[A-Za-z0-9 -]{1,48}$/.test(val('payee').trim()))
    return message('Enter a payee reference using letters, numbers, spaces and hyphens.', true)
  act({ action: 'submit', id: val('key'), payee: val('payee').trim(), amount: amount.toString() })
}
el('draft').onclick = () =>
  act({
    action: 'draft',
    provider: val('provider'),
    makers: val('makers'),
    reviewers: val('reviewers'),
  })
function preview() {
  const groups = val('provider') === 'work' ? ['payments', 'finance'] : ['operations', 'treasury']
  const ok =
    val('provider') === 'work'
      ? val('makers') !== val('reviewers') &&
        ['makers', 'reviewers'].every(k => /^[a-zA-Z0-9._:@-]{1,80}$/.test(val(k)))
      : val('makers') === groups[0] && val('reviewers') === groups[1]
  el('draft').disabled = !ok
  el('preview').textContent = ok
    ? el('preview').dataset.team || ''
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
start()

let previewVersion = 0
function invalidate() {
  previewVersion++
  el('review').replaceChildren()
  el('confirm').disabled = true
  el('confirm').onclick = null
  const t = val('template')
  el('source').hidden = !['refund', 'reversal'].includes(t)
  el('primary-leg').hidden = t === 'reversal'
  el('direction').textContent = t === 'refund' ? 'Debit account' : 'Credit account'
  el('second-leg').hidden = t !== 'split'
}
el('programme').oninput = invalidate
el('programme').onchange = invalidate
el('preview').onclick = async () => {
  invalidate()
  const version = previewVersion
  try {
    const template = val('template')
    const request = { template, reference: val('reference') }
    const leg = (account, field) => {
      const input = val(field)
      if (!/^(0|[1-9][0-9]{0,2})(?:[.][0-9]{1,7})?$/.test(input)) throw Error()
      const [major, fraction = ''] = input.split('.')
      const amount = BigInt(major + fraction.padEnd(7, '0')).toString()
      return template === 'refund'
        ? { debit: val(account), credit: 'escrow', amount }
        : { debit: 'escrow', credit: val(account), amount }
    }
    if (['refund', 'reversal'].includes(template)) request.original = val('original')
    if (template !== 'reversal') request.postings = [leg('target', 'units')]
    if (template === 'split') request.postings.push(leg('second', 'extra'))
    const command = { transferId: val('plan-id'), request }
    const p = await api('transfers/preview', command)
    if (version !== previewVersion) return
    add(
      el('review'),
      'strong',
      p.transferId +
        ' · ' +
        p.plan.reference +
        ' · ' +
        cash(p.plan.amount) +
        ' · Required approvals ' +
        p.required,
    )
    for (const row of p.plan.postings)
      add(el('review'), 'p', row.debit + ' → ' + row.credit + ' · ' + cash(row.amount))
    el('confirm').disabled = false
    el('confirm').onclick = () =>
      act({ action: 'submit', programme: { ...command, previewDigest: p.digest } })
  } catch {
    if (version === previewVersion)
      el('review').textContent =
        'Preview unavailable. Check the ID, unique reference, accounts, precision and remaining limit.'
  }
}
