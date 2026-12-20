export class Ledger {
  constructor(ctx) { this.storage = ctx.storage }
  async fetch(request) {
    if(request.url==="http://ledger/snapshot") {
      const rows=await this.storage.list({limit:40})
      return Response.json({entries:[...rows].map(([key,value])=>({key,value}))})
    }
    const {key, value, rows} = await request.json()
    const result = await this.storage.transaction(async tx => {
      const previous = await tx.get(key)
      if (!rows.length) return previous ?? ''
      if (previous !== undefined) return previous === value ? 'duplicate' : 'conflict'
      for (const row of rows) if ((await tx.get(row)) !== undefined) return "conflict"
      for (const row of rows) await tx.put(row, value)
      return 'created'
    })
    return new Response(result)
  }
}
export default {fetch() {return new Response(null,{status:404})}}
