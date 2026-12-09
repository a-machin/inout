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

/** How many times an ack is tried, and the wait between tries. */
const ACK_TRIES = 3
const ACK_RETRY_MS = 500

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
 * Puts the delivery into the session as a prompt, then tells InOut whether it went. The ack waits
 * for the submit to settle (d150): mid-turn that is when the running turn ends. A draft in the
 * prompt box is no reason to hold off (d151). A drop or a refusal hands it back. `settled` hears
 * the outcome as soon as the submit settles, before the ack.
 */
export async function deliver($: Engine, d: Delivery, settled?: (outcome: 'went' | 'back') => void): Promise<'went' | 'back'> {
  let outcome: 'went' | 'back'
  try {
    const result = await $.prompt.submit({ text: d.text })
    outcome = result && typeof result === 'object' && 'drop' in result && result.drop !== undefined ? 'back' : 'went'
  } catch {
    outcome = 'back'
  }
  settled?.(outcome)
  await ack($, d, outcome)
  return outcome
}

/**
 * Tells InOut how a delivery went, trying up to three times half a second apart. Nothing on
 * InOut's side times an unacked delivery out: one never acked waits until its watcher closes and
 * then goes to the next watcher.
 */
async function ack($: Engine, d: Delivery, outcome: 'went' | 'back'): Promise<void> {
  for (let attempt = 1; attempt <= ACK_TRIES; attempt++) {
    try {
      const { exitCode } = await $.process.run(['inout', 'deliveries', 'ack', '--plugin', d.plugin, `--${outcome}`, d.id])
      if (exitCode === 0) {
        return
      }
    } catch {
      // could not run inout: tried again below
    }
    if (attempt < ACK_TRIES) {
      try {
        await $.clock.sleep(ACK_RETRY_MS)
      } catch {
        return
      }
    }
  }
}

/**
 * Runs `inout deliveries watch --session <session>` and delivers each line it prints, each as it
 * arrives without waiting for the one before to settle (queued submits run as one turn).
 *
 * When the watcher ends: exit 3 (a newer watcher took over) stops the loop; anything else (0:
 * InOut going away, 4: the tab hasn't recorded this session yet, 1: any other error) runs it again
 * after a wait of 2s, doubling to 30s, back to 2s after a run that delivered or ran a while.
 * `signal` aborting ends the child and the loop for good.
 */
export async function watchLoop($: Engine, session: string, signal: AbortSignal): Promise<void> {
  let wait = FIRST_WAIT_MS
  // `plugin/id` of each delivery whose submit hasn't settled yet, kept across runs: when a watcher
  // closes, the server gives its unacked deliveries to the next one, and mid-turn a submit settles
  // only when the turn ends, so the next watcher can print a line that is already going in.
  const inFlight = new Set<string>()
  try {
    while (!signal.aborted) {
      const startedAt = await $.clock.now()
      const { code, delivered } = await runOnce($, session, signal, inFlight)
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
async function runOnce($: Engine, session: string, signal: AbortSignal, inFlight: Set<string>): Promise<{ code: number | null; delivered: boolean }> {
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
    const stream = $.process.spawn({ argv: ['inout', 'deliveries', 'watch', '--session', session] })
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
        const key = `${d.plugin}/${d.id}`
        if (inFlight.has(key)) {
          continue
        }
        inFlight.add(key)
        // A dropped answer can be sent again at once, so its key goes as soon as the submit settles.
        // One that went keeps its key until the ack is done: a watcher restarting in between would
        // otherwise be handed it again and submit it twice. If all three went-ack tries fail, the
        // next watcher is handed it again and it goes in twice; that is accepted.
        // A back key is gone before its ack, and may by then belong to a re-sent submit: only a
        // went clears it after the ack. deliver never rejects.
        void deliver($, d, outcome => {
          if (outcome === 'back') {
            inFlight.delete(key)
          }
        }).then(outcome => {
          if (outcome === 'went') {
            inFlight.delete(key)
          }
        })
      }
    }
  } catch {
    return { code: null, delivered }
  } finally {
    signal.removeEventListener('abort', stop)
  }
}
