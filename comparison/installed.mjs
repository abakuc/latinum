// Optional synthetic read path. Only the operator selects the private socket.
// The principal comes from the ledger gateway, including after code redemption.
import { createHash } from 'node:crypto'
import { lstatSync, readFileSync } from 'node:fs'
import { get } from 'node:http'
import { isAbsolute, join } from 'node:path'

const hash = bytes => 'sha256:' + createHash('sha256').update(bytes).digest('hex')

export function installed(dir, config) {
  if (!dir) return
  const directory = hash(readFileSync(config))
  return async ({ scope, person }) => {
    try {
      if (!isAbsolute(dir) || !scope || !person) return
      const owner = lstatSync(dir)
      const file = join(dir, 'token')
      const info = lstatSync(file)
      if (!owner.isDirectory() || !info.isFile() || info.size !== 48 ||
          [owner, info].some(s => s.uid !== process.getuid() || (s.mode & 0o077))) return
      const token = readFileSync(file, 'ascii')
      if (!/^[0-9a-f]{48}$/.test(token)) return
      const context = hash([directory, scope, person].join('\n'))
      return await new Promise(resolve => {
        const req = get({
          agent: false, socketPath: join(dir, 'domain.sock'), path: '/domain',
          headers: { Authorization: 'Bearer ' + token, Accept: 'text/plain' },
          signal: AbortSignal.timeout(500),
        }, res => {
          if (res.statusCode !== 200 || res.headers['x-latinum-view'] !== context ||
              res.headers['content-type'] !== 'text/plain; charset=utf-8') {
            res.destroy()
            return resolve()
          }
          let text = ''
          res.setEncoding('utf8')
          res.on('data', data => {
            text += data
            if (text.length > 32768) { res.destroy(); resolve() }
          })
          res.on('end', () => resolve(res.complete && text.length <= 32768 &&
            /^[ -~\n]+$/.test(text) ? text : undefined))
          res.on('close', () => resolve())
          res.on('error', () => resolve())
        })
        req.on('error', () => resolve())
      })
    } catch { return undefined }
  }
}
