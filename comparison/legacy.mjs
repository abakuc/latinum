// Bounded synthetic profile. All mutating calls require a verified step-up.
// The caller serializes versions and supplies time and authenticated identity.
import { createHash } from 'node:crypto'
import { readFileSync } from 'node:fs'
import * as cedar from '@cedar-policy/cedar-wasm/nodejs'
const read = file =>
  readFileSync(new URL('../conformance/authority/' + file, import.meta.url), 'utf8')
const schema = read('schema.cedarschema')
const policies = { staticPolicies: read('transfer.cedar') }
export const day = 86400000
export const scopes = ['north/gbp', 'south/gbp']
export const people = ['owner', 'deputy', 'alice', 'bob', 'carol']
const admins = people.slice(0, 2)
const reviewers = ['bob', 'carol']
const sha = x => createHash('sha256').update(JSON.stringify(x)).digest('hex')
function check(ok) {
  if (!ok) throw Error('refused')
}
const v = cedar.validate({ schema, policies })
check(v.type === 'success' && !v.validationErrors.length)
export function initial(scope) {
  check(scopes.includes(scope))
  return {
    scope,
    generation: 0,
    clock: 0,
    limit: 10000,
    enabled: false,
    revision: 0,
    active: null,
    draft: null,
    items: [],
    notices: [],
    charges: [],
    outbox: [],
  }
}
function actor(s, a, now) {
  check(people.includes(a.person) && s.scope === a.scope && s.generation === a.generation)
  check(Number.isSafeInteger(now) && now >= s.clock)
  return a.person
}
function effective(config) {
  check(['work', 'passkey'].includes(config.provider))
  // Exact group intersections with the maximum ledger grants.
  if (config.provider === 'passkey')
    check(config.makers === 'operations' && config.reviewers === 'treasury')
  else {
    check(config.makers !== config.reviewers)
    for (const group of [config.makers, config.reviewers])
      check(typeof group === 'string' && /^[a-zA-Z0-9._:@-]{1,80}$/.test(group))
  }
  return { maker: 'alice', reviewers }
}
function permit(s, person, action, item) {
  check(s.enabled)
  const roles = effective(s.active)
  const id = (type, id) => ({ type: 'Latinum::' + type, id })
  const principal = id('Actor', person),
    resource = id('Instruction', item.seal)
  const [tenant, ledger] = s.scope.split('/')
  const r = cedar.isAuthorized({
    schema,
    policies,
    validateRequest: true,
    principal,
    resource,
    action: id('Action', action),
    context: { current: true, steppedUp: true },
    entities: [
      {
        uid: principal,
        parents: [],
        attrs: {
          tenant,
          ledger,
          human: true,
          maker: person === roles.maker,
          checker: roles.reviewers.includes(person),
        },
      },
      {
        uid: resource,
        parents: [],
        attrs: { tenant, ledger, author: { __entity: id('Actor', item.maker) } },
      },
    ],
  })
  check(
    r.type === 'success' &&
      r.response.decision === 'allow' &&
      r.response.diagnostics.errors.length === 0,
  )
}
function exposure(s, now) {
  return s.charges.filter(x => x.at > now - day).reduce((sum, x) => sum + x.amount, 0)
}
function tier(s, amount, now) {
  const n = exposure(s, now) + amount
  check(n <= s.limit)
  return n >= 5000 ? 2 : 1
}
function seal(s, x) {
  return sha([
    s.scope,
    x.generation,
    x.id,
    x.maker,
    x.payee,
    x.amount,
    x.created,
    x.expires,
    x.required,
  ])
}
function shown(x, now) {
  return x.status === 'open' && now >= x.expires ? 'expired' : x.status
}
export function view(s, a, now) {
  const name = actor(s, a, now),
    admin = admins.includes(name)
  return {
    scope: s.scope,
    person: name,
    generation: s.generation,
    enabled: s.enabled,
    active: s.active,
    admin,
    draft: admin ? s.draft : null,
    spent: exposure(s, now),
    limit: s.limit,
    items: s.items
      .filter(x => admin || x.maker === name || reviewers.includes(name))
      .map(x => ({ ...x, status: shown(x, now) })),
    notices: s.notices.filter(n => n.to === name),
  }
}
export function change(before, a, cmd, now, proof) {
  const s = structuredClone(before),
    name = actor(s, a, now)
  const { action, id, draft } = cmd
  const item = s.items.find(x => x.id === id)
  s.clock = now
  s.revision++
  s.event = { action, person: name, id: id ?? null }
  if (['draft', 'test', 'activate', 'disable'].includes(action)) {
    check(admins.includes(name))
    if (action === 'draft') {
      const config = { provider: cmd.provider, makers: cmd.makers, reviewers: cmd.reviewers }
      if (cmd.provider === 'work') {
        check(proof?.anchor)
        config.anchor = proof.anchor
      }
      effective(config)
      s.draft = { ...config, by: name, id: sha([s.scope, s.revision, name, config]), tested: false }
      return s
    }
    if (action === 'disable') {
      check(s.enabled)
      s.enabled = false
      s.active = null
    } else {
      check(s.draft && s.draft.id === draft)
      if (action === 'test') {
        check(s.draft.by === name)
        check(
          proof?.draft === draft &&
            proof.provider === s.draft.provider &&
            proof.people.join(',') === 'alice,bob,carol',
        )
        s.draft.tested = true
        s.draft.until = now + 300000
        return s
      }
      check(s.draft.by !== name && s.draft.tested && s.draft.until > now)
      s.active = s.draft
      s.enabled = true
    }
    s.draft = null
    s.generation++
    for (const x of s.items) if (x.status === 'open') x.status = 'superseded'
    return s
  }
  check(s.enabled)
  if (action === 'read') {
    const notice = s.notices.find(n => n.to === name && n.id === id)
    check(notice)
    notice.read = true
    return s
  }
  if (action === 'submit') {
    check(typeof id === 'string' && /^[a-z0-9-]{1,32}$/.test(id))
    check(
      typeof cmd.payee === 'string' &&
        /^[A-Za-z0-9 -]{1,48}$/.test(cmd.payee) &&
        cmd.payee.trim() === cmd.payee,
    )
    check(typeof cmd.amount === 'string' && /^[1-9][0-9]{0,4}$/.test(cmd.amount))
    const amount = Number(cmd.amount)
    if (item) {
      permit(s, name, 'propose', item)
      check(item.amount === amount && item.payee === cmd.payee && item.generation === s.generation)
      return before
    }
    const x = {
      id,
      maker: name,
      payee: cmd.payee,
      amount,
      generation: s.generation,
      created: now,
      expires: now + 900000,
      required: tier(s, amount, now),
      votes: [],
      status: 'open',
    }
    x.seal = seal(s, x)
    permit(s, name, 'propose', x)
    s.items.push(x)
    for (const to of effective(s.active).reviewers)
      if (to !== name) s.notices.push({ id, to, read: false })
    return s
  }
  check(
    item &&
      shown(item, now) === 'open' &&
      item.generation === s.generation &&
      item.seal === cmd.seal &&
      seal(s, item) === item.seal,
  )
  check(['approve', 'reject', 'cancel'].includes(action))
  permit(s, name, action, item)
  if (action !== 'approve') {
    item.status = action === 'reject' ? 'rejected' : 'cancelled'
    return s
  }
  check(!item.votes.includes(name) && name !== item.maker)
  item.votes.push(name)
  permit(s, item.maker, 'propose', item)
  for (const voter of item.votes) permit(s, voter, 'approve', item)
  check(item.required >= tier(s, item.amount, now))
  if (item.votes.length === item.required) {
    item.status = 'released'
    s.charges.push({ id, amount: item.amount, at: now })
    s.outbox.push({ id, seal: item.seal })
  }
  return s
}
