import type { EngineInterface, Register } from 'claude-code'

import { watchLoop } from './watch'

/** The loop watching for this session's deliveries, while there is one. */
let current: AbortController | undefined

function stopWatching(): void {
  current?.abort()
  current = undefined
}

/** In an InOut tab, (re)starts the loop for this session; outside InOut (no INOUT_TAB_ID) does nothing. */
async function watch($: EngineInterface, session: string | undefined): Promise<void> {
  if (!session || !(await $.env.get('INOUT_TAB_ID'))) {
    return
  }
  stopWatching()
  const controller = new AbortController()
  current = controller
  void watchLoop($, session, controller.signal)
}

/** Puts what InOut's pane sends this session in as a prompt. */
export const register: Register = on => {
  on('session.start', async ($, e, next) => {
    const started = await next(e)
    await watch($, await $.session.id())
    return started
  })

  // /clear raises no session.start: session.load does, and its next() answers the new session's id.
  // @ts-expect-error session.load is missing from the copied types; Claude Code 2.1.340 raises it.
  on('session.load', async ($: EngineInterface, e: unknown, next: (e: unknown) => Promise<{ id?: string } | undefined>) => {
    const loaded = await next(e)
    await watch($, loaded?.id)
    return loaded
  })

  on('session.end', async (_$, e, next) => {
    stopWatching()
    return next(e)
  })
}
