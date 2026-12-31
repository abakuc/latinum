import { exercise } from "./comparison/providers.mjs"
import { approve } from "./local/approval.mjs"
// Single-tenant fixture. Each write set is immutable. The first record is the
// conditional receipt. Side records commit in the same storage transaction.
import { createServer } from 'node:http'
import { readFileSync } from 'node:fs'
import { Miniflare } from 'miniflare'
import { Firestore } from '@google-cloud/firestore'
import pg from "pg"
import { DynamoDBClient, CreateTableCommand, ScanCommand, GetItemCommand, TransactWriteItemsCommand } from '@aws-sdk/client-dynamodb'

// Empty rows request a read-only lookup. Missing records return the empty string.
let snapshot:()=>Promise<unknown>
type Commit = (key:string, value:string, rows:string[]) => Promise<string>
const classify = (previous:string,value:string) => previous === value ? 'duplicate' : 'conflict'

async function aws():Promise<Commit> {
  const db = new DynamoDBClient({endpoint:'http://127.0.0.1:4566',region:'us-east-1',
    credentials:{accessKeyId:'test',secretAccessKey:'test'},maxAttempts:1})
  const TableName = 'latinum'
  try {
  await db.send(new CreateTableCommand({TableName, BillingMode:'PAY_PER_REQUEST',
    KeySchema:[{AttributeName:'id',KeyType:'HASH'}], AttributeDefinitions:[{AttributeName:'id',AttributeType:'S'}]}))
  } catch (error) {
    if (process.env.LATINUM_CONSUMER !== '1' || !(error instanceof Error) || error.name !== 'ResourceInUseException') throw error
  }
  snapshot=async()=>{
    const {Items,Count,ScannedCount,LastEvaluatedKey}=await db.send(new ScanCommand({TableName,ConsistentRead:true,Limit:40}))
    if(LastEvaluatedKey)throw Error("incomplete snapshot")
    return {Items,Count,ScannedCount}
  }
  return async (key,value,rows) => {
    if (!rows.length) {
      const {Item}=await db.send(new GetItemCommand({TableName,Key:{id:{S:key}},ConsistentRead:true}))
      return Item?.payload?.S ?? ''
    }
    try {
      await db.send(new TransactWriteItemsCommand({TransactItems:rows.map(id=>({Put:{
        TableName, Item:{id:{S:id},payload:{S:value}},ConditionExpression:'attribute_not_exists(id)'}}))}))
      return 'created'
    } catch(error) {
      const {Item} = await db.send(new GetItemCommand({TableName,Key:{id:{S:key}},ConsistentRead:true}))
      if (!Item?.payload?.S) throw error
      return classify(Item.payload.S,value)
    }
  }
}

async function gcp():Promise<Commit> {
  process.env.FIRESTORE_EMULATOR_HOST='127.0.0.1:4588'
  const db = new Firestore({projectId:'demo-latinum'})
  const table = db.collection('ledger')
  snapshot=async()=>({documents:(await table.limit(40).get()).docs.map(doc=>({
    name:"projects/demo-latinum/databases/(default)/documents/ledger/"+doc.id,
    fields:{payload:{stringValue:doc.get("payload")}},createTime:doc.createTime.toDate().toISOString(),updateTime:doc.updateTime.toDate().toISOString()
  }))})
  return (key,value,rows) => db.runTransaction(async tx=>{
    const receipt=await tx.get(table.doc(key))
    if (!rows.length) return receipt.exists ? receipt.get('payload') : ''
    if (receipt.exists) return classify(receipt.get('payload'),value)
    if (key.startsWith("reg-intent-")) {
      for (const id of rows.slice(1)) if ((await tx.get(table.doc(id))).exists) return "conflict"
    }
    for(const row of rows) tx.create(table.doc(row),{payload:value})
    return 'created'
  })
}

async function cloudflare():Promise<Commit> {
  const mf = new Miniflare({
    host:'127.0.0.1',
    cf:false,
    telemetry:{enabled:false},
    enableDevRegistry:false,
    resourcePersistencePath:'/tmp/latinum-do',
    workers:[{
      config:{
        name:'fixture',
        compatibilityDate:'2026-01-01',
        manifest:{
          mainModule:'object.mjs',
          modulesRoot:'/app',
          modules:{'object.mjs':{type:'esm',contents:readFileSync('/app/object.mjs','utf8')}}
        },
        env:{LEDGER:{type:'durable-object',worker:'fixture',exportName:'Ledger'}},
        exports:{Ledger:{type:'durable-object',storage:'sqlite'}}
      }
    }]
  })
  const ns=await mf.getDurableObjectNamespace('LEDGER')
  const ledger=ns.get(ns.idFromName('synthetic-gbp'))
  snapshot=async()=>{
    const response=await ledger.fetch("http://ledger/snapshot")
    if(!response.ok)throw Error("snapshot failed")
    return response.json()
  }
  return async (key,value,rows)=>{
    const r=await ledger.fetch('http://ledger/commit',{method:'POST',body:JSON.stringify({key,value,rows})})
    if (!r.ok) throw Error('durable transaction failed')
    return r.text()
  }
}
// One PostgreSQL schema holds the provider-store records (specs/postgres/README.md).
// Insert-only under READ COMMITTED: the primary key serialises two inserts of one
// key, and the loser reads the winner's committed value back. No row is updated.
async function postgres():Promise<Commit> {
  const pool = new pg.Pool({host:'127.0.0.1',port:5432,user:'fixture',password:'fixture',database:'latinum',
    max:4,connectionTimeoutMillis:2000,statement_timeout:5000})
  let ready=false
  for (let i=0;i<60 && !ready;i++) {
    try { await pool.query('SELECT 1'); ready=true } catch { await new Promise(r=>setTimeout(r,1000)) }
  }
  if (!ready) throw Error('postgres unavailable')
  // Acknowledge only durable commits: refuse a server that relaxes them.
  for (const [name,expected] of [['fsync','on'],['full_page_writes','on'],['synchronous_commit','on'],['default_transaction_isolation','read committed']]) {
    const {rows:[row]}=await pool.query('SELECT current_setting($1) AS v',[name])
    if (row.v!==expected) throw Error('postgres '+name+' must be '+expected)
  }
  await pool.query('CREATE SCHEMA IF NOT EXISTS store')
  await pool.query('CREATE TABLE IF NOT EXISTS store.records(id text PRIMARY KEY, payload text NOT NULL)')
  snapshot=async()=>{
    const {rows}=await pool.query('SELECT id,payload FROM store.records ORDER BY id LIMIT 41')
    if(rows.length>40)throw Error("incomplete snapshot")
    return {rows,count:rows.length}
  }
  return async (key,value,rows) => {
    if (!rows.length) {
      const {rows:[found]}=await pool.query('SELECT payload FROM store.records WHERE id=$1',[key])
      return found?.payload ?? ''
    }
    const client=await pool.connect()
    try {
      await client.query('BEGIN ISOLATION LEVEL READ COMMITTED')
      const receipt=await client.query('INSERT INTO store.records(id,payload) VALUES($1,$2) ON CONFLICT DO NOTHING RETURNING id',[key,value])
      if (receipt.rowCount!==1) {
        const {rows:[found]}=await client.query('SELECT payload FROM store.records WHERE id=$1',[key])
        await client.query('ROLLBACK')
        if (found===undefined) throw Error('receipt vanished')
        return classify(found.payload,value)
      }
      const side=rows.slice(1)
      if (side.length) {
        const inserted=await client.query('INSERT INTO store.records(id,payload) SELECT unnest($1::text[]),$2 ON CONFLICT DO NOTHING RETURNING id',[side,value])
        if (inserted.rowCount!==side.length) {
          await client.query('ROLLBACK')
          return 'conflict'
        }
      }
      await client.query('COMMIT')
      return 'created'
    } catch(error) {
      await client.query('ROLLBACK').catch(()=>{})
      throw error
    } finally {
      client.release()
    }
  }
}


const profile=process.argv[2]
const selected=({aws,gcp,cloudflare,postgres} as const)[profile]
if(!['aws','gcp','cloudflare','postgres'].includes(profile)) throw Error('unsupported profile')
const commit=await selected()
// Store bootstrap exercises create-only fixtures. A warm adapter restart
// must leave both the fixture and all journal records intact.
const consumer=process.env.LATINUM_CONSUMER==='1'
const marker='consumer-bootstrap'
const prior=consumer ? await commit(marker,'',[]) : ''
if (prior && prior!==profile) throw Error('wrong consumer profile')
if (!prior) {
const receipt=await approve(commit)
console.log("authority", JSON.stringify(receipt))
console.log("authority-snapshot",JSON.stringify(await snapshot()))
await exercise(commit)
if(consumer && await commit(marker,profile,[marker]) !== "created") throw Error("bootstrap conflict")
}
// Trial only: time a lookup as it is today and, on gcp, as an ordinary read.
if (consumer) {
  let plain:((k:string)=>Promise<unknown>)|undefined
  if (profile==='gcp') {
    const table=new Firestore({projectId:'demo-latinum'}).collection('ledger')
    plain=async k=>{const d=await table.doc(k).get();return d.exists?d.get('payload'):''}
  }
  const ways:[string,(k:string)=>Promise<unknown>][]=[['today',k=>commit(k,'',[])]]
  if (plain) ways.push(['plain',plain])
  const times:Record<string,number[]>={}
  for (let i=0;i<220;i++) for (const [name,read] of i%2?ways:[...ways].reverse()) for (const [what,k] of [['present',marker],['absent','probe-absent']]) {
    const at=performance.now()
    const v=await read(k)
    if ((what==='present')!==(v!=='')) throw Error('probe')
    if (i>=20) (times[name+'-'+what+'-single']??=[]).push(performance.now()-at)
  }
  for (let i=0;i<24;i++) for (const [name,read] of i%2?ways:[...ways].reverse()) {
    const at=performance.now()
    await Promise.all(Array.from({length:16},()=>read(marker)))
    if (i>=4) (times[name+'-present-16-together']??=[]).push(performance.now()-at)
  }
  for (const [name,v] of Object.entries(times)) {
    v.sort((a,b)=>a-b)
    console.log('PROBE '+JSON.stringify({profile,name,n:v.length,p50:+v[v.length>>1].toFixed(3),p95:+v[Math.floor(v.length*.95)].toFixed(3)}))
  }
}
createServer(async(req,res)=>{
  if(req.url==='/ready') return res.end('ready')
  const lookup=req.url==='/lookup'
  if((!lookup && req.url!=='/commit')||req.method!=='POST') return res.writeHead(404).end()
  try{
    let body=''
    for await(const part of req){
      body+=part
      if(body.length>16384) throw Error('oversize')
    }
    const [key,value,identity,slot]=JSON.parse(body)
    if(typeof key!=='string'||typeof value!=='string'||(!lookup && !value)||!/^[a-z0-9_-]{1,128}$/.test(key)) throw Error('invalid record')
    if (lookup) return res.end(await commit(key,'',[]))
    if (/^reg-(intent|pending|done)-[a-f0-9]{64}$/.test(key)) {
      const rows = [key]
      if (key.startsWith("reg-intent-")) {
        if (typeof identity !== "string" || !/^reg-id-[a-f0-9]{64}$/.test(identity)) throw Error("identity")
        rows.push(identity)
        if (slot) {
          if (typeof slot !== "string" || !/^reg-slot-[a-f0-9]{64}$/.test(slot)) throw Error("slot")
          rows.push(slot)
        }
      }
      return res.end(await commit(key,value,rows))
    }
    if(!/^(reserve|uncertain|posted|batch-[0-9]+|release-[0-9]+-[a-z0-9-]+|fixture-seed|projection-.+|quarantine-.+)$/.test(key))throw Error("reserved record")
    const rows=[key,'audit-'+key]
    if(key==='posted'||key.startsWith('batch-')||key.startsWith('release-')) rows.push('outbox-'+key)
    if(key.startsWith('projection-')) rows.push('inbox-'+key)
    res.end(await commit(key,value,rows))
  }catch(error){console.error(error);res.writeHead(500).end('store failure')}
}).listen(8888,'127.0.0.1')
