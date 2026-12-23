// Private synthetic identity bridge. Only the verified OIDC subject receives
// per-scope workload sessions. Do not forward an ID token to an API client.
import { login } from './local/login.mjs'
import { createHash, randomBytes } from 'node:crypto'
import { existsSync, readFileSync, writeFileSync, renameSync } from 'node:fs'

const n = Number(process.argv[2])
if(!Number.isInteger(n)||n<1||n>64)throw Error('invalid scope count')
const random = () => randomBytes(32).toString('hex')
const identity = await login('maker', random())
const issued = Date.now()
if (!identity.verified || identity.tenant !== 'synthetic' ||
    !identity.groups.includes('operations') || identity.expires*1000 <= issued) throw Error('identity refused')
// A request already in the writer queue may carry the preceding session.
// Retain its original expiry. Never rewrite the operator's current policy.
const sessions = {}
if (existsSync('/private/sessions.json')) {
  const previous=JSON.parse(readFileSync('/private/sessions.json'))
  for (const [key,s] of Object.entries(previous)) {
    if (s.expires>issued && s.active && s.generation===identity.generation &&
        s.subject===identity.sub && s.issuer===identity.issuer) sessions[key]=s
  }
}
const tokens = []
for (let i=1;i<=n;i++) {
  const token=random()
  tokens.push(token)
  sessions[createHash('sha256').update(token).digest('hex')]={
    subject:identity.sub,issuer:identity.issuer,audience:'latinum',
    tenant:'synthetic-'+i,role:'operations',id:random(),generation:identity.generation,
    issued,expires:identity.expires*1000,active:true
  }
}
function save(file,data) {
  writeFileSync('/private/'+file+'.tmp',JSON.stringify(data),{mode:0o600})
  renameSync('/private/'+file+'.tmp','/private/'+file)
}
if (!existsSync('/private/policy.json')) {
  save('policy.json',{revision:'local-1',generation:identity.generation,limit:'1000000000000',dual:false})
}
save('sessions.json',sessions)
save('tokens.json',tokens)
