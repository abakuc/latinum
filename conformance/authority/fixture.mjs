// Synthetic, in-memory comparison. Only the test harness supplies directory facts.
import * as cedar from '@cedar-policy/cedar-wasm/nodejs'
import { readFileSync } from 'node:fs'
import { createHash } from 'node:crypto'

const read = file => readFileSync(new URL(file, import.meta.url), 'utf8')
const schema = read('schema.cedarschema')
const policies = { staticPolicies: read('transfer.cedar') }
function requireFact(value) {
  if (!value) throw new Error('denied')
}
const validation = cedar.validate({ schema, policies })
requireFact(validation.type === 'success' && validation.validationErrors.length === 0)

export function permitted(result) {
  const response = result?.response
  return (
    result?.type === 'success' &&
    response?.decision === 'allow' &&
    Array.isArray(response.diagnostics?.errors) &&
    response.diagnostics.errors.length === 0
  )
}
function only(rows) {
  requireFact(rows.length === 1)
  return rows[0]
}
const present = x => typeof x === 'string' && x.length > 0
export function resolve(d, c) {
  requireFact(
    c.verified === true &&
      c.tenant === d.tenant &&
      c.issuer === d.issuer &&
      c.generation === d.generation &&
      Number.isSafeInteger(c.expires) &&
      d.now < c.expires &&
      [c.connector, c.sub, c.issuer, d.tenant, d.ledger].every(present) &&
      Array.isArray(c.groups) &&
      c.groups.every(present),
  )
  const { person } = only(d.links.filter(x => x.sub === c.sub && x.connector === c.connector))
  requireFact(present(person))
  const m = only(
    d.members.filter(x => x.person === person && x.tenant === d.tenant && x.ledger === d.ledger),
  )
  requireFact(m.active === true && Array.isArray(m.grants))
  const has = role =>
    m.grants.includes(role) &&
    d.mappings.some(
      x => x.connector === c.connector && x.role === role && c.groups.includes(x.group),
    )
  return {
    person,
    attrs: {
      tenant: d.tenant,
      ledger: d.ledger,
      human: m.human === true,
      maker: has('create'),
      checker: has('review'),
    },
  }
}
const uid = (type, id) => ({ type: 'Latinum::' + type, id })
function check(d, c, action, order, steppedUp = false) {
  const { person, attrs } = resolve(d, c)
  const principal = uid('Actor', person),
    resource = uid('Instruction', order.digest)
  const result = cedar.isAuthorized({
    schema,
    policies,
    validateRequest: true,
    principal,
    resource,
    action: uid('Action', action),
    context: { current: true, steppedUp },
    entities: [
      { uid: principal, attrs, parents: [] },
      {
        uid: resource,
        attrs: {
          tenant: order.tenant,
          ledger: order.ledger,
          author: { __entity: uid('Actor', order.author) },
        },
        parents: [],
      },
    ],
  })
  requireFact(permitted(result))
  return person
}

function debit(p) {
  for (const value of [p.amount, p.fee])
    requireFact(typeof value === 'string' && /^(0|[1-9][0-9]{0,4})$/.test(value))
  requireFact(p.asset === 'GBP' && p.amount !== '0')
  return BigInt(p.amount) + BigInt(p.fee)
}
export function route(p, spent) {
  requireFact(
    typeof spent === 'bigint' &&
      spent >= 0n &&
      typeof p.established === 'boolean' &&
      typeof p.exemption === 'boolean',
  )
  const exposure = spent + debit(p)
  requireFact(exposure <= 50000n)
  if (exposure >= 10000n) return 2
  return exposure < 1000n && p.established && p.exemption ? 0 : 1
}
const fields = [
  'key',
  'transfer',
  'asset',
  'from',
  'to',
  'amount',
  'fee',
  'established',
  'exemption',
  'deadline',
]
const reservations = new WeakMap()
export class Request {
  #d
  #maker
  #order
  #payment
  #votes = new Map()
  #challenges = new WeakMap()
  #state = 'held'
  #audit = []
  get required() {
    return this.#order.required
  }
  get audit() {
    return structuredClone(this.#audit)
  }
  constructor(d, maker, p) {
    requireFact(Object.keys(p).length === fields.length && fields.every(k => Object.hasOwn(p, k)))
    requireFact(
      [p.key, p.transfer, p.from, p.to].every(present) &&
        p.from !== p.to &&
        Number.isSafeInteger(p.deadline) &&
        d.now < p.deadline,
    )
    this.#d = d
    this.#maker = structuredClone(maker)
    this.#payment = Object.fromEntries(fields.map(k => [k, p[k]]))
    const order = {
      tenant: d.tenant,
      ledger: d.ledger,
      author: resolve(d, maker).person,
      policy: d.policy,
      generation: d.generation,
      required: route(p, d.spent),
      payment: this.#payment,
    }
    this.#order = {
      ...order,
      digest: createHash('sha256').update(JSON.stringify(order)).digest('hex'),
    }
    this.#current()
    const keys = reservations.get(d) ?? new Set()
    requireFact(!keys.has('op/' + p.key) && !keys.has('id/' + p.transfer))
    keys.add('op/' + p.key)
    keys.add('id/' + p.transfer)
    reservations.set(d, keys)
    this.#record('propose', order.author)
  }
  #record(action, actor) {
    this.#audit.push({ action, actor, digest: this.#order.digest, time: this.#d.now })
  }
  #current() {
    const d = this.#d,
      o = this.#order
    requireFact(
      this.#state === 'held' &&
        d.now < this.#payment.deadline &&
        o.policy === d.policy &&
        o.generation === d.generation &&
        this.required === route(this.#payment, d.spent) &&
        d.spent + debit(this.#payment) <= d.limit,
    )
    requireFact(check(d, this.#maker, 'propose', o) === o.author)
  }
  challenge(claim, action, steppedUp = false) {
    this.#current()
    requireFact(this.required > 0 && ['approve', 'reject'].includes(action))
    const person = check(this.#d, claim, action, this.#order, steppedUp)
    const handle = Object.freeze({ digest: this.#order.digest, action })
    this.#challenges.set(handle, { claim: structuredClone(claim), person, until: this.#d.now + 5 })
    return handle
  }
  vote(handle) {
    const proof = this.#challenges.get(handle)
    this.#challenges.delete(handle)
    this.#current()
    requireFact(proof && this.#d.now < proof.until && handle.digest === this.#order.digest)
    const person = check(this.#d, proof.claim, handle.action, this.#order, true)
    requireFact(
      person === proof.person && person !== this.#order.author && !this.#votes.has(person),
    )
    if (handle.action === 'reject') this.#state = 'rejected'
    else this.#votes.set(person, proof.claim)
    this.#record(handle.action, person)
  }
  cancel(claim) {
    this.#current()
    const actor = check(this.#d, claim, 'cancel', this.#order)
    this.#state = 'cancelled'
    this.#record('cancel', actor)
  }
  release() {
    this.#current()
    requireFact(this.#votes.size >= this.required)
    for (const [person, claim] of this.#votes)
      requireFact(check(this.#d, claim, 'approve', this.#order, true) === person)
    this.#state = 'released'
    this.#d.spent += debit(this.#payment)
    this.#record('release', 'dispatcher')
    return Object.freeze({ ...this.#payment })
  }
}
