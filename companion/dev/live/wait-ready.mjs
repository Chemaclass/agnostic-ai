// Waits for the harness to answer, then records the agnostic-ai serve it
// started. Usage: node wait-ready.mjs <harness-pid>   (env from env.sh)
import { execFileSync } from 'node:child_process'
import fs from 'node:fs'

const harness = Number(process.argv[2])
const base = `http://${process.env.E2ELIVE_ADDR}`
// A harness that exited stays a zombie until its parent reaps it, so kill -0 would still pass.
const alive = () => {
  try {
    return !execFileSync('ps', ['-p', String(harness), '-o', 'stat='], { encoding: 'utf8' }).trim().startsWith('Z')
  } catch {
    return false
  }
}
const sleep = (ms) => new Promise((resolve) => setTimeout(resolve, ms))
const fail = (message) => {
  console.error(`the harness ${message}; see ${process.env.COMPANION_LIVE_DIR}/state/harness.log`)
  process.exit(1)
}

for (let waited = 0; waited < 60_000; waited += 250) {
  if (!alive()) fail('exited')
  try {
    const state = await (await fetch(`${base}/dev/state`)).json()
    if (state.harnessPid === harness && state.serverPid) {
      fs.appendFileSync(process.env.E2ELIVE_PIDS, `${state.serverPid} ${process.env.AGNOSTIC_AI_BIN} serve --global\n`)
      process.exit(0)
    }
  } catch {}
  await sleep(250)
}
fail('did not start the server in 60 seconds')
