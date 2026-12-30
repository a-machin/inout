// Runs the mod's own watcher (watch.ts, beside this file) as Claude Code would,
// against the inout named by INOUT_BIN. It reads "start" and "end" (of a turn) on
// stdin, and prints "gave <text>" for each prompt Claude would be given. After the
// session, "stream" has it stand in for a Claude that can stream over a socket.
import { spawn } from 'node:child_process'
import { request } from 'node:http'
import { createInterface } from 'node:readline'
import { Turn, watchLoop } from './watch.ts'

const start = ([, ...args]) => spawn(process.env.INOUT_BIN, args, { stdio: ['ignore', 'pipe', 'pipe'] })

const $ = {
  clock: {
    now: async () => Date.now(),
    sleep: (ms, { signal } = {}) =>
      new Promise((resolve, reject) => {
        const t = setTimeout(resolve, ms)
        signal?.addEventListener('abort', () => {
          clearTimeout(t)
          reject(signal.reason)
        })
      }),
  },
  http: {
    stream: async function* (url, { socketPath }) {
      if (process.argv[3] !== 'stream') throw new Error('this Claude cannot stream')
      const res = await new Promise((resolve, reject) => request(url, { socketPath, agent: false }, resolve).on('error', reject).end())
      res.setEncoding('utf8')
      for await (const text of res) yield { text }
      return { status: res.statusCode }
    },
  },
  prompt: {
    submit: async ({ text }) => {
      console.log('gave ' + text)
      return { text }
    },
  },
  process: {
    run: argv =>
      new Promise((resolve, reject) => {
        const p = start(argv)
        let stdout = ''
        p.stdout.on('data', b => (stdout += b))
        p.on('error', reject)
        p.on('close', exitCode => resolve({ exitCode, stdout }))
      }),
    spawn: async function* ({ argv }) {
      const p = start(argv)
      const code = new Promise(resolve => p.on('close', resolve))
      for await (const b of p.stdout) yield { stream: 'stdout', text: String(b) }
      return { code: await code }
    },
  },
}

const turn = new Turn()
createInterface({ input: process.stdin })
  .on('line', l => {
    if (l === 'start') turn.started()
    else turn.ended()
    console.log(l + 'ed')
  })
  .on('close', () => process.exit(0))
void watchLoop($, process.argv[2], turn, new AbortController().signal, { socket: process.env.INOUT_SOCKET, tab: process.env.INOUT_TAB_ID })
