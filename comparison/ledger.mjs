// Loopback identity adapter. No account or scope is taken from the caller.
import { get, request } from 'node:http'
import { join } from 'node:path'
import { random } from './provider.mjs'

export function gateway(home, session, load, connection, projection) {
  const codes = new Map()
  async function grant(sid) {
    const actor = await session(sid)
    const state = await load(actor.scope)
    connection(actor, state)
    if (!state.enabled) throw Error('inactive')
    return { actor, revision: state.revision }
  }
  async function pair(sid) {
    await grant(sid)
    for (const [key, entry] of codes) if (entry.until <= Date.now()) codes.delete(key)
    if (codes.size >= 64) throw Error('busy')
    const code = random()
    codes.set(code, { sid, until: Date.now() + 30000 })
    return { code }
  }
  async function read(sid, authorization, includeDomain = false) {
    if (authorization !== undefined) {
      const code = /^Bearer ([A-Za-z0-9_-]{43})$/.exec(authorization)?.[1]
      const entry = codes.get(code)
      codes.delete(code)
      if (!entry || sid || entry.until <= Date.now()) throw Error('denied')
      sid = entry.sid
    }
    const { actor, revision } = await grant(sid)
    const result = await new Promise(resolve => {
      const request = get(
        {
          agent: false,
          socketPath: join(home, 'ledger.sock'),
          path: '/ledger',
          headers: { 'X-Scope': actor.scope, 'X-Revision': revision },
          signal: AbortSignal.timeout(3000),
        },
        response => {
          let body = ''
          response.setEncoding('utf8')
          response.on('data', chunk => {
            body += chunk
            if (body.length > 1048576) response.destroy(Error('incomplete'))
          })
          response.on('error', () => resolve(null))
          response.on('end', () => resolve(response.statusCode === 200 ? body : null))
        },
      )
      request.on('error', () => resolve(null))
    })
    const domain = result && includeDomain ? await projection?.(actor) : undefined
    const current = await grant(sid)
    if (current.actor !== actor || current.revision !== revision) throw Error('stale')
    if (!result) return null
    const snapshot = JSON.parse(result)
    delete snapshot.domain
    if (domain && snapshot.scope === actor.scope && Buffer.byteLength(result) < 900000) snapshot.domain = domain
    return snapshot
  }
  async function register(sid, path, body) {
    const { actor, revision } = await grant(sid)
    const result = await new Promise(resolve => {
      const req = request({
        method: 'POST',
        agent: false,
        socketPath: join(home, 'ledger.sock'),
        path,
        headers: {
          'X-Scope': actor.scope,
          'X-Revision': revision,
          'X-Person': actor.person,
          'X-Until': actor.until,
        },
        signal: AbortSignal.timeout(3000),
      }, response => {
        let text = ''
        response.setEncoding('utf8')
        response.on('data', part => { text += part })
        response.on('error', () => resolve(null))
        response.on('end', () => resolve({ status: response.statusCode, text }))
      })
      req.on('error', () => resolve(null))
      req.end(body)
    })
    const after = await grant(sid)
    if (after.actor !== actor || after.revision !== revision) throw Error('stale')
    return result
  }
  // Host facts for closing a refused release, from the sender that owns the
  // journal and the ledger client. Null on any failure: the close is refused.
  function refusal(actor, revision, id) {
    return new Promise(resolve => {
      const request = get(
        {
          agent: false,
          socketPath: join(home, 'ledger.sock'),
          path: '/refusal',
          headers: { 'X-Scope': actor.scope, 'X-Revision': revision, 'X-Transfer': id },
          signal: AbortSignal.timeout(3000),
        },
        response => {
          let body = ''
          response.setEncoding('utf8')
          response.on('data', chunk => {
            body += chunk
            if (body.length > 65536) response.destroy(Error('incomplete'))
          })
          response.on('error', () => resolve(null))
          response.on('end', () => {
            if (response.statusCode !== 200) return resolve(null)
            try {
              resolve(JSON.parse(body))
            } catch {
              resolve(null)
            }
          })
        },
      )
      request.on('error', () => resolve(null))
    })
  }
  return { pair, read, register, refusal }
}
