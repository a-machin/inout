import { expect, mock, test } from 'claude-code/testing'

import { splitLines } from './watch'

type On = (event: string, hook: (...args: any[]) => any) => unknown

/** One `inout deliveries watch` the fake engine started: what it was run with, and the test's hands on its output. */
type Child = {
  argv: string[]
  /** Writes to its stdout. */
  write: (text: string) => void
  /** Ends it with this exit code. */
  exit: (code: number | null) => void
  /** True once the mod ended it rather than it exiting. */
  killed: boolean
  /** The mocked clock's time when it started. */
  at: number
}

type Submit = { text: string; resolve: (value: unknown) => void; reject: (err: Error) => void }

/** What was run, less its `--token` and that, which `tokens` has. */
function untoken(argv: string[], tokens: string[]): string[] {
  const i = argv.indexOf('--token')
  tokens.push(argv[i + 1]!)
  return argv.toSpliced(i, 2)
}

/** `claims` are the claims made, and `texts` what each `plugin/id` is claimed as: absent, it was taken back. */
type Seen = { children: Child[]; submits: Submit[]; runs: string[][]; heldAcks: (() => void)[]; claims: string[][]; claimTokens: string[]; ackTokens: string[]; texts: Map<string, string>; changed: Set<string> }

/**
 * A running `inout deliveries watch`: the test writes its lines and exits it; `return()` (the mod
 * leaving the stream, which the kit passes on by aborting the spawn hook's call) ends it as killed.
 */
function fakeChild(
  argv: readonly string[],
  at: number,
  written?: (text: string) => void,
): { child: Child; stream: { next: () => Promise<IteratorResult<unknown>>; return: (value?: unknown) => Promise<IteratorResult<unknown>> } } {
  type Step = IteratorResult<unknown>
  const queue: Step[] = []
  let waiting: ((step: Step) => void) | undefined
  let finished = false
  const push = (step: Step) => {
    if (finished) {
      return
    }
    if (step.done) {
      finished = true
    }
    if (waiting) {
      const wake = waiting
      waiting = undefined
      wake(step)
    } else {
      queue.push(step)
    }
  }
  const child: Child = {
    argv: [...argv],
    write: text => {
      written?.(text)
      push({ done: false, value: { stream: 'stdout', text } })
    },
    exit: code => push({ done: true, value: { code, signal: null } }),
    killed: false,
    at,
  }
  const stream = {
    next: () => {
      const step = queue.shift()
      if (step) {
        return Promise.resolve(step)
      }
      if (finished) {
        return Promise.resolve({ done: true, value: { code: null, signal: 'SIGTERM' } } as Step)
      }
      return new Promise<Step>(resolve => {
        waiting = resolve
      })
    },
    return: (value?: unknown) => {
      if (!finished) {
        child.killed = true
        push({ done: true, value: { code: null, signal: 'SIGTERM' } })
      }
      return Promise.resolve({ done: true, value } as Step)
    },
  }
  return { child, stream }
}

/**
 * Answers process.spawn with children the test drives, process.run (the ack) by recording it, and
 * prompt.submit with a promise the test settles.
 */
function engine(on: On, clock: { now: () => number }, options: { failingClaims?: number; exitAtOnce?: number | null; failingAcks?: number; spawnFails?: number; holdAcks?: boolean } = {}): Seen {
  const seen: Seen = { children: [], submits: [], runs: [], heldAcks: [], claims: [], claimTokens: [], ackTokens: [], texts: new Map(), changed: new Set() }
  // InOut has what it printed, until a test takes it back.
  const written = (text: string) => {
    for (const l of text.split('\n')) {
      try {
        const d = JSON.parse(l)
        seen.texts.set(`${d.plugin}/${d.id}`, d.text)
      } catch {
        // not a delivery
      }
    }
  }
  ;(on as any)('process.spawn', async function* (_$: any, e: any, next: any) {
    if ((options.spawnFails ?? 0) > 0) {
      options.spawnFails!--
      seen.children.push({ ...fakeChild(e.argv, clock.now()).child, killed: false })
      throw new Error('cannot start inout')
    }
    const { child, stream } = fakeChild(e.argv, clock.now(), written)
    seen.children.push(child)
    if (options.exitAtOnce !== undefined) {
      child.exit(options.exitAtOnce)
    }
    const signal: AbortSignal | undefined = next?.signal
    signal?.addEventListener('abort', () => void stream.return(), { once: true })
    try {
      for (;;) {
        const step = await stream.next()
        if (step.done) {
          return { value: step.value }
        }
        yield step.value
      }
    } finally {
      void stream.return()
    }
  })
  on('process.run', async (_: any, e: any) => {
    const argv: string[] = [...(e.argv ?? e)]
    const answer = (exitCode: number, stdout = '') => ({ value: { exitCode, stdout, stderr: '', isStdoutTruncated: false, isStderrTruncated: false } })
    if (argv[2] === 'claim') {
      seen.claims.push(untoken(argv, seen.claimTokens))
      if ((options.failingClaims ?? 0) > 0) {
        options.failingClaims!--
        return answer(1)
      }
      const key = `${argv[6]}/${argv.at(-1)}`
      const text = seen.texts.get(key)
      return text === undefined ? answer(3) : answer(0, JSON.stringify({ claimed: true, text, changed: seen.changed.has(key) || undefined }))
    }
    seen.runs.push(untoken(argv, seen.ackTokens))
    if (options.holdAcks) {
      await new Promise<void>(resolve => seen.heldAcks.push(resolve))
    }
    if ((options.failingAcks ?? 0) > 0) {
      options.failingAcks!--
      return { value: { exitCode: 1, stdout: '', stderr: 'cannot connect', isStdoutTruncated: false, isStderrTruncated: false } }
    }
    return { value: { exitCode: 0, stdout: '', stderr: '', isStdoutTruncated: false, isStderrTruncated: false } }
  })
  on('prompt.submit', (_: any, e: any) => {
    let resolve!: (value: unknown) => void
    let reject!: (err: Error) => void
    const settled = new Promise((res, rej) => {
      resolve = res
      reject = rej
    })
    seen.submits.push({ text: e.text, resolve, reject })
    return settled
  })
  mock.env(on as any, { INOUT_TAB_ID: '7' })
  on('session.id', () => ({ value: 's1' }))
  on('turn.start', (_: any, e: any) => ({ turnId: e.turnId }))
  on('turn.complete', () => ({ text: '' }))
  on('session.state', (_: any, e: any) => ({ status: e.status }))
  on('session.start', (_: any, e: any) => ({ cwd: e.cwd }))
  on('session.end', () => ({ sessionId: 's1' }))
  return seen
}

/** The session starting in an InOut tab, which starts the loop for s1. */
async function start($: any): Promise<void> {
  await $.session.start({ cwd: '/work', surface: 'terminal', isInteractive: true })
}

/** The session ending, which aborts the loop. */
async function end($: any): Promise<void> {
  await $.session.end({ reason: 'prompt_input_exit' })
}

const line = (id: string, text: string, plugin = 'decisions') => JSON.stringify({ id, plugin, text }) + '\n'
const WATCH = (session: string) => ['inout', 'deliveries', 'watch', '--session', session, '--claims']
const ack = (outcome: 'went' | 'back', id: string, plugin = 'decisions') => ['inout', 'deliveries', 'ack', '--plugin', plugin, `--${outcome}`, id]

test('splitLines joins pieces split mid-line and keeps the remainder', () => {
  const first = splitLines('', '{"id":"a"}\n{"id"')
  expect(first.lines).toEqual(['{"id":"a"}'])
  expect(first.rest).toBe('{"id"')
  const second = splitLines(first.rest, ':"b"}\n{"id":"c"}\n')
  expect(second.lines).toEqual(['{"id":"b"}', '{"id":"c"}'])
  expect(second.rest).toBe('')
})

test('a delivery is submitted and acked went once the submit settles', async ($, on) => {
  const clock = mock.clock(on)
  const seen = engine(on, clock)
  await start($)
  await clock.settle()
  expect(seen.children.map(c => c.argv)).toEqual([WATCH('s1')])

  seen.children[0]!.write(line('a', 'answer one'))
  await clock.settle()
  expect(seen.submits.map(s => s.text)).toEqual(['answer one'])
  expect(seen.runs).toEqual([])

  seen.submits[0]!.resolve({ text: 'answer one', origin: { kind: 'plugin', name: 'inout' } })
  await clock.settle()
  expect(seen.runs).toEqual([ack('went', 'a')])
  await end($)
  await clock.settle()
})

test('the ack uses the line\'s plugin', async ($, on) => {
  const clock = mock.clock(on)
  const seen = engine(on, clock)
  await start($)
  await clock.settle()
  seen.children[0]!.write(line('x', 'hi', 'other'))
  await clock.settle()
  seen.submits[0]!.resolve({ text: 'hi' })
  await clock.settle()
  expect(seen.runs).toEqual([ack('went', 'x', 'other')])
  await end($)
  await clock.settle()
})

test('a dropped submit is acked back', async ($, on) => {
  const clock = mock.clock(on)
  const seen = engine(on, clock)
  await start($)
  await clock.settle()
  seen.children[0]!.write(line('a', 'hi'))
  await clock.settle()
  seen.submits[0]!.resolve({ drop: 'stop' })
  await clock.settle()
  expect(seen.runs).toEqual([ack('back', 'a')])
  await end($)
  await clock.settle()
})

test('a failed submit is acked back', async ($, on) => {
  const clock = mock.clock(on)
  const seen = engine(on, clock)
  await start($)
  await clock.settle()
  seen.children[0]!.write(line('a', 'hi'))
  await clock.settle()
  seen.submits[0]!.reject(new Error('refused'))
  await clock.settle()
  expect(seen.runs).toEqual([ack('back', 'a')])
  await end($)
  await clock.settle()
})

test('two lines are both submitted without waiting for the first to settle', async ($, on) => {
  const clock = mock.clock(on)
  const seen = engine(on, clock)
  await start($)
  await clock.settle()
  seen.children[0]!.write(line('a', 'one') + line('b', 'two'))
  await clock.settle()
  expect(seen.submits.map(s => s.text)).toEqual(['one', 'two'])
  expect(seen.runs).toEqual([])

  seen.submits[1]!.resolve({ text: 'two' })
  seen.submits[0]!.resolve({ text: 'one' })
  await clock.settle()
  expect(seen.runs).toEqual([ack('went', 'b'), ack('went', 'a')])
  await end($)
  await clock.settle()
})

test('a line that is not a delivery is skipped and the next one still goes', async ($, on) => {
  const clock = mock.clock(on)
  const seen = engine(on, clock)
  await start($)
  await clock.settle()
  seen.children[0]!.write('not json\n' + line('b', 'two'))
  await clock.settle()
  expect(seen.submits.map(s => s.text)).toEqual(['two'])
  await end($)
  await clock.settle()
})

/** The gaps between one watcher's start and the next's. */
const gaps = (children: Child[]) => children.slice(1).map((c, i) => c.at - children[i]!.at)

test('it re-spawns when the watcher exits 1, waiting 2s, doubling to a 30s cap', async ($, on) => {
  const clock = mock.clock(on)
  const seen = engine(on, clock, { exitAtOnce: 1 })
  await start($)
  await clock.advance(1999)
  expect(seen.children).toHaveLength(1)
  await clock.advance(1)
  expect(seen.children).toHaveLength(2)
  await clock.advance(2000 + 4000 + 8000 + 16000 + 30000 + 30000)
  expect(gaps(seen.children)).toEqual([2000, 4000, 8000, 16000, 30000, 30000])
  expect(seen.children.every(c => c.argv.join(' ') === WATCH('s1').join(' '))).toBe(true)
  await end($)
  await clock.settle()
})

test('exit 0 (InOut going away) re-spawns with the same waits', async ($, on) => {
  const clock = mock.clock(on)
  const seen = engine(on, clock, { exitAtOnce: 0 })
  await start($)
  await clock.advance(2000 + 4000 + 8000)
  expect(gaps(seen.children)).toEqual([2000, 4000, 8000])
  await end($)
  await clock.settle()
})

test('exit 4 (session not current yet) retries with the same waits', async ($, on) => {
  const clock = mock.clock(on)
  const seen = engine(on, clock, { exitAtOnce: 4 })
  await start($)
  await clock.advance(2000 + 4000 + 8000)
  expect(gaps(seen.children)).toEqual([2000, 4000, 8000])
  await end($)
  await clock.settle()
})

test('a watcher that could not start is retried with the same waits', async ($, on) => {
  const clock = mock.clock(on)
  const seen = engine(on, clock, { exitAtOnce: null })
  await start($)
  await clock.advance(2000 + 4000)
  expect(gaps(seen.children)).toEqual([2000, 4000])
  await end($)
  await clock.settle()
})

test('exit 3 (replaced by a newer watcher) stops the loop', async ($, on) => {
  const clock = mock.clock(on)
  const seen = engine(on, clock, { exitAtOnce: 3 })
  await start($)
  await clock.advance(120_000)
  expect(seen.children).toHaveLength(1)
})

test('the wait goes back to 2s after a watcher delivered a line', async ($, on) => {
  const clock = mock.clock(on)
  const seen = engine(on, clock)
  await start($)
  await clock.settle()
  seen.children[0]!.exit(1)
  await clock.advance(2000)
  seen.children[1]!.exit(1)
  await clock.advance(4000)
  expect(seen.children).toHaveLength(3)
  seen.children[2]!.write(line('a', 'one'))
  await clock.settle()
  seen.children[2]!.exit(0)
  await clock.advance(2000)
  expect(gaps(seen.children)).toEqual([2000, 4000, 2000])
  await end($)
  await clock.settle()
})

test('the wait goes back to 2s after a watcher ran a while', { timeoutMs: 15_000 }, async ($, on) => {
  const clock = mock.clock(on)
  const seen = engine(on, clock)
  await start($)
  await clock.settle()
  seen.children[0]!.exit(1)
  await clock.advance(2000)
  seen.children[1]!.exit(1)
  await clock.advance(4000)
  expect(seen.children).toHaveLength(3)
  await clock.advance(60_000)
  seen.children[2]!.exit(0)
  await clock.advance(2000)
  expect(seen.children).toHaveLength(4)
  expect(seen.children[3]!.at - seen.children[2]!.at).toBe(62_000)
  await end($)
  await clock.settle()
})

test('our own abort ends the child and never re-spawns', async ($, on) => {
  const clock = mock.clock(on)
  const seen = engine(on, clock)
  await start($)
  await clock.settle()
  await end($)
  await clock.advance(120_000)
  expect(seen.children).toHaveLength(1)
  expect(seen.children[0]!.killed).toBe(true)
})

test('an abort during the wait never re-spawns', async ($, on) => {
  const clock = mock.clock(on)
  const seen = engine(on, clock, { exitAtOnce: 0 })
  await start($)
  await clock.advance(1000)
  await end($)
  await clock.advance(120_000)
  expect(seen.children).toHaveLength(1)
})

test('a line sent again by the next watcher while its submit is still pending is not submitted twice', async ($, on) => {
  const clock = mock.clock(on)
  const seen = engine(on, clock)
  await start($)
  await clock.settle()
  seen.children[0]!.write(line('a', 'one'))
  await clock.settle()
  // Mid-turn: the submit settles only at the turn's end. InOut reloads, so the watcher exits and the
  // server hands the unacked delivery to the next watcher.
  seen.children[0]!.exit(0)
  await clock.advance(2000)
  expect(seen.children).toHaveLength(2)
  seen.children[1]!.write(line('a', 'one'))
  await clock.settle()
  expect(seen.submits.map(s => s.text)).toEqual(['one'])

  seen.submits[0]!.resolve({ text: 'one' })
  await clock.settle()
  expect(seen.runs).toEqual([ack('went', 'a')])
  await end($)
  await clock.settle()
})

test('the same id from another plugin is a different delivery', async ($, on) => {
  const clock = mock.clock(on)
  const seen = engine(on, clock)
  await start($)
  await clock.settle()
  seen.children[0]!.write(line('a', 'one') + line('a', 'two', 'other'))
  await clock.settle()
  expect(seen.submits.map(s => s.text)).toEqual(['one', 'two'])
  await end($)
  await clock.settle()
})

test('a delivery sent again after its submit settled is submitted again', async ($, on) => {
  const clock = mock.clock(on)
  const seen = engine(on, clock)
  await start($)
  await clock.settle()
  seen.children[0]!.write(line('a', 'one'))
  await clock.settle()
  seen.submits[0]!.resolve({ drop: 'stop' })
  await clock.settle()
  seen.children[0]!.write(line('a', 'one'))
  await clock.settle()
  expect(seen.submits.map(s => s.text)).toEqual(['one', 'one'])
  await end($)
  await clock.settle()
})

test('a failed ack is tried again after a short wait', async ($, on) => {
  const clock = mock.clock(on)
  const seen = engine(on, clock, { failingAcks: 2 })
  await start($)
  await clock.settle()
  seen.children[0]!.write(line('a', 'one'))
  await clock.settle()
  seen.submits[0]!.resolve({ text: 'one' })
  await clock.settle()
  expect(seen.runs).toEqual([ack('went', 'a')])
  await clock.advance(500)
  expect(seen.runs).toEqual([ack('went', 'a'), ack('went', 'a')])
  await clock.advance(500)
  expect(seen.runs).toEqual([ack('went', 'a'), ack('went', 'a'), ack('went', 'a')])
  await clock.advance(5000)
  expect(seen.runs).toHaveLength(3)
  await end($)
  await clock.settle()
})

test('an ack that keeps failing is given up after three tries', async ($, on) => {
  const clock = mock.clock(on)
  const seen = engine(on, clock, { failingAcks: 99 })
  await start($)
  await clock.settle()
  seen.children[0]!.write(line('a', 'one'))
  await clock.settle()
  seen.submits[0]!.resolve({ text: 'one' })
  await clock.advance(10_000)
  expect(seen.runs).toHaveLength(3)
  await end($)
  await clock.settle()
})

test('a watcher that throws as it starts is retried with the same waits', async ($, on) => {
  const clock = mock.clock(on)
  const seen = engine(on, clock, { spawnFails: 2 })
  await start($)
  await clock.advance(2000 + 4000)
  expect(gaps(seen.children)).toEqual([2000, 4000])
  await end($)
  await clock.settle()
})

test('a dropped answer sent again while its back ack is still running is submitted again', async ($, on) => {
  const clock = mock.clock(on)
  const seen = engine(on, clock, { holdAcks: true })
  await start($)
  await clock.settle()
  seen.children[0]!.write(line('a', 'one'))
  await clock.settle()
  seen.submits[0]!.resolve({ drop: 'stop' })
  await clock.settle()
  expect(seen.runs).toEqual([ack('back', 'a')])
  seen.children[0]!.write(line('a', 'one'))
  await clock.settle()
  expect(seen.submits.map(s => s.text)).toEqual(['one', 'one'])
  // The first back ack finishing must not clear the key the second submit, still pending, holds.
  seen.heldAcks.forEach(release => release())
  await clock.settle()
  seen.children[0]!.write(line('a', 'one'))
  await clock.settle()
  expect(seen.submits.map(s => s.text)).toEqual(['one', 'one'])
  await end($)
  await clock.settle()
})

test('a line sent again while its went ack is still running is not submitted twice', async ($, on) => {
  const clock = mock.clock(on)
  const seen = engine(on, clock, { holdAcks: true })
  await start($)
  await clock.settle()
  seen.children[0]!.write(line('a', 'one'))
  await clock.settle()
  seen.submits[0]!.resolve({ text: 'one' })
  await clock.settle()
  seen.children[0]!.write(line('a', 'one'))
  await clock.settle()
  expect(seen.submits.map(s => s.text)).toEqual(['one'])
  seen.heldAcks.forEach(release => release())
  await end($)
  await clock.settle()
})

const claim = (id: string, session = 's1') => ['inout', 'deliveries', 'claim', '--session', session, '--plugin', 'decisions', id]
const turnStart = ($: any, turnId: string, agentId?: string) => $.turn.start({ text: '', turnId, ...(agentId ? { agentId } : {}) })
const turnEnd = ($: any, turnId: string, agentId?: string) =>
  $.turn.complete({ turnId, text: '', reason: 'answer', durationMs: 1, ...(agentId ? { agentId } : {}) })

test('during a turn a delivery is held, then claimed and submitted when the turn ends', async ($, on) => {
  const clock = mock.clock(on)
  const seen = engine(on, clock)
  await start($)
  await clock.settle()
  await turnStart($, 't1')
  seen.children[0]!.write(line('a', 'one') + line('b', 'two'))
  await clock.settle()
  expect(seen.claims).toEqual([])
  expect(seen.submits).toEqual([])
  // A subagent's turn ending isn't the end of this one.
  await turnEnd($, 't9', 'agent')
  await clock.settle()
  expect(seen.claims).toEqual([])
  await turnEnd($, 't1')
  await clock.settle()
  expect(seen.claims).toEqual([claim('a'), claim('b')])
  expect(seen.submits.map(s => s.text)).toEqual(['one', 'two'])
  await end($)
  await clock.settle()
})

test('one taken back during the turn is never submitted, and one replaced goes in as it is now', async ($, on) => {
  const clock = mock.clock(on)
  const seen = engine(on, clock)
  await start($)
  await clock.settle()
  await turnStart($, 't1')
  seen.children[0]!.write(line('a', 'one') + line('b', 'two'))
  await clock.settle()
  seen.texts.delete('decisions/a')
  seen.texts.set('decisions/b', 'two, changed')
  await turnEnd($, 't1')
  await clock.settle()
  expect(seen.submits.map(s => s.text)).toEqual(['two, changed'])
  expect(seen.runs).toEqual([])
  await end($)
  await clock.settle()
})

test('a background agent running holds nothing up', async ($, on) => {
  const clock = mock.clock(on)
  const seen = engine(on, clock)
  await start($)
  await clock.settle()
  await turnStart($, 't1')
  await turnEnd($, 't1')
  await turnStart($, 't2', 'agent')
  await $.session.state({ status: 'busy' } as any)
  seen.children[0]!.write(line('a', 'one'))
  await clock.settle()
  expect(seen.submits.map(s => s.text)).toEqual(['one'])
  await end($)
  await clock.settle()
})

test('a session that goes idle ends the hold, though no turn was heard to end', async ($, on) => {
  const clock = mock.clock(on)
  const seen = engine(on, clock)
  await start($)
  await clock.settle()
  await turnStart($, 't1')
  seen.children[0]!.write(line('a', 'one'))
  await clock.settle()
  expect(seen.submits).toEqual([])
  await $.session.state({ status: 'idle' } as any)
  await clock.settle()
  expect(seen.submits.map(s => s.text)).toEqual(['one'])
  await end($)
  await clock.settle()
})

test('without an answer to the claim nothing is submitted', async ($, on) => {
  const clock = mock.clock(on)
  const seen = engine(on, clock, { failingClaims: 3 })
  await start($)
  await clock.settle()
  seen.children[0]!.write(line('a', 'one'))
  await clock.advance(5000)
  expect(seen.claims).toHaveLength(3)
  expect(new Set(seen.claimTokens).size).toBe(1)
  expect(seen.submits).toEqual([])
  // Handed back, as InOut may have taken the claim for good.
  expect(seen.runs).toEqual([ack('back', 'a')])
  expect(seen.ackTokens[0]).toBe(seen.claimTokens[0])
  // InOut gives it to the next watcher.
  seen.children[0]!.exit(0)
  await clock.advance(5000)
  seen.children[1]!.write(line('a', 'one'))
  await clock.settle()
  expect(seen.submits.map(s => s.text)).toEqual(['one'])
  await end($)
  await clock.settle()
})

test('what is held when the session ends is never claimed', async ($, on) => {
  const clock = mock.clock(on)
  const seen = engine(on, clock)
  await start($)
  await clock.settle()
  await turnStart($, 't1')
  seen.children[0]!.write(line('a', 'one'))
  await clock.settle()
  await end($)
  await turnEnd($, 't1')
  await clock.settle()
  expect(seen.claims).toEqual([])
  expect(seen.submits).toEqual([])
})

test('one that went in while InOut was away is acked, not submitted again, when it comes again', async ($, on) => {
  const clock = mock.clock(on)
  const seen = engine(on, clock, { failingAcks: 3 })
  await start($)
  await clock.settle()
  seen.children[0]!.write(line('a', 'one'))
  await clock.settle()
  seen.children[0]!.exit(0)
  seen.submits[0]!.resolve({ text: 'one' })
  await clock.advance(5000)
  expect(seen.runs).toHaveLength(3)
  // The new InOut knows nothing of it, so the plugin has sent the same again.
  seen.children[1]!.write(line('a', 'one'))
  await clock.settle()
  expect(seen.submits.map(s => s.text)).toEqual(['one'])
  expect(seen.runs).toHaveLength(4)
  expect(seen.runs[3]).toEqual(ack('went', 'a'))
  expect(seen.ackTokens[3]).toBe(seen.claimTokens[1])
  await end($)
  await clock.settle()
})

test('one claimed again before its submit settles is acked under the new claim', async ($, on) => {
  const clock = mock.clock(on)
  const seen = engine(on, clock)
  await start($)
  await clock.settle()
  seen.children[0]!.write(line('a', 'one'))
  await clock.settle()
  seen.children[0]!.write(line('a', 'one'))
  await clock.settle()
  seen.submits[0]!.resolve({ text: 'one' })
  await clock.settle()
  expect(seen.submits).toHaveLength(1)
  expect(seen.runs).toEqual([ack('went', 'a')])
  expect(seen.ackTokens).toEqual([seen.claimTokens[1]])
  await end($)
  await clock.settle()
})

test('a change under the same id goes in too while the one before is going in', async ($, on) => {
  const clock = mock.clock(on)
  const seen = engine(on, clock)
  await start($)
  await clock.settle()
  seen.children[0]!.write(line('a', 'one'))
  await clock.settle()
  seen.children[0]!.write(line('a', 'two'))
  await clock.settle()
  expect(seen.submits.map(s => s.text)).toEqual(['one', 'two'])
  await end($)
  await clock.settle()
})

test('busy with no turn heard to start, as after a reload, holds nothing up', async ($, on) => {
  const clock = mock.clock(on)
  const seen = engine(on, clock)
  await start($)
  await clock.settle()
  await $.session.state({ status: 'busy' } as any)
  seen.children[0]!.write(line('a', 'one'))
  await clock.settle()
  expect(seen.submits.map(s => s.text)).toEqual(['one'])
  await end($)
  await clock.settle()
})

test('an entry set back to a text that went in before the last goes in again', async ($, on) => {
  const clock = mock.clock(on)
  const seen = engine(on, clock, { failingAcks: 3 })
  await start($)
  await clock.settle()
  seen.children[0]!.write(line('a', 'one'))
  await clock.settle()
  seen.submits[0]!.resolve({ text: 'one' })
  await clock.advance(2000) // no ack is taken
  for (const text of ['two', 'one']) {
    seen.children[0]!.write(line('a', text))
    await clock.settle()
    seen.submits.at(-1)!.resolve({ text })
    await clock.settle()
  }
  expect(seen.submits.map(s => s.text)).toEqual(['one', 'two', 'one'])
  await end($)
  await clock.settle()
})

test('one that went in already is claimed again at once, though a turn runs', async ($, on) => {
  const clock = mock.clock(on)
  const seen = engine(on, clock, { failingAcks: 3 })
  await start($)
  await clock.settle()
  seen.children[0]!.write(line('a', 'one'))
  await clock.settle()
  seen.submits[0]!.resolve({ text: 'one' })
  await clock.advance(2000)
  await turnStart($, 't1')
  seen.children[0]!.write(line('a', 'one') + line('b', 'two'))
  await clock.settle()
  expect(seen.claims).toEqual([claim('a'), claim('a')])
  expect(seen.runs[3]).toEqual(ack('went', 'a'))
  expect(seen.submits).toHaveLength(1)
  await end($)
  await clock.settle()
})

test('one InOut says was changed in between goes in again', async ($, on) => {
  const clock = mock.clock(on)
  const seen = engine(on, clock, { failingAcks: 3 })
  await start($)
  await clock.settle()
  seen.children[0]!.write(line('a', 'one'))
  await clock.settle()
  seen.submits[0]!.resolve({ text: 'one' })
  await clock.advance(2000)
  seen.changed.add('decisions/a') // a hook gave another meanwhile
  seen.children[0]!.write(line('a', 'one'))
  await clock.settle()
  expect(seen.submits.map(s => s.text)).toEqual(['one', 'one'])
  await end($)
  await clock.settle()
})

for (const dropped of [false, true]) {
  test(`the one before ${dropped ? 'being refused' : 'going in'} doesn't make the mod forget the one after`, async ($, on) => {
    const clock = mock.clock(on)
    const seen = engine(on, clock)
    await start($)
    await clock.settle()
    for (const text of ['one', 'two']) {
      seen.children[0]!.write(line('a', text))
      await clock.settle()
    }
    seen.submits[0]!.resolve(dropped ? { drop: 'no' } : { text: 'one' })
    await clock.settle()
    seen.children[0]!.write(line('a', 'two'))
    await clock.settle()
    expect(seen.submits.map(s => s.text)).toEqual(['one', 'two'])
    await end($)
    await clock.settle()
  })
}
