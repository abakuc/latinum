// The desktop executable fixes its own arguments, so inject the Playwright
// control pipe only in a disposable test browser on a private PATH.
const fs = require('node:fs')
const { join } = require('node:path')
const { chromium } = require('playwright-core')
const assert = require('node:assert/strict')
module.exports = async function windowTest(home) {
  const executablePath = process.env.LATINUM_TEST_DESKTOP
  const profile = join(home, 'window')
  fs.mkdirSync(profile, { mode: 0o700 })
  const shim = join(home, 'google-chrome')
  fs.writeFileSync(
    shim,
    `#!/bin/sh
set -eu
test "$1" = "--user-data-dir=$LATINUM_DESKTOP_PROFILE"
test "$6" = "--app=http://localhost:8791/"
test "$#" = 6
exec "$TEST_CHROME" "$@" --remote-debugging-pipe --headless --disable-gpu --no-sandbox
`,
    { mode: 0o700 },
  )
  const context = await chromium.launchPersistentContext(profile, {
    executablePath,
    timeout: 20000,
    env: {
      ...process.env,
      PATH: home + ':' + process.env.PATH,
      LATINUM_DESKTOP_PROFILE: profile,
      TEST_CHROME: process.env.CHROME_BIN || chromium.executablePath(),
    },
    viewport: { width: 1440, height: 940 },
  })
  const page = context.pages()[0] ?? (await context.waitForEvent('page'))
  await page.waitForURL('http://localhost:8791/', { timeout: 10000 })
  assert.equal(await page.title(), 'Latinum · Ledger')
  return page
}
