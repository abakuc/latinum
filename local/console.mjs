// Render the effective roles from the same pinned directory as the CI fixture.
// This offline page exports proposed configuration only.
import { readFileSync, writeFileSync } from 'node:fs'
import { directory } from './login.mjs'
import { resolve } from '../conformance/authority/fixture.mjs'
import assert from 'node:assert/strict'
const file = p => readFileSync(new URL(p, import.meta.url), 'utf8')
const people = Object.entries(directory.people)
const options = ['review', 'create', 'disabled']
const previews = []
for (const operations of options)
  for (const treasury of options) {
    const mapping = [
      { group: 'operations', role: operations },
      { group: 'treasury', role: treasury },
    ]
    const d = {
      ...directory,
      now: 0,
      mappings: mapping
        .filter(x => x.role !== 'disabled')
        .map(x => ({ ...x, connector: directory.connector })),
      members: people.map(([person, x]) => ({
        person,
        grants: x.grants,
        human: true,
        active: true,
        tenant: directory.tenant,
        ledger: directory.ledger,
      })),
      links: people.map(([person, x]) => ({ person, connector: directory.connector, sub: x.sub })),
    }
    const roles = people.map(([person, x]) => {
      const { attrs } = resolve(d, {
        verified: true,
        expires: 1,
        generation: d.generation,
        issuer: d.issuer,
        tenant: d.tenant,
        connector: d.connector,
        sub: x.sub,
        groups: x.groups,
      })
      return { person, maker: attrs.maker, checker: attrs.checker }
    })
    previews.push({
      operations,
      treasury,
      roles,
      viable: roles.some(m => m.maker && roles.some(c => c.person !== m.person && c.checker)),
      draft: {
        ...directory,
        generation: directory.generation + 1,
        mapping: mapping.filter(x => x.role !== 'disabled'),
      },
    })
  }
assert.equal(previews.length, 9)
assert.equal(previews.filter(x => x.viable).length, 1)
const html = file('console.html').replace('/*PREVIEWS*/', () =>
  JSON.stringify(previews).replaceAll('<', '\\u003c'),
)
writeFileSync(process.argv[2], html, { flag: 'wx' })
