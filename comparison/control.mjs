// Control-plane storage for the gateway: identity, approvals and workspace state.
// SQLite in queue.db on every profile except postgres, where the same tables live
// in one PostgreSQL schema per private directory (specs/postgres/README.md).
// The SQL keeps SQLite's placeholders; the PostgreSQL adapter numbers them.
import { DatabaseSync } from 'node:sqlite'
import { lstatSync, readFileSync, writeFileSync, statSync } from 'node:fs'
import { dirname, isAbsolute, join } from 'node:path'
import { randomBytes } from 'node:crypto'

const SCHEMA = /^control_[a-f0-9]{32}$/

// Guarded single-row changes (specs/postgres/README.md, isolation table). Each
// returns true only when exactly one row changed.
export const statements = {
  redeem:
    'UPDATE users SET invitation=NULL,credential=?,key=?,counter=? WHERE name=? AND invitation=? AND expires>?',
  counter: 'UPDATE users SET counter=? WHERE name=? AND credential=? AND counter=?',
}

function sqlite(home) {
  const database = new DatabaseSync(join(home, 'queue.db'))
  database.exec(`
 PRAGMA busy_timeout=5000;
 PRAGMA journal_mode=WAL;
 PRAGMA synchronous=FULL;
 CREATE TABLE IF NOT EXISTS events(scope TEXT,version INTEGER,body TEXT NOT NULL,PRIMARY KEY(scope,version));
 CREATE TABLE IF NOT EXISTS observations(scope TEXT NOT NULL,body TEXT NOT NULL);
 CREATE TABLE IF NOT EXISTS directory(id INTEGER PRIMARY KEY CHECK(id=1), body TEXT NOT NULL);
 CREATE TABLE IF NOT EXISTS users(name TEXT PRIMARY KEY,invitation TEXT,expires INTEGER,credential TEXT UNIQUE,key TEXT,counter INTEGER);
`)
  const tx = {
    get: async (sql, ...values) => database.prepare(sql).get(...values),
    all: async (sql, ...values) => database.prepare(sql).all(...values),
    run: async (sql, ...values) => ({ changes: Number(database.prepare(sql).run(...values).changes) }),
    append: async (scope, version, body) =>
      database.prepare('INSERT INTO events VALUES(?,?,?)').run(scope, version, body),
    observations: async scope =>
      database.prepare('SELECT body FROM observations WHERE scope=? ORDER BY rowid DESC').all(scope),
  }
  return {
    ...tx,
    // The body runs only SQLite calls, which complete synchronously, so no other
    // request interleaves inside BEGIN IMMEDIATE.
    async atomic(fn) {
      database.exec('BEGIN IMMEDIATE')
      try {
        const result = await fn(tx)
        database.exec('COMMIT')
        return result
      } catch (error) {
        database.exec('ROLLBACK')
        throw error
      }
    },
  }
}

// Only a unix socket inside the run's private work directory is accepted, so no
// configured or remote server can be reached.
function socketDirectory(path) {
  if (!isAbsolute(path)) throw Error('control socket must be absolute')
  const uid = process.getuid()
  const dir = lstatSync(path)
  const parent = statSync(dirname(path))
  if (!dir.isDirectory() || dir.uid !== uid || parent.uid !== uid || parent.mode & 0o077)
    throw Error('control socket must be in a private directory')
  return path
}

// One schema per private directory: a fresh directory starts a fresh control plane.
function schemaFor(home) {
  const file = join(home, 'control-schema')
  let name
  try {
    name = readFileSync(file, 'utf8')
  } catch {
    name = 'control_' + randomBytes(16).toString('hex')
    writeFileSync(file, name, { flag: 'wx', mode: 0o600 })
  }
  if (!SCHEMA.test(name)) throw Error('invalid control schema')
  return name
}

async function postgres(home, socket) {
  const { default: pg } = await import('pg')
  const schema = schemaFor(home)
  const bigint = pg.types.builtins.INT8
  const pool = new pg.Pool({
    host: socketDirectory(socket),
    port: 5432,
    user: 'fixture',
    password: 'fixture',
    database: 'latinum',
    max: 4,
    connectionTimeoutMillis: 5000,
    statement_timeout: 5000,
    options: '-c search_path=' + schema,
    types: { getTypeParser: (oid, format) => (oid === bigint ? Number : pg.types.getTypeParser(oid, format)) },
  })
  pool.on('error', () => {})
  // Acknowledge only durable commits: refuse a server that relaxes them.
  for (const [name, expected] of [
    ['fsync', 'on'],
    ['full_page_writes', 'on'],
    ['synchronous_commit', 'on'],
    ['default_transaction_isolation', 'read committed'],
  ]) {
    const { rows } = await pool.query('SELECT current_setting($1) AS v', [name])
    if (rows[0].v !== expected) throw Error('postgres ' + name + ' must be ' + expected)
  }
  await pool.query(`CREATE SCHEMA IF NOT EXISTS ${schema}`)
  await pool.query(`
 CREATE TABLE IF NOT EXISTS events(scope text NOT NULL,version bigint NOT NULL,body text NOT NULL,PRIMARY KEY(scope,version));
 CREATE TABLE IF NOT EXISTS observations(seq bigserial PRIMARY KEY,scope text NOT NULL,body text NOT NULL);
 CREATE TABLE IF NOT EXISTS directory(id integer PRIMARY KEY CHECK(id=1),body text NOT NULL);
 CREATE TABLE IF NOT EXISTS users(name text PRIMARY KEY,invitation text,expires bigint,credential text UNIQUE,key text,counter bigint);
`)
  const numbered = sql => {
    let n = 0
    return sql.replace(/\?/g, () => '$' + ++n)
  }
  const over = client => ({
    get: async (sql, ...values) => (await client.query(numbered(sql), values)).rows[0],
    all: async (sql, ...values) => (await client.query(numbered(sql), values)).rows,
    run: async (sql, ...values) => ({ changes: (await client.query(numbered(sql), values)).rowCount }),
    // Versions per scope are unique and strictly ordered: only max+1 is accepted.
    append: async (scope, version, body) => {
      const r = await client.query(
        'INSERT INTO events(scope,version,body) SELECT $1,$2,$3 WHERE $2=(SELECT coalesce(max(version),0)+1 FROM events WHERE scope=$1)',
        [scope, version, body],
      )
      if (r.rowCount !== 1) throw Error('event out of order')
    },
    observations: async scope =>
      (await client.query('SELECT body FROM observations WHERE scope=$1 ORDER BY seq DESC', [scope])).rows,
  })
  return {
    ...over(pool),
    // READ COMMITTED by default. serializable is the fallback for a
    // read-modify-write that spans rows; it retries a bounded number of times.
    async atomic(fn, { serializable = false } = {}) {
      for (let attempt = 0; ; attempt++) {
        const client = await pool.connect()
        try {
          await client.query(serializable ? 'BEGIN ISOLATION LEVEL SERIALIZABLE' : 'BEGIN')
          const result = await fn(over(client))
          await client.query('COMMIT')
          return result
        } catch (error) {
          await client.query('ROLLBACK').catch(() => {})
          if (!(serializable && error?.code === '40001' && attempt < 3)) throw error
        } finally {
          client.release()
        }
      }
    },
    close: () => pool.end(),
  }
}

export async function openControl(home) {
  const socket = process.env.LATINUM_CONTROL_SOCKET
  return socket ? postgres(home, socket) : sqlite(home)
}
