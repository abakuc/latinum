// Single-tenant fixture. Each write set is immutable. The first record is the
// conditional receipt. Side records commit in the same storage transaction.
import { createServer } from 'node:http'
import { readFileSync } from 'node:fs'
import { Miniflare } from 'miniflare'
import { Firestore } from '@google-cloud/firestore'
import { DynamoDBClient, CreateTableCommand, GetItemCommand, TransactWriteItemsCommand } from '@aws-sdk/client-dynamodb'

// Empty rows request a read-only lookup. Missing records return the empty string.
type Commit = (key:string, value:string, rows:string[]) => Promise<string>
const classify = (previous:string,value:string) => previous === value ? 'duplicate' : 'conflict'

async function aws():Promise<Commit> {
  const db = new DynamoDBClient({endpoint:'http://127.0.0.1:4566',region:'us-east-1',
    credentials:{accessKeyId:'test',secretAccessKey:'test'},maxAttempts:1})
  const TableName = 'latinum'
  await db.send(new CreateTableCommand({TableName, BillingMode:'PAY_PER_REQUEST',
    KeySchema:[{AttributeName:'id',KeyType:'HASH'}], AttributeDefinitions:[{AttributeName:'id',AttributeType:'S'}]}))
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
  return (key,value,rows) => db.runTransaction(async tx=>{
    const receipt=await tx.get(table.doc(key))
    if (!rows.length) return receipt.exists ? receipt.get('payload') : ''
    if (receipt.exists) return classify(receipt.get('payload'),value)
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
  return async (key,value,rows)=>{
    const r=await ledger.fetch('http://ledger/commit',{method:'POST',body:JSON.stringify({key,value,rows})})
    if (!r.ok) throw Error('durable transaction failed')
    return r.text()
  }
}

const profile=process.argv[2]
const selected=({aws,gcp,cloudflare} as const)[profile]
if(!['aws','gcp','cloudflare'].includes(profile)) throw Error('unsupported profile')
const commit=await selected()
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
    const [key,value]=JSON.parse(body)
    if(typeof key!=='string'||typeof value!=='string'||(!lookup && !value)||!/^[a-z0-9_-]{1,128}$/.test(key)) throw Error('invalid record')
    if (lookup) return res.end(await commit(key,'',[]))
    const rows=[key,'audit-'+key]
    if(key==='posted') rows.push('outbox-'+key)
    if(key.startsWith('projection-')) rows.push('inbox-'+key)
    res.end(await commit(key,value,rows))
  }catch(error){console.error(error);res.writeHead(500).end('store failure')}
}).listen(8888,'127.0.0.1')
