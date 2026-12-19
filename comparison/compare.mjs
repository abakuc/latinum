// The historical model is loaded exclusively by the differential test.
import assert from 'node:assert/strict'
import * as legacy from './legacy.mjs'
import * as current from './domain.mjs'
export const day = current.day
function compare(op) {
  return (...args) => {
    let expected
    try {
      expected = legacy[op](...args)
    } catch (err) {
      assert.match(err.message, /^refused$/)
      assert.throws(() => current[op](...args), /^Error: refused$/)
      throw err
    }
    const actual = current[op](...args)
    assert.deepEqual(actual, expected)
    return actual
  }
}
export const initial = compare('initial')
export const change = compare('change')
export const view = compare('view')
