// Transport for synthetic tests only. Pass no session secrets to the comparison process.
import { spawnSync } from 'node:child_process'
import { fileURLToPath } from 'node:url'
const path = name => fileURLToPath(new URL(name, import.meta.url))
let directory
export function seed(file) {
  const result = spawnSync(path('check'), ['--seed', file], { encoding: 'utf8' })
  if (result.status !== 0) throw Error(result.stderr || 'Directory read failed')
  return JSON.parse(result.stdout)
}
export function useDirectory(value) {
  if (directory) throw Error('Directory already bound')
  directory = value
}
export const day = 86400000
function run(op, state, actor, command, now, proof) {
  const { person, scope, generation } = actor
  const result = spawnSync(path('check'), [path('decisions.wasm')], {
    input: JSON.stringify({
      directory,
      op,
      state,
      scope,
      actor: { person, scope, generation },
      command,
      now,
      proof,
    }),
    maxBuffer: 16 << 20,
  })
  if (result.status === 3) throw Error('refused')
  if (result.status !== 0) throw Error('comparison failed', { cause: result.error })
  return JSON.parse(result.stdout)
}
export const initial = scope => run('initial', undefined, { scope })
export const preview = (s, a, command, now) => run('preview', s, a, command, now)
export const view = (s, a, now) => run('view', s, a, undefined, now)
export function change(s, a, cmd, now, proof) {
  const {
    action,
    id,
    draft,
    provider,
    makers,
    reviewers,
    alwaysDual,
    payee,
    amount,
    seal,
    request,
    templateRevision,
    previewDigest,
  } = cmd
  const next = run(
    'change',
    s,
    a,
    {
      action,
      id,
      draft,
      provider,
      makers,
      reviewers,
      alwaysDual,
      payee,
      amount,
      seal,
      request,
      templateRevision,
      previewDigest,
    },
    now,
    proof,
  )
  return next.revision === s.revision ? s : next
}
