// Transport for synthetic tests only. Pass no session secrets to the comparison process.
import { spawnSync } from 'node:child_process'
import { fileURLToPath } from 'node:url'
const path = name => fileURLToPath(new URL(name, import.meta.url))
export const scopes = ['north/gbp', 'south/gbp']
export const people = ['owner', 'deputy', 'alice', 'bob', 'carol']
export const day = 86400000
function run(op, state, actor, command, now, proof) {
  const { person, scope, generation } = actor
  const result = spawnSync(path('check'), [path('decisions.wasm')], {
    input: JSON.stringify({ op, state, scope, actor: { person, scope, generation }, command, now, proof }),
    maxBuffer: 16 << 20,
  })
  if (result.status === 3) throw Error('refused')
  if (result.status !== 0) throw Error('comparison failed', { cause: result.error })
  return JSON.parse(result.stdout)
}
export const initial = scope => run('initial', undefined, { scope })
export const view = (s, a, now) => run('view', s, a, undefined, now)
export function change(s, a, cmd, now, proof) {
  const { action, id, draft, provider, makers, reviewers, payee, amount, seal } = cmd
  const next = run('change', s, a, { action, id, draft, provider, makers, reviewers, payee, amount, seal }, now, proof)
  return next.revision === s.revision ? s : next
}
