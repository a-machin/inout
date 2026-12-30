import type { EngineInterface } from 'claude-code'

/** The `$` a hook gets: what this file calls on it. */
type Engine = Pick<EngineInterface, 'prompt' | 'process' | 'clock' | 'http'>

/** One line of a stream, or that `inout deliveries watch` prints: something InOut's pane sent this session. */
export type Delivery = { id: string; plugin: string; text: string }

/** The first wait before running the watcher again, doubled after each run that ends quickly. */
export const FIRST_WAIT_MS = 2_000
/** The longest wait between runs. */
export const LONGEST_WAIT_MS = 30_000
/** A watcher that ran this long was fine, so the wait after it starts again from the first. */
export const RAN_A_WHILE_MS = 30_000

/** How long a stream may take to say it's watching. One another mod listens in on says nothing until it ends. */
export const FIRST_LINE_MS = 5_000
/** Claude Code's own limit on a stream. InOut ends each before that. */
const STREAM_MS = 600_000
/** How many times in a row a stream that worked before may fail before the process is run instead: InOut may be starting again. */
export const STREAM_TRIES = 3

/** How often in all a watcher may be put out by a stream given up on. More than that is another session's watcher in the tab. */
const PUT_OUT_MOST = 5

/** Where this tab's streams are: InOut's socket, and the tab. */
export type Where = { socket: string; tab: string }

/** How many times a claim or an ack is tried, and the wait between tries. */
const TRIES = 3
const RETRY_MS = 500

/** `inout deliveries claim` exits 3 when the delivery isn't to be given any more, as when it was taken back. */
const EXIT_NOT_CLAIMED = 3

/** `inout deliveries watch` exits 3 when a newer watcher took over this session: that one carries on. */
const EXIT_REPLACED = 3

/**
 * Splits what the watcher wrote into whole lines. `buf` is what was left over from the pieces
 * before; the last part, with no newline yet, comes back as `rest` to join the next piece.
 */
export function splitLines(buf: string, chunk: string): { lines: string[]; rest: string } {
  const parts = (buf + chunk).split('\n')
  const rest = parts.pop() ?? ''
  return { lines: parts.map(l => l.replace(/\r$/, '')).filter(l => l.trim() !== ''), rest }
}

function parse(line: string): Delivery | undefined {
  try {
    const d = JSON.parse(line)
    if (d && typeof d.id === 'string' && typeof d.plugin === 'string' && typeof d.text === 'string') {
      return { id: d.id, plugin: d.plugin, text: d.text }
    }
  } catch {
    // not a delivery: skipped
  }
  return undefined
}

/**
 * Whether the main conversation is in a turn. A prompt submitted during one waits for its end inside
 * Claude Code, where it can't be taken back, so a delivery is held here until then instead. The
 * session's own state won't do: it is busy too while only a background agent runs.
 */
export class Turn {
  private running = false
  private waiting: (() => void)[] = []

  started(): void {
    this.running = true
  }

  ended(): void {
    this.running = false
    this.waiting.splice(0).forEach(wake => wake())
  }

  /** Settles once no turn runs, or `signal` aborts. */
  async over(signal: AbortSignal): Promise<void> {
    while (this.running && !signal.aborted) {
      await new Promise<void>(resolve => {
        this.waiting.push(resolve)
        signal.addEventListener('abort', () => resolve(), { once: true })
      })
    }
  }
}

/** Runs `inout deliveries ...`, up to three times half a second apart until `done` takes its exit code. */
async function inout($: Engine, args: string[], done: (code: number | null) => boolean): Promise<{ exitCode: number | null; stdout: string } | undefined> {
  for (let attempt = 1; attempt <= TRIES; attempt++) {
    try {
      const { exitCode, stdout } = await $.process.run(['inout', 'deliveries', ...args])
      if (done(exitCode)) {
        return { exitCode, stdout }
      }
    } catch {
      // could not run inout: tried again below
    }
    if (attempt < TRIES) {
      try {
        await $.clock.sleep(RETRY_MS)
      } catch {
        return undefined
      }
    }
  }
  return undefined
}

/** What InOut has for Claude, claimed. */
type Claimed = { text: string; changed: boolean }

/**
 * Asks InOut for the delivery just before Claude is given it: the text to give, or undefined when it
 * isn't to go any more. With no clear answer it doesn't go either, as it may have been taken back, and
 * is handed back, so its plugin can send it again. InOut answers a claim made again under its `token`
 * the same. `changed` says Claude had another text under its id last.
 */
async function claim($: Engine, session: string, d: Delivery, token: string): Promise<Claimed | undefined> {
  const answer = await inout($, ['claim', '--session', session, '--plugin', d.plugin, '--token', token, d.id], code => code === 0 || code === EXIT_NOT_CLAIMED)
  if (answer?.exitCode === EXIT_NOT_CLAIMED) {
    return undefined
  }
  try {
    const { text, changed } = JSON.parse(answer?.stdout ?? '')
    if (typeof text === 'string') {
      return { text, changed: changed === true }
    }
  } catch {
    // no answer
  }
  await ack($, d, 'back', token)
  return undefined
}

/** Tells InOut how the claim `token` went. False when InOut never took it. */
async function ack($: Engine, d: Delivery, outcome: 'went' | 'back', token: string): Promise<boolean> {
  return (await inout($, ['ack', '--plugin', d.plugin, '--token', token, `--${outcome}`, d.id], code => code === 0)) !== undefined
}

/**
 * The last text submitted for a delivery's id, until InOut has taken its ack. InOut forgets
 * its claims when it restarts, and its plugin then sends the same again: that is claimed under a new
 * `token`, which this one's ack takes on instead of its being submitted twice. `went` says it has gone in, and only the ack is wanting.
 */
type Submitted = { text: string; token: string; went: boolean }

/** The deliveries a session's watchers have printed that Claude hasn't been given, kept across runs of the watcher. */
type Held = {
  waiting: Delivery[]
  /** Whether `give` is going through them. */
  going: boolean
  /** By `plugin/id`. */
  submitted: Map<string, Submitted>
  /** What this loop's claims have in their tokens, with how many it has made. */
  run: string
  claims: number
}

/**
 * Puts a claimed delivery into the session as a prompt, then tells InOut whether it went. The ack
 * waits for the submit to settle (d150). A draft in the prompt box is no reason to hold off (d151).
 * A drop or a refusal hands it back, and it can then be sent again at once.
 */
async function submit($: Engine, d: Delivery, { text, changed }: Claimed, token: string, submitted: Held['submitted']): Promise<void> {
  const key = `${d.plugin}/${d.id}`
  const before = submitted.get(key)
  if (before?.text === text && !changed) {
    before.token = token
    if (before.went) {
      await settle($, d, before, key, submitted)
    }
    return
  }
  const mine: Submitted = { text, token, went: false }
  submitted.set(key, mine)
  try {
    const result = await $.prompt.submit({ text })
    mine.went = !(result && typeof result === 'object' && 'drop' in result && result.drop !== undefined)
  } catch {
    // refused
  }
  if (!mine.went) {
    if (submitted.get(key) === mine) {
      submitted.delete(key)
    }
    await ack($, d, 'back', mine.token)
    return
  }
  await settle($, d, mine, key, submitted)
}

/** Acks one that went, and forgets it once InOut has taken that. */
async function settle($: Engine, d: Delivery, one: Submitted, key: string, submitted: Held['submitted']): Promise<void> {
  const token = one.token
  if ((await ack($, d, 'went', token)) && one.token === token && submitted.get(key) === one) {
    submitted.delete(key)
  }
}

/** Claims at once one that went in already, for InOut to know: its claim was lost in a restart. */
async function giveAgain($: Engine, session: string, held: Held, d: Delivery): Promise<void> {
  const token = `${held.run}-${++held.claims}`
  const got = await claim($, session, d, token)
  if (got !== undefined) {
    await submit($, d, got, token, held.submitted)
  }
}

/** Once no turn runs, claims every delivery held and submits them in the order they came, until none is left. */
async function give($: Engine, session: string, held: Held, turn: Turn, signal: AbortSignal): Promise<void> {
  if (held.going) {
    return
  }
  held.going = true
  while (held.waiting.length > 0) {
    await turn.over(signal)
    if (signal.aborted) {
      break
    }
    const batch = held.waiting.splice(0).map(d => ({ d, token: `${held.run}-${++held.claims}` }))
    const claimed = await Promise.all(batch.map(({ d, token }) => claim($, session, d, token).catch(() => undefined)))
    batch.forEach(({ d, token }, i) => {
      const got = claimed[i]
      if (got === undefined) {
        return
      }
      if (signal.aborted) {
        void ack($, d, 'back', token)
        return
      }
      void submit($, d, got, token, held.submitted)
    })
  }
  held.going = false
}

/** How a watcher ended: `failed` is a stream that never began. One InOut refuses is `other`: it would refuse the process too. */
type End = 'renew' | 'replaced' | 'failed' | 'other'

/** What a watcher ended with, whether it gave a delivery, and, of a stream, whether InOut said it's watching and whether it was given up on as it said nothing. */
type Run = { end: End; delivered: boolean; began?: boolean; late?: boolean }

/**
 * Listens for this session's deliveries and gives Claude each, once `turn` says no turn runs. It
 * listens on a stream from InOut at `where`, or, with no stream to be had, runs
 * `inout deliveries watch --session <session> --claims` and tries a stream again when that ends.
 *
 * InOut ends a stream that ran a while for the next to be opened at once. Otherwise, when a watcher ends: replaced (a
 * newer watcher took over) stops the loop, unless a stream it gave up on may be what did it; anything else (InOut going away, the tab hasn't recorded
 * this session yet, any other error) runs one again after a wait of 2s, doubling to 30s, back to 2s
 * after one that delivered or ran a while. `signal` aborting ends the watcher and the loop for good.
 */
export async function watchLoop($: Engine, session: string, turn: Turn, signal: AbortSignal, where?: Where): Promise<void> {
  let wait = FIRST_WAIT_MS
  const held: Held = { waiting: [], going: false, submitted: new Map(), run: '', claims: 0 }
  try {
    held.run = `${session}-${await $.clock.now()}`
  } catch {
    return
  }
  // How many more streams may fail before the process is run: none until one has worked.
  let tries = 0
  // A stream given up on may still reach InOut, and put out the watcher that came after it.
  let gaveUp = false
  let putOut = 0
  try {
    while (!signal.aborted) {
      const startedAt = await $.clock.now()
      let run: Run = where ? await streamOnce($, where, session, turn, signal, held) : { end: 'failed', delivered: false }
      gaveUp ||= run.late === true
      if (run.began) {
        tries = STREAM_TRIES
      } else if (run.end !== 'failed') {
        // InOut wouldn't give one yet, so there's no telling whether one would work.
      } else if (tries > 0) {
        tries--
      } else {
        run = await runOnce($, session, turn, signal, held)
      }
      if (signal.aborted || (run.end === 'replaced' && (!gaveUp || putOut === PUT_OUT_MOST))) {
        return
      }
      if (run.end === 'replaced') {
        gaveUp = false
        putOut++
      }
      const ranAWhile = (await $.clock.now()) - startedAt >= RAN_A_WHILE_MS
      if (ranAWhile || run.delivered) {
        wait = FIRST_WAIT_MS
      }
      if (ranAWhile && run.end === 'renew') {
        continue
      }
      await $.clock.sleep(wait, { signal })
      wait = Math.min(wait * 2, LONGEST_WAIT_MS)
    }
  } catch {
    // The sleep rejects when `signal` aborts; anything else here means the mod is unloading.
  }
}

/** Takes one delivery a watcher was sent, for `give`. */
function take($: Engine, session: string, turn: Turn, signal: AbortSignal, held: Held, d: Delivery): void {
  if (held.submitted.get(`${d.plugin}/${d.id}`)?.text === d.text) {
    void giveAgain($, session, held, d).catch(() => undefined)
    return
  }
  // Each stream is sent again what hasn't been claimed.
  if (!held.waiting.some(w => w.id === d.id && w.plugin === d.plugin && w.text === d.text)) {
    held.waiting.push(d)
  }
  void give($, session, held, turn, signal)
}

/** A promise of `signal` aborting, and what stops waiting for it. */
function abortOf(signal: AbortSignal): { aborted: Promise<'aborted'>; forget: () => void } {
  let stop!: () => void
  const aborted = new Promise<'aborted'>(resolve => {
    stop = () => resolve('aborted')
    signal.addEventListener('abort', stop, { once: true })
  })
  return { aborted, forget: () => signal.removeEventListener('abort', stop) }
}

/** One stream from InOut, to its end or to `signal`. */
async function streamOnce($: Engine, where: Where, session: string, turn: Turn, signal: AbortSignal, held: Held): Promise<Run> {
  const run: Run = { end: 'failed', delivered: false }
  if (signal.aborted) {
    return run
  }
  let buf = ''
  const { aborted, forget } = abortOf(signal)
  const waited = new AbortController()
  try {
    const url = `http://inout/deliveries?tab=${encodeURIComponent(where.tab)}&session=${encodeURIComponent(session)}`
    const stream = $.http.stream(url, { socketPath: `${where.socket}.http`, timeoutMs: STREAM_MS })
    const late = $.clock.sleep(FIRST_LINE_MS, { signal: waited.signal }).then(
      () => 'late' as const,
      () => new Promise<never>(() => undefined),
    )
    for (;;) {
      const next = stream.next()
      const step = await Promise.race(run.end === 'failed' ? [next, aborted, late] : [next, aborted])
      if (step === 'aborted' || step === 'late') {
        // Leaving the stream closes it.
        run.late = step === 'late'
        next.catch(() => undefined)
        void stream.return(undefined as never).catch(() => undefined)
        return run
      }
      if (step.done) {
        return run
      }
      const { lines, rest } = splitLines(buf, step.value.text ?? '')
      buf = rest
      for (const line of lines) {
        const said = parseSaid(line)
        if (said.watching) {
          run.end = 'other'
          run.began = true
          waited.abort()
        }
        if (said.end !== undefined) {
          run.end = said.end === 'renew' || said.end === 'replaced' ? said.end : 'other'
          void stream.return(undefined as never).catch(() => undefined)
          return run
        }
        const d = parse(line)
        if (d) {
          run.delivered = true
          take($, session, turn, signal, held, d)
        }
      }
    }
  } catch {
    return run
  } finally {
    waited.abort()
    forget()
  }
}

/** What a line of a stream says of the stream itself. */
function parseSaid(line: string): { watching?: boolean; end?: string } {
  try {
    const { watching, end } = JSON.parse(line)
    return { watching: watching === true, end: typeof end === 'string' ? end : undefined }
  } catch {
    return {}
  }
}

/** One run of `inout deliveries watch`, to its end or to `signal`. Nothing is spawned when `signal` has already aborted. */
async function runOnce($: Engine, session: string, turn: Turn, signal: AbortSignal, held: Held): Promise<Run> {
  const run: Run = { end: 'other', delivered: false }
  if (signal.aborted) {
    return run
  }
  let buf = ''
  const { aborted, forget } = abortOf(signal)
  try {
    const stream = $.process.spawn({ argv: ['inout', 'deliveries', 'watch', '--session', session, '--claims'] })
    for (;;) {
      const step = await Promise.race([stream.next(), aborted])
      if (step === 'aborted') {
        // Leaving the stream ends the child.
        void stream.return(undefined as never).catch(() => undefined)
        return run
      }
      if (step.done) {
        if (step.value.code === EXIT_REPLACED) {
          run.end = 'replaced'
        }
        return run
      }
      if (step.value.stream !== 'stdout') {
        continue
      }
      const { lines, rest } = splitLines(buf, step.value.text)
      buf = rest
      for (const line of lines) {
        const d = parse(line)
        if (d) {
          run.delivered = true
          take($, session, turn, signal, held, d)
        }
      }
    }
  } catch {
    return run
  } finally {
    forget()
  }
}
