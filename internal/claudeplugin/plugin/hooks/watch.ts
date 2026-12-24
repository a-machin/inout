import type { EngineInterface } from 'claude-code'

/** The `$` a hook gets: what this file calls on it. */
type Engine = Pick<EngineInterface, 'prompt' | 'process' | 'clock'>

/** One line `inout deliveries watch` prints: something InOut's pane sent this session. */
export type Delivery = { id: string; plugin: string; text: string }

/** The first wait before running the watcher again, doubled after each run that ends quickly. */
export const FIRST_WAIT_MS = 2_000
/** The longest wait between runs. */
export const LONGEST_WAIT_MS = 30_000
/** A watcher that ran this long was fine, so the wait after it starts again from the first. */
export const RAN_A_WHILE_MS = 30_000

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

/**
 * Runs `inout deliveries watch --session <session> --claims` and gives Claude what it prints, once
 * `turn` says no turn runs.
 *
 * When the watcher ends: exit 3 (a newer watcher took over) stops the loop; anything else (0:
 * InOut going away, 4: the tab hasn't recorded this session yet, 1: any other error) runs it again
 * after a wait of 2s, doubling to 30s, back to 2s after a run that delivered or ran a while.
 * `signal` aborting ends the child and the loop for good.
 */
export async function watchLoop($: Engine, session: string, turn: Turn, signal: AbortSignal): Promise<void> {
  let wait = FIRST_WAIT_MS
  const held: Held = { waiting: [], going: false, submitted: new Map(), run: '', claims: 0 }
  try {
    held.run = `${session}-${await $.clock.now()}`
  } catch {
    return
  }
  try {
    while (!signal.aborted) {
      const startedAt = await $.clock.now()
      const { code, delivered } = await runOnce($, session, turn, signal, held)
      if (signal.aborted || code === EXIT_REPLACED) {
        return
      }
      if (delivered || (await $.clock.now()) - startedAt >= RAN_A_WHILE_MS) {
        wait = FIRST_WAIT_MS
      }
      await $.clock.sleep(wait, { signal })
      wait = Math.min(wait * 2, LONGEST_WAIT_MS)
    }
  } catch {
    // The sleep rejects when `signal` aborts; anything else here means the mod is unloading.
  }
}

/**
 * One run of the watcher, to its end or to `signal`. `code` is null when it could not start or was
 * ended. Nothing is spawned when `signal` has already aborted.
 */
async function runOnce($: Engine, session: string, turn: Turn, signal: AbortSignal, held: Held): Promise<{ code: number | null; delivered: boolean }> {
  let delivered = false
  if (signal.aborted) {
    return { code: null, delivered }
  }
  let buf = ''
  let stop!: () => void
  const aborted = new Promise<'aborted'>(resolve => {
    stop = () => resolve('aborted')
    signal.addEventListener('abort', stop, { once: true })
  })
  try {
    const stream = $.process.spawn({ argv: ['inout', 'deliveries', 'watch', '--session', session, '--claims'] })
    for (;;) {
      const step = await Promise.race([stream.next(), aborted])
      if (step === 'aborted') {
        // Leaving the stream ends the child.
        void stream.return(undefined as never).catch(() => undefined)
        return { code: null, delivered }
      }
      if (step.done) {
        return { code: step.value.code, delivered }
      }
      if (step.value.stream !== 'stdout') {
        continue
      }
      const { lines, rest } = splitLines(buf, step.value.text)
      buf = rest
      for (const line of lines) {
        const d = parse(line)
        if (!d) {
          continue
        }
        delivered = true
        if (held.submitted.get(`${d.plugin}/${d.id}`)?.text === d.text) {
          void giveAgain($, session, held, d).catch(() => undefined)
          continue
        }
        held.waiting.push(d)
        void give($, session, held, turn, signal)
      }
    }
  } catch {
    return { code: null, delivered }
  } finally {
    signal.removeEventListener('abort', stop)
  }
}
