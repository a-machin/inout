# A usage limit, said once

A usage limit stops every session, as a failed sign-in does (2026-12-24-signed-out-design.md). It's now said the same way: once for them all.

## What Claude Code does already

A session waits, and carries on by itself when the limit lifts. That's on by default for a claude.ai subscription (`autoContinueAtUsageLimit`), and on this Mac twenty sessions started again between 41 seconds and 1 minute 46 after the time given (24 December). InOut leaves that alone.

It doesn't happen for a session that was restarted while it waited, after three goes in a row, or if the login changed. Those are left stopped with nothing saying so.

## What the user sees

- **One notification**, half a minute after the first session stops: "Usage limit until 6:30pm: 8 sessions stopped so far. They should carry on by themselves then".
- **One toast**, counting up: "✗ Usage limit until 6:30pm · 3 stopped", and one entry in Notifications.
- **One row under Needs you**: "Usage limit until 6:30pm: 8 sessions stopped". Catch me up starts with the same.
- **Any still stopped three minutes after it lifts** are said as that: "Usage limit over: 2 sessions still stopped". The palette then has "Carry on stopped sessions · 2", the action for signing in, renamed as it does both. It types "carry on" into those only, by the same rules.

A later limit, or a weekly one on top of a 5-hour one, lifts at another time and is said again. Sessions are counted together when they give the same reason, so two limits have two rows.

InOut has the time from what Claude says ("resets 6:30pm (Pacific/Auckland)", "resets Dec 8 at 7pm (...)"). With none it says "Usage limit reached" and doesn't offer to carry on, as it can't know when.

## Main agents

A session that stops at a limit is still posted to its main agent without waking it. The post now says the session should carry on by itself, and to start it only if it's still stopped ten minutes after. Before, it said to start it once the limit was over, which would have typed into one already going.

## Saying which were left out

"Not claude: it has something typed and not sent" doesn't say which `claude`. When others have the same name its project is added ("Not claude in book-club: ..."), and its tab number when that's the same too ("Not claude, tab 3 in book-club: ..."). Up to three are named, then how many more.

## A restart in the half minute

A notification that's on its way is noted in a file in the state folder until it's sent. A server that starts and finds the note waits its own half minute and sends it, if the sessions are still stopped.

## Not covered

- An agent other than Claude: InOut only has its words for why it stopped.
- A limit whose time Claude gives in a form not seen here is said without a time.
