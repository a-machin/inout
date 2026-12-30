import { expect, test } from 'claude-code/testing'

import { FIRST_LINE_MS, FIRST_WAIT_MS, STREAM_TRIES, Turn, watchLoop } from './watch'

/** A stream or a process the mod opened, with the test's hands on what it gives. */
type Source = { kind: 'stream' | 'process'; what: any; init?: any; text: (t: string) => void; finish: (value?: unknown) => void; fail: () => void; left: boolean }

/** Lets everything that can go on without the test do so. */
async function settle(): Promise<void> {
  for (let i = 0; i < 60; i++) {
    await Promise.resolve()
  }
}

/**
 * Claude Code as the mod sees it. `opened` is each stream and process in order. A sleep ends when the
 * test says `pass(ms)`; `sleeps` has those going. `claims` is what was claimed, and `has` what InOut still has.
 */
function fake(options: { noStreams?: boolean; refuseStreams?: () => boolean } = {}) {
  const opened: Source[] = []
  const sleeps: { ms: number; wake: () => void }[] = []
  const gave: string[] = []
  const claims: string[] = []
  const has = new Map<string, string>()
  let now = 0
  function source(kind: Source['kind'], what: any, init?: any) {
    const queue: (() => Promise<any>)[] = []
    let waiting: ((next: Promise<any>) => void) | undefined
    const push = (step: () => Promise<any>) => {
      if (waiting) {
        waiting(step())
        waiting = undefined
      } else {
        queue.push(step)
      }
    }
    const s: Source = {
      kind,
      what,
      init,
      text: text => push(async () => ({ done: false, value: kind === 'stream' ? { text } : { stream: 'stdout', text } })),
      finish: value => push(async () => ({ done: true, value })),
      fail: () =>
        push(async () => {
          throw new Error('cannot connect')
        }),
      left: false,
    }
    opened.push(s)
    const stream = {
      next: () => (queue.length > 0 ? queue.shift()!() : new Promise(resolve => (waiting = resolve))),
      return: async () => {
        s.left = true
        return { done: true, value: undefined }
      },
    }
    return { s, stream }
  }
  const $: any = {
    clock: {
      now: async () => now,
      sleep: (ms: number, { signal }: { signal?: AbortSignal } = {}) =>
        new Promise<void>((resolve, reject) => {
          const one = { ms, wake: resolve }
          sleeps.push(one)
          signal?.addEventListener('abort', () => {
            sleeps.splice(sleeps.indexOf(one), 1)
            reject(new Error('aborted'))
          })
        }),
    },
    http: options.noStreams
      ? {}
      : {
          stream: (url: string, init: any) => {
            const { s, stream } = source('stream', url, init)
            if (options.refuseStreams?.()) {
              s.fail()
            }
            return stream
          },
        },
    process: {
      spawn: ({ argv }: any) => source('process', argv).stream,
      run: async (argv: string[]) => {
        if (argv[2] !== 'claim') {
          return { exitCode: 0, stdout: '' }
        }
        const id = argv.at(-1)!
        claims.push(id)
        const text = has.get(id)
        has.delete(id)
        return text === undefined ? { exitCode: 3, stdout: '' } : { exitCode: 0, stdout: JSON.stringify({ claimed: true, text }) }
      },
    },
    prompt: {
      submit: async ({ text }: any) => {
        gave.push(text)
        return { text }
      },
    },
  }
  const stop = new AbortController()
  const turn = new Turn()
  void watchLoop($, 's 1', turn, stop.signal, { socket: '/run/inout.sock', tab: 't&1' })
  return {
    opened,
    gave,
    claims,
    has,
    turn,
    stop,
    waits: () => sleeps.map(s => s.ms),
    last: () => opened.at(-1)!,
    kinds: () => opened.map(s => s.kind),
    later: (ms: number) => void (now += ms),
    /** Ends the sleep of `ms`, which must be going. */
    pass: async (ms: number) => {
      const i = sleeps.findIndex(s => s.ms === ms)
      expect(i >= 0).toBe(true)
      now += ms
      sleeps.splice(i, 1)[0]!.wake()
      await settle()
    },
    say: async (s: Source, ...said: object[]) => {
      s.text(said.map(o => JSON.stringify(o) + '\n').join(''))
      await settle()
    },
  }
}

const watching = { watching: true }
const d = (id: string, text: string) => ({ id, plugin: 'decisions', text })

test('it listens on a stream over InOut\'s own socket, and runs no process', async () => {
  const f = fake()
  await settle()
  expect(f.kinds()).toEqual(['stream'])
  expect(f.last().what).toBe('http://inout/deliveries?tab=t%261&session=s%201')
  expect(f.last().init).toEqual({ socketPath: '/run/inout.sock.http', timeoutMs: 600_000 })
  f.has.set('a', 'one\ntwo')
  await f.say(f.last(), watching)
  expect(f.waits()).toEqual([])
  const line = JSON.stringify(d('a', 'one\ntwo')) + '\n'
  f.last().text(line.slice(0, 9))
  await settle()
  expect(f.gave).toEqual([])
  f.last().text(line.slice(9))
  await settle()
  expect(f.gave).toEqual(['one\ntwo'])
  expect(f.kinds()).toEqual(['stream'])
})

test('told to renew, it opens the next at once, and what both send is given once', async () => {
  const f = fake()
  await settle()
  f.turn.started()
  f.has.set('a', 'sent on both')
  await f.say(f.last(), watching, d('a', 'sent on both'))
  f.later(500_000)
  await f.say(f.last(), { end: 'renew' })
  expect(f.opened[0]!.left).toBe(true)
  expect(f.kinds()).toEqual(['stream', 'stream'])
  await f.say(f.last(), watching, d('a', 'sent on both'))
  expect(f.claims).toEqual([])
  f.turn.ended()
  await settle()
  expect(f.claims).toEqual(['a'])
  expect(f.gave).toEqual(['sent on both'])
})

test('told to renew as soon as it opened, it waits first', async () => {
  const f = fake()
  await settle()
  await f.say(f.last(), watching, d('a', 'too much for one stream'), { end: 'renew' })
  expect(f.kinds()).toEqual(['stream'])
  expect(f.waits()).toEqual([FIRST_WAIT_MS])
})

test('replaced by a newer watcher, it stops', async () => {
  const f = fake()
  await settle()
  await f.say(f.last(), watching, { end: 'replaced' })
  expect(f.kinds()).toEqual(['stream'])
  expect(f.waits()).toEqual([])
})

test('not the tab\'s session yet, it opens another later and runs no process', async () => {
  const f = fake()
  await settle()
  await f.say(f.last(), { end: 'not current' })
  await f.pass(2_000)
  await f.say(f.last(), { end: 'not current' })
  await f.pass(4_000)
  expect(f.kinds()).toEqual(['stream', 'stream', 'stream'])
})

test('refused, as when InOut asks the user which tab it is in, it tries again and runs no process', async () => {
  const f = fake()
  await settle()
  await f.say(f.last(), { end: 'refused', why: 'it is not in that tab' })
  await f.pass(2_000)
  await f.say(f.last(), { end: 'refused', why: 'it is not in that tab' })
  await f.pass(4_000)
  f.has.set('a', 'after a yes')
  await f.say(f.last(), watching, d('a', 'after a yes'))
  expect(f.gave).toEqual(['after a yes'])
  expect(f.kinds()).toEqual(['stream', 'stream', 'stream'])
})

test('a refusal does not count as a stream that worked, so the process runs as soon as the next is silent', async () => {
  const f = fake()
  await settle()
  await f.say(f.last(), { end: 'refused', why: 'its tab is not back yet' })
  await f.pass(2_000)
  await f.pass(FIRST_LINE_MS)
  expect(f.kinds()).toEqual(['stream', 'stream', 'process'])
})

test('with no stream to be had it runs the process, and tries a stream again when that ends', async () => {
  for (const how of ['cannot connect', 'an older InOut', 'silent', 'no streams in this Claude'] as const) {
    const f = fake({ noStreams: how === 'no streams in this Claude' })
    await settle()
    if (how === 'cannot connect') {
      f.last().fail()
    } else if (how === 'an older InOut') {
      f.last().finish({ status: 404 })
    } else if (how === 'silent') {
      await f.pass(FIRST_LINE_MS)
      expect(f.opened[0]!.left).toBe(true)
    }
    await settle()
    expect(f.last().kind).toBe('process')
    expect(f.last().what).toEqual(['inout', 'deliveries', 'watch', '--session', 's 1', '--claims'])
    f.has.set('a', 'by the process')
    await f.say(f.last(), d('a', 'by the process'))
    expect(f.gave).toEqual(['by the process'])
    const before = f.opened.length
    f.last().finish({ code: 0 })
    await settle()
    await f.pass(FIRST_WAIT_MS)
    expect(f.opened[before]!.kind).toBe(how === 'no streams in this Claude' ? 'process' : 'stream')
    f.stop.abort()
    await settle()
  }
})

test('InOut starting again is waited for, and only then is the process run', async () => {
  let away = false
  const f = fake({ refuseStreams: () => away })
  await settle()
  await f.say(f.last(), watching)
  away = true
  f.last().fail()
  await settle()
  let wait = FIRST_WAIT_MS
  for (let i = 0; i < STREAM_TRIES; i++) {
    await f.pass(wait)
    wait *= 2
    expect(f.kinds()).not.toContain('process')
  }
  await f.pass(wait)
  expect(f.last().kind).toBe('process')
})

test('back within those tries, it goes on by stream', async () => {
  let away = false
  const f = fake({ refuseStreams: () => away })
  await settle()
  await f.say(f.last(), watching)
  away = true
  f.last().fail()
  await settle()
  await f.pass(2_000)
  away = false
  await f.pass(4_000)
  f.has.set('a', 'after')
  await f.say(f.last(), watching, d('a', 'after'))
  expect(f.gave).toEqual(['after'])
  expect(f.kinds()).toEqual(['stream', 'stream', 'stream'])
})

test('the program put out by a stream that was given up on is not the end of it', async () => {
  const f = fake()
  await settle()
  await f.pass(FIRST_LINE_MS)
  expect(f.last().kind).toBe('process')
  f.last().finish({ code: 3 })
  await settle()
  await f.pass(FIRST_WAIT_MS)
  expect(f.kinds()).toEqual(['stream', 'process', 'stream'])
  // A second time it's another watcher that has the tab.
  await f.say(f.last(), watching, { end: 'replaced' })
  expect(f.waits()).toEqual([])
})

test('two that keep putting each other out do not go on for ever', async () => {
  const f = fake()
  await settle()
  for (let i = 0; i < 5; i++) {
    await f.pass(FIRST_LINE_MS)
    f.last().finish({ code: 3 })
    await settle()
    await f.pass(Math.min(FIRST_WAIT_MS * 2 ** i, 30_000))
  }
  await f.pass(FIRST_LINE_MS)
  f.last().finish({ code: 3 })
  await settle()
  expect(f.waits()).toEqual([])
})

test('one that goes silent is ended by Claude Code\'s limit, and what was missed comes on the next', async () => {
  const f = fake()
  await settle()
  await f.say(f.last(), watching)
  f.later(600_000)
  f.last().fail()
  await settle()
  await f.pass(FIRST_WAIT_MS)
  f.has.set('a', 'missed')
  await f.say(f.last(), watching, d('a', 'missed'))
  expect(f.gave).toEqual(['missed'])
  expect(f.kinds()).toEqual(['stream', 'stream'])
})

test('the session ending closes the stream and opens no other', async () => {
  const f = fake()
  await settle()
  await f.say(f.last(), watching)
  f.stop.abort()
  await settle()
  expect(f.last().left).toBe(true)
  expect(f.kinds()).toEqual(['stream'])
  expect(f.waits()).toEqual([])
})
