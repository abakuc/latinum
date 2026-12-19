// Synthetic IdP used only by the isolated Chromium comparison.
// The test selects identities internally. No identity is accepted from the URL.
import { createServer } from 'node:http'
import { randomBytes, createHash } from 'node:crypto'
import { generateKeyPair, exportJWK, SignJWT } from 'jose'
import { writeFileSync } from 'node:fs'
import { join } from 'node:path'
import { once } from 'node:events'
import { origin } from './provider.mjs'
const workforce = ['alice', 'bob', 'carol']
export async function startIssuer(dir, scopes) {
  const { privateKey, publicKey } = await generateKeyPair('RS256')
  const issuer = 'http://127.0.0.1:5556'
  const token = () => randomBytes(32).toString('hex')
  const cfg = {
    issuer,
    clientId: 'console',
    clientSecret: token(),
    connector: 'work',
    people: Object.fromEntries(workforce.map(p => [p, { sub: token(), upstream: token() }])),
  }
  writeFileSync(join(dir, 'work.json'), JSON.stringify(Object.fromEntries(scopes.map(scope => [scope, cfg]))), {
    mode: 0o600,
  })
  let actor
  const codes = new Map()
  const redirect = origin + '/callback'
  const server = createServer(async (req, res) => {
    const url = new URL(req.url, issuer),
      q = url.searchParams
    const send = x => res.writeHead(200, { 'content-type': 'application/json' }).end(JSON.stringify(x))
    const refuse = () => res.writeHead(403).end()
    if (url.pathname === '/keys') return send({ keys: [await exportJWK(publicKey)] })
    if (url.pathname === '/auth') {
      if (
        !actor ||
        q.get('redirect_uri') !== redirect ||
        q.get('client_id') !== cfg.clientId ||
        q.get('code_challenge_method') !== 'S256'
      )
        return refuse()
      const code = token()
      codes.set(code, { person: actor, nonce: q.get('nonce'), challenge: q.get('code_challenge') })
      actor = null
      return res
        .writeHead(303, {
          location: redirect + '?' + new URLSearchParams({ code, state: q.get('state') }),
        })
        .end()
    }
    if (
      url.pathname !== '/token' ||
      req.headers.authorization !==
        'Basic ' + Buffer.from('console:' + cfg.clientSecret).toString('base64')
    )
      return refuse()
    let data = ''
    for await (const part of req) data += part
    const p = new URLSearchParams(data),
      code = p.get('code'),
      entry = codes.get(code)
    codes.delete(code)
    if (
      !entry ||
      p.get('redirect_uri') !== redirect ||
      createHash('sha256')
        .update(p.get('code_verifier') ?? '')
        .digest('base64url') !== entry.challenge
    )
      return refuse()
    const user = cfg.people[entry.person]
    const id_token = await new SignJWT({
      iss: issuer,
      aud: cfg.clientId,
      sub: user.sub,
      nonce: entry.nonce,
      groups: [entry.person === 'alice' ? 'payments' : 'finance'],
      federated_claims: { connector_id: 'work', user_id: user.upstream },
    })
      .setProtectedHeader({ alg: 'RS256' })
      .setIssuedAt()
      .setExpirationTime('1m')
      .sign(privateKey)
    send({ id_token })
  })
  server.listen(5556, '127.0.0.1')
  await once(server, 'listening')
  return {
    as: person => {
      actor = person
    },
    close: () => server.close(),
  }
}
