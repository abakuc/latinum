import { randomBytes, createHash } from 'node:crypto'
import { createLocalJWKSet, jwtVerify } from 'jose'

export const random = () => randomBytes(32).toString('base64url')
export const digest = s => createHash('sha256').update(s).digest('base64url')
export const origin = 'http://localhost:8791'
const redirect = origin + '/callback'
function check(ok) {
  if (!ok) throw Error('provider refused')
}

// Trust roots are operator files. A tenant cannot supply an endpoint or secret.
// Local profile deliberately has no outbound identity-provider path.
export function validate(config, workforce = Object.keys(config.people)) {
  check(workforce.length >= 3 && Object.keys(config.people).length === workforce.length)
  check(config.issuer === 'http://127.0.0.1:5556' && config.connector === 'work')
  check(config.clientId && config.clientSecret)
  for (const k of ['sub', 'upstream']) {
    const all = workforce.map(person => config.people[person][k])
    check(all.every(s => typeof s === 'string' && s.length) && new Set(all).size === workforce.length)
  }
  return config
}
export function begin(config, session, target, now) {
  validate(config)
  const verifier = random(),
    state = random(),
    nonce = random()
  const url = new URL(config.issuer + '/auth')
  url.search = new URLSearchParams({
    client_id: config.clientId,
    scope: 'openid federated:id groups',
    response_type: 'code',
    redirect_uri: redirect,
    state,
    nonce,
    code_challenge_method: 'S256',
    code_challenge: digest(verifier),
    prompt: 'login',
  })
  return {
    url: String(url),
    state,
    flow: { session, target, verifier, nonce, until: now + 120000 },
  }
}
export async function verify(config, person, nonce, token, keys, expected) {
  validate(config)
  const { payload: p } = await jwtVerify(token, createLocalJWKSet(keys), {
    issuer: config.issuer,
    audience: config.clientId,
    algorithms: ['RS256'],
    requiredClaims: ['exp', 'iat', 'sub', 'nonce'],
    maxTokenAge: 120,
  })
  const who = config.people[person]
  check(
    p.aud === config.clientId &&
      (!Object.hasOwn(p, 'azp') || p.azp === config.clientId) &&
      p.nonce === nonce &&
      p.sub === who.sub,
  )
  check(
    p.federated_claims?.connector_id === config.connector && p.federated_claims.user_id === who.upstream,
  )
  check(typeof expected === 'string' && expected.length > 0)
  check(Array.isArray(p.groups) && p.groups.includes(expected))
}
export async function finish(config, person, flow, code, expected) {
  validate(config)
  async function get(path, options = {}) {
    const res = await fetch(config.issuer + path, {
      ...options,
      redirect: 'error',
      signal: AbortSignal.timeout(5000),
    })
    check(res.ok)
    return res.json()
  }
  const result = await get('/token', {
    method: 'POST',
    headers: {
      authorization:
        'Basic ' + Buffer.from(config.clientId + ':' + config.clientSecret).toString('base64'),
    },
    body: new URLSearchParams({
      grant_type: 'authorization_code',
      code,
      code_verifier: flow.verifier,
      redirect_uri: redirect,
    }),
  })
  await verify(config, person, flow.nonce, result.id_token, await get('/keys'), expected)
}
