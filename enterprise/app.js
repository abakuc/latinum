const el = id => document.getElementById(id)
const val = id => el(id).value
const cash = n => '£' + (n / 100).toFixed(2)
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
  el('identity').textContent = 'Sign in with your passkey'
  el('desk').hidden = true
  el('entry').hidden = false
}
async function act(cmd) {
  try {
    const x = await api('begin', cmd)
    const register = cmd.action === 'register'
    const credential = await (register
      ? SimpleWebAuthnBrowser.startRegistration({ optionsJSON: x.options })
      : SimpleWebAuthnBrowser.startAuthentication({ optionsJSON: x.options }))
    const r = await api('finish', { ticket: x.ticket, credential })
    if (register) {
      el('token').value = ''
      return message('Passkey registered. Sign in to continue.')
    }
    if (r.reauthenticate) {
      signOut()
      return message('Configuration changed. Sign in again.')
    }
    await refresh()
    message('Verified with your passkey.')
  } catch (e) {
    message(e.message, true)
  }
}
async function connect(draft) {
  try {
    location.assign((await api('connect', { draft })).url)
  } catch (e) {
    message(e.message, true)
  }
}
async function refresh() {
  let s
  try {
    s = await api('queue')
  } catch {
    signOut()
    return
  }
  el('entry').hidden = true
  el('desk').hidden = false
  for (const id of ['items', 'pending', 'notices']) el(id).replaceChildren()
  el('admin').hidden = !s.admin
  el('payment').hidden = s.person !== 'alice' || !s.enabled
  el('identity').textContent = s.needsLogin
    ? 'Federated sign-in required'
    : s.scope + ' · ' + s.person + ' · generation ' + s.generation
  el('limit').textContent = ''
  el('meter').value = 0
  if (s.work) button(el('notices'), 'Test Work sign-in for draft', () => connect(true))
  if (s.needsLogin) {
    button(el('notices'), 'Sign in with Work', () => connect(false))
    return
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
        ' → maker · ' +
        d.reviewers +
        ' → reviewer · proposed by ' +
        d.by,
    )
    add(box, 'code', d.id)
    add(box, 'p', 'Alice, Bob and Carol must each sign in within five minutes before testing.')
    if (d.by === s.person)
      button(box, 'Test connection', () => act({ action: 'test', draft: d.id }))
    else if (d.tested)
      button(box, 'Activate tested mapping', () => act({ action: 'activate', draft: d.id }))
  }
  if (s.admin && s.enabled)
    button(el('pending'), 'Disable payments', () => act({ action: 'disable' }))
  el('limit').textContent =
    cash(s.spent) + ' used of ' + cash(s.limit) + ' · two reviewers from £50 cumulative'
  el('meter').value = s.spent
  for (const n of s.notices) {
    const row = add(el('notices'), 'article', n.id + (n.read ? ' · read' : ' · new'))
    if (!n.read) button(row, 'Mark read', () => act({ action: 'read', id: n.id }))
  }
  for (const x of s.items) {
    const row = add(el('items'), 'article', '')
    add(row, 'strong', x.id + ' · ' + x.payee + ' · ' + cash(x.amount))
    add(
      row,
      'p',
      x.status +
        ' · ' +
        x.votes.length +
        ' of ' +
        x.required +
        ' votes · maker ' +
        x.maker +
        ' · expires ' +
        new Date(x.expires).toLocaleString(),
    )
    add(row, 'code', x.seal)
    if (s.admin || x.status !== 'open' || x.votes.includes(s.person)) continue
    for (const action of s.person === x.maker ? ['cancel'] : ['approve', 'reject'])
      button(row, action, () => act({ action, id: x.id, seal: x.seal }))
  }
  if (!s.items.length) add(el('items'), 'p', 'No payments yet.')
}
for (const action of ['login', 'register'])
  el(action).onclick = () =>
    act({ action, tenant: val('tenant'), person: val('person'), token: val('token') })
el('logout').onclick = async () => {
  await api('logout', {})
  location.reload()
}
el('refresh').onclick = refresh
el('submit').onclick = () =>
  act({ action: 'submit', id: val('key'), payee: val('payee'), amount: val('amount') })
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
    ? 'Alice needs the maker group. Bob and Carol each need the reviewer group. All three must pass the connection test.'
    : 'No valid pairing under these ledger grants.'
}
el('provider').onchange = () => {
  const groups = val('provider') === 'work' ? ['payments', 'finance'] : ['operations', 'treasury']
  el('makers').value = groups[0]
  el('reviewers').value = groups[1]
  preview()
}
el('makers').oninput = el('reviewers').oninput = preview
preview()
refresh()
