// Fixed synthetic browser. Manual redirects keep every request on loopback.
import assert from 'node:assert/strict'
import { createHash, randomBytes } from 'node:crypto'
import { readFileSync } from 'node:fs'
import { createLocalJWKSet, jwtVerify } from 'jose'

export const directory = JSON.parse(readFileSync(new URL('directory.json', import.meta.url)))
export const registration = directory.people
const issuer = 'http://127.0.0.1:5556',
  upstream = 'http://127.0.0.1:5557'
const redirect = 'http://127.0.0.1:8890/callback'
const random = () => randomBytes(32).toString('base64url')
function guard(ok, message) {
  if (!ok) throw Error(message)
}
export function expectOrigin(url) {
  guard(
    [issuer, upstream].includes(url.origin) && !url.username && !url.password && !url.hash,
    'unexpected redirect',
  )
}
export function callback(flow, url) {
  guard(!flow.used, 'consumed')
  flow.used = true
  const q = url.searchParams
  guard(
    url.origin + url.pathname === redirect &&
      !url.username &&
      !url.password &&
      !url.hash &&
      q.getAll('state').length === 1 &&
      q.get('state') === flow.state &&
      q.getAll('code').length === 1 &&
      q.get('code') &&
      !q.has('error') &&
      (!q.has('iss') || q.get('iss') === issuer),
    'bad callback',
  )
  return q.get('code')
}
export async function identity(token, key, nonce) {
  const { payload: p } = await jwtVerify(token, key, {
    algorithms: ['RS256'],
    issuer,
    audience: 'latinum',
    requiredClaims: ['sub', 'iat', 'exp', 'nonce'],
    maxTokenAge: 60,
  })
  guard(
    p.nonce === nonce && p.aud === 'latinum' && (p.azp === undefined || p.azp === 'latinum'),
    'bad client binding',
  )
  const f = p.federated_claims
  guard(
    directory.issuer === issuer &&
      directory.upstream === upstream &&
      f?.connector_id === 'work' &&
      f.connector_id === directory.connector,
    'wrong connection',
  )
  const enrolled = Object.values(registration).filter(
    x => x.sub === p.sub && x.upstream === f.user_id,
  )
  guard(enrolled.length === 1, 'unmapped subject')
  return {
    verified: true,
    tenant: directory.tenant,
    generation: directory.generation,
    issuer,
    connector: f.connector_id,
    sub: p.sub,
    expires: Math.min(p.exp, p.iat + 60),
    groups: enrolled[0].groups,
  }
}
async function get(url, options = {}) {
  expectOrigin(url)
  return fetch(url, { ...options, redirect: 'manual', signal: AbortSignal.timeout(5000) })
}
async function journey(name, flow, verifier) {
  let url = new URL(issuer + '/auth'),
    body
  url.search = new URLSearchParams({
    client_id: 'latinum',
    redirect_uri: redirect,
    response_type: 'code',
    scope: 'openid email profile federated:id',
    state: flow.state,
    nonce: flow.nonce,
    code_challenge_method: 'S256',
    code_challenge: createHash('sha256').update(verifier).digest('base64url'),
  })
  const sessions = new Map()
  let entered = false
  for (let i = 0; i < 16; i++) {
    if (url.origin === 'http://127.0.0.1:8890') {
      guard(entered, 'password not verified')
      const code = callback(flow, url)
      assert.throws(() => callback(flow, url))
      return code
    }
    const jar = sessions.get(url.origin) ?? new Map()
    sessions.set(url.origin, jar)
    const headers = { cookie: [...jar.values()].join('; ') }
    const r = await get(url, { method: body ? 'POST' : 'GET', headers, body })
    body = undefined
    for (const c of r.headers.getSetCookie()) jar.set(c.split('=')[0], c.split(';')[0])
    if ([301, 302, 303].includes(r.status) && r.headers.has('location')) {
      url = new URL(r.headers.get('location'), url)
      await r.body?.cancel()
      continue
    }
    guard(
      r.ok && url.origin === upstream && !entered,
      'unexpected sign-in response ' + r.status + ' at ' + url.origin,
    )
    const action = /<form method="post" action="([^"]+)"/i.exec(await r.text())
    guard(action, 'missing password form')
    url = new URL(action[1].replaceAll('&amp;', '&'), url)
    guard(url.origin === upstream, 'unexpected password destination')
    body = new URLSearchParams({ login: name + '@example.invalid', password: 'disposable-' + name })
    entered = true
  }
  throw Error('redirect limit')
}
export async function login(name, binding) {
  for (let i = 0; ; i++) {
    try {
      const r = await get(new URL(issuer + '/.well-known/openid-configuration'))
      guard(r.ok && (await r.json()).issuer === issuer, 'issuer mismatch')
      break
    } catch (error) {
      if (i >= 15) throw error
      await new Promise(done => setTimeout(done, 250))
    }
  }
  guard(Object.hasOwn(registration, name), 'unknown fixture')
  const verifier = random()
  const flow = {
    state: random(),
    nonce: createHash('sha256')
      .update(random() + binding)
      .digest('base64url'),
  }
  const code = await journey(name, flow, verifier)
  const r = await get(new URL(issuer + '/token'), {
    method: 'POST',
    headers: {
      authorization: 'Basic ' + Buffer.from('latinum:disposable-latinum').toString('base64'),
    },
    body: new URLSearchParams({
      grant_type: 'authorization_code',
      redirect_uri: redirect,
      code,
      code_verifier: verifier,
    }),
  })
  guard(r.ok, 'code exchange failed')
  const { id_token } = await r.json()
  const keys = await get(new URL(issuer + '/keys'))
  guard(keys.ok, 'keys unavailable')
  const key = createLocalJWKSet(await keys.json())
  await assert.rejects(identity(id_token, key, 'wrong'))
  const result = await identity(id_token, key, flow.nonce)
  guard(result.sub === registration[name].sub, 'wrong fixture identity')
  return result
}
