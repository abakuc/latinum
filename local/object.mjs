export class Ledger {
  constructor(ctx) { this.storage = ctx.storage }
  async fetch(request) {
    const {key, value, rows} = await request.json()
    const result = await this.storage.transaction(async tx => {
      const previous = await tx.get(key)
      if (!rows.length) return previous ?? ''
      if (previous !== undefined) return previous === value ? 'duplicate' : 'conflict'
      for (const row of rows) await tx.put(row, value)
      return 'created'
    })
    return new Response(result)
  }
}
export default {fetch() {return new Response(null,{status:404})}}
