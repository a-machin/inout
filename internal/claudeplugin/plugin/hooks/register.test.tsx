import { expect, mock, test } from 'claude-code/testing'

type On = (event: string, hook: (...args: any[]) => any) => unknown

type Child = { argv: string[]; write: (text: string) => void; killed: boolean }

type Seen = { children: Child[]; submitted: string[]; runs: string[][]; session: string; ids: string[] }

/** Children that run until the mod ends them, a session id, and submits and acks that go through at once. */
function engine(on: On): Seen {
  const seen: Seen = { children: [], submitted: [], runs: [], session: 's1', ids: [] }
  ;(on as any)('process.spawn', async function* (_$: any, e: any, next: any) {
    const queue: string[] = []
    let wake: ((ended: boolean) => void) | undefined
    const child: Child = {
      argv: [...e.argv],
      write: text => {
        queue.push(text)
        wake?.(false)
      },
      killed: false,
    }
    seen.children.push(child)
    const signal: AbortSignal | undefined = next?.signal
    signal?.addEventListener('abort', () => wake?.(true), { once: true })
    // Runs until the mod leaves the stream, which the kit tells this hook by ending its call.
    for (;;) {
      while (queue.length === 0) {
        const ended = signal?.aborted || (await new Promise<boolean>(resolve => (wake = resolve)))
        if (ended) {
          child.killed = true
          return { value: { code: null, signal: 'SIGTERM' } }
        }
      }
      yield { stream: 'stdout', text: queue.shift()! }
    }
  })
  on('process.run', (_: any, e: any) => {
    const argv: string[] = [...(e.argv ?? e)]
    if (argv[2] === 'claim') {
      return { value: { exitCode: 0, stdout: JSON.stringify({ claimed: true, text: `text of ${argv.at(-1)}` }), stderr: '', isStdoutTruncated: false, isStderrTruncated: false } }
    }
    const i = argv.indexOf('--token')
    seen.runs.push(argv.toSpliced(i, 2))
    return { value: { exitCode: 0, stdout: '', stderr: '', isStdoutTruncated: false, isStderrTruncated: false } }
  })
  on('prompt.submit', (_: any, e: any) => {
    seen.submitted.push(e.text)
    return { text: e.text }
  })
  on('session.id', () => ({ value: seen.ids.shift() ?? seen.session }))
  on('session.start', (_: any, e: any) => ({ cwd: e.cwd }))
  on('session.end', () => ({ sessionId: seen.session }))
  return seen
}

const START = { cwd: '/work', surface: 'terminal', isInteractive: true } as const
const WATCH = (session: string) => ['inout', 'deliveries', 'watch', '--session', session, '--claims']

test('outside InOut it does nothing', async ($, on) => {
  const clock = mock.clock(on)
  mock.env(on, { HOME: '/home/test' })
  const seen = engine(on)
  await $.session.start(START)
  await clock.advance(60_000)
  expect(seen.children).toEqual([])
})

test('in a tab it watches with the session id', async ($, on) => {
  const clock = mock.clock(on)
  mock.env(on, { INOUT_TAB_ID: '7' })
  const seen = engine(on)
  await $.session.start(START)
  await clock.settle()
  expect(seen.children.map(c => c.argv)).toEqual([WATCH('s1')])
  await $.session.end({ reason: 'prompt_input_exit' } as any)
  await clock.settle()
})

test('a line from the watcher goes in as a prompt and is acked went', async ($, on) => {
  const clock = mock.clock(on)
  mock.env(on, { INOUT_TAB_ID: '7' })
  const seen = engine(on)
  await $.session.start(START)
  await clock.settle()
  seen.children[0]!.write(JSON.stringify({ id: 'd3', plugin: 'decisions', text: 'Answers: d3 option 1' }) + '\n')
  await clock.settle()
  expect(seen.submitted).toEqual(['text of d3'])
  expect(seen.runs).toEqual([['inout', 'deliveries', 'ack', '--plugin', 'decisions', '--went', 'd3']])
  await $.session.end({ reason: 'prompt_input_exit' } as any)
  await clock.settle()
})

// /clear raises session.load, whose next() answers the new id. The 2.1.340 kit cannot answer a load with an id (it
// checks every session.load hook, the test's too, returns what a next() beneath answered, and nothing is beneath),
// so this drives the same restart through a second session.start under a new id.
test('a new session ends the old watcher for good and watches the new one', async ($, on) => {
  const clock = mock.clock(on)
  mock.env(on, { INOUT_TAB_ID: '7' })
  const seen = engine(on)
  await $.session.start(START)
  await clock.settle()
  seen.session = 's2'
  await $.session.start(START)
  await clock.settle()
  expect(seen.children.map(c => c.argv)).toEqual([WATCH('s1'), WATCH('s2')])
  expect(seen.children[0]!.killed).toBe(true)
  expect(seen.children[1]!.killed).toBe(false)
  await clock.advance(120_000)
  expect(seen.children.map(c => c.argv)).toEqual([WATCH('s1'), WATCH('s2')])
  await $.session.end({ reason: 'prompt_input_exit' } as any)
  await clock.settle()
})

test('a second start before the first watcher spawned leaves one live watcher', async ($, on) => {
  const clock = mock.clock(on)
  mock.env(on, { INOUT_TAB_ID: '7' })
  const seen = engine(on)
  // Two starts at once: the second aborts the first loop while it is still on its way to spawning.
  seen.ids.push('s1', 's2')
  seen.session = 's2'
  await Promise.all([$.session.start(START), $.session.start(START)])
  await clock.settle()
  expect(seen.children.filter(c => !c.killed).map(c => c.argv)).toEqual([WATCH('s2')])
  await clock.advance(120_000)
  expect(seen.children.filter(c => !c.killed).map(c => c.argv)).toEqual([WATCH('s2')])
  await $.session.end({ reason: 'prompt_input_exit' } as any)
  await clock.settle()
  expect(seen.children.filter(c => !c.killed)).toEqual([])
})

test('a load that was refused leaves the watcher alone', async ($, on) => {
  const clock = mock.clock(on)
  mock.env(on, { INOUT_TAB_ID: '7' })
  const seen = engine(on)
  ;(on as any)('session.load', () => ({ skip: 'refused' }))
  await $.session.start(START)
  await clock.settle()
  await ($.session as any).load({ id: 's2' })
  await clock.settle()
  expect(seen.children.map(c => c.argv)).toEqual([WATCH('s1')])
  expect(seen.children[0]!.killed).toBe(false)
  await $.session.end({ reason: 'prompt_input_exit' } as any)
  await clock.settle()
})

test('when the session ends the watcher is ended and not started again', async ($, on) => {
  const clock = mock.clock(on)
  mock.env(on, { INOUT_TAB_ID: '7' })
  const seen = engine(on)
  await $.session.start(START)
  await clock.settle()
  await $.session.end({ reason: 'prompt_input_exit' } as any)
  await clock.settle()
  await clock.advance(120_000)
  expect(seen.children).toHaveLength(1)
  expect(seen.children[0]!.killed).toBe(true)
})
