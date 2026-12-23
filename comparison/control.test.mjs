// Guarded control-plane writes raced on PostgreSQL (specs/postgres/README.md).
// Runs only where local/profile.sh provides the postgres profile's socket. Each
// case also runs the unguarded statement as a negative control, which must let
// the fault through, so the guard rather than timing makes the difference.
import test from 'node:test'
import assert from 'node:assert/strict'
import { mkdtempSync, chmodSync, rmSync } from 'node:fs'
import { tmpdir } from 'node:os'
import { join } from 'node:path'
import { openControl, statements } from './control.mjs'

const skip = !process.env.LATINUM_CONTROL_SOCKET && 'requires the postgres profile socket'

async function fresh(t) {
  const home = mkdtempSync(join(tmpdir(), 'latinum-control-'))
  chmodSync(home, 0o700)
  const control = await openControl(home)
  t.after(async () => {
    await control.close()
    rmSync(home, { recursive: true, force: true })
  })
  return control
}

const race = async (n, fn) =>
  (await Promise.allSettled(Array.from({ length: n }, (_, i) => fn(i)))).filter(
    r => r.status === 'fulfilled' && r.value,
  ).length

test('an invitation is redeemed at most once under concurrency', { skip }, async t => {
  const control = await fresh(t)
  const now = Date.now()
  await control.run('INSERT INTO users(name,invitation,expires) VALUES(?,?,?)', 'north/ana', 'digest', now + 60000)
  const redeem = i =>
    control.atomic(async tx => (await tx.run(statements.redeem, 'cred' + i, 'key', 0, 'north/ana', 'digest', now)).changes === 1)
  assert.equal(await race(8, redeem), 1)
  const row = await control.get('SELECT invitation,credential FROM users WHERE name=?', 'north/ana')
  assert.equal(row.invitation, null)
  assert.match(row.credential, /^cred[0-7]$/)
  // An expired invitation is refused.
  await control.run('INSERT INTO users(name,invitation,expires) VALUES(?,?,?)', 'north/bo', 'digest', now - 1)
  assert.equal((await control.run(statements.redeem, 'c', 'k', 0, 'north/bo', 'digest', now)).changes, 0)
  // Negative control: without the invitation guard every redemption succeeds.
  await control.run('INSERT INTO users(name,invitation,expires) VALUES(?,?,?)', 'north/cy', 'digest', now + 60000)
  const unguarded = i =>
    control.run('UPDATE users SET invitation=NULL,credential=? WHERE name=?', 'free' + i, 'north/cy').then(r => r.changes === 1)
  assert.ok((await race(8, unguarded)) > 1)
})

test('a signature counter advances once per observed value', { skip }, async t => {
  const control = await fresh(t)
  await control.run('INSERT INTO users(name,credential,key,counter) VALUES(?,?,?,?)', 'north/ana', 'cred', 'key', 4)
  const advance = i => control.run(statements.counter, 5 + i, 'north/ana', 'cred', 4).then(r => r.changes === 1)
  assert.equal(await race(8, advance), 1)
  const { counter } = await control.get('SELECT counter FROM users WHERE name=?', 'north/ana')
  assert.ok(counter >= 5 && counter <= 12)
  // A replay of the old value no longer matches.
  assert.equal((await control.run(statements.counter, 4, 'north/ana', 'cred', 4)).changes, 0)
  // Negative control: without the expected-value guard every writer succeeds.
  const unguarded = i => control.run('UPDATE users SET counter=? WHERE name=?', 20 + i, 'north/ana').then(r => r.changes === 1)
  assert.ok((await race(8, unguarded)) > 1)
})

test('event versions per scope are unique and strictly ordered', { skip }, async t => {
  const control = await fresh(t)
  const append = version => control.atomic(tx => tx.append('north/gbp', version, '{}')).then(() => true)
  assert.equal(await append(1), true)
  assert.equal(await race(8, () => append(2)), 1)
  await assert.rejects(append(4), /out of order/)
  await assert.rejects(append(2))
  assert.equal(await append(3), true)
  // Another scope keeps its own sequence.
  await assert.rejects(control.atomic(tx => tx.append('south/gbp', 2, '{}')), /out of order/)
  const rows = await control.all('SELECT version FROM events WHERE scope=? ORDER BY version', 'north/gbp')
  assert.deepEqual(rows.map(r => r.version), [1, 2, 3])
  // Negative control: a plain insert accepts a gap.
  await control.run('INSERT INTO events VALUES(?,?,?)', 'north/gbp', 9, '{}')
  assert.equal((await control.get('SELECT max(version) AS v FROM events WHERE scope=?', 'north/gbp')).v, 9)
})
