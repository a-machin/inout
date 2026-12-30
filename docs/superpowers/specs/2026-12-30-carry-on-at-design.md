# Carry on at a time

Pick a time, or when your usage comes back, and InOut starts the stopped sessions then.

The user's words: "again, needs to be easy to use - maybe just a pallete action?"

It's built on the usage budget (`usage-budget`) and Finish up and stop, and starts sessions the way those and "Carry on stopped sessions" already do.

## What the user sees

- **One palette action, "Carry on at...".** The bottom bar asks `Carry on at`, and they type `18:00` or `6pm`. With nothing typed, it says beside the cursor what Enter alone does: `⏎ when your five hours reset, 18:20`. That part is only there when InOut knows a reset. No page, no form.
- **What it costs, before they confirm:** `10 sessions, read again in full if quiet over an hour`, after what Enter alone does and after a time they have typed. The count is of those stopped now. With a time typed before a limit lifts or the week resets it says "up to", as some may be left, and the line after they set it has the exact count. It's said generally, as which ones will have been quiet an hour depends on the time they pick. Where it doesn't fit it's `reread in full if quiet 1h+`, then `reread in full`, and under 110 columns "⏎ set" gives way to it. With none to start it says nothing.
- **Set:** "Carrying on at 18:00 · 4 sessions. A Mac that's asleep won't wake for it: they start once it's awake". The Session block says "Carrying on at 18:00", and so does the palette's row.
- **The same action again** changes it, and `off` clears it. In a project, `off` with a time set from the top level leaves that project out of it.
- **Which sessions:** the stopped ones of the project they're in when the time comes. From the top level, every project's and the top level's own.
- **When it runs:** a toast, a notification and a line in Notifications: "Recipe app: Carrying on 4 sessions".

## Which are started

1. Sessions that finished up, whoever asked them to (Finish up and stop, or a budget). One still working is told to carry on.
2. Sessions stopped by a failed sign-in, or still stopped after a limit has lifted.

Left alone: one with a question up, one with something half typed, one the user has started again themselves since it finished up, and one they paused themselves with `esc` under a budget. `typeCarryOn` already looks for the first two right before typing.

Claude Code starts sessions again itself in the two minutes after a limit lifts. So if a limit lifts within a minute or has lifted in the last three, everything waits until those are up, then what's still stopped is started. That can be four minutes after the time.

A session at a limit that lifts later is left, even if it had been told to finish up: typing into it would only hit the limit again. It says how many, when the time is set and when it comes. The time isn't moved to when the limit lifts, as they picked it for once.

## When usage comes back

Claude Code gives the status line `rate_limits.five_hour.resets_at` as well as the week's (its docs, read 30 December). `inout usage` now sends that time too. The first of these that InOut knows is offered, and the words say which it is:

| What InOut knows | Offered |
|---|---|
| This week's budget has stopped the project | when the week resets |
| A session of the project is stopped at a limit | when that limit lifts |
| The week is used up | when the week resets |
| When the five hours reset | that |
| When the week resets | that, with the day |

With none of these it isn't offered, and a time still works. It's a fixed time once it's set.

## What waits

After Finish up and stop for every project, `inout wait` is held everywhere. Once a project's sessions carry on at a time, its own waits go on too, though the other projects' are still held (`free` in finishup.go). Asking everything to stop again holds it again. Nothing calls `stopsNow` until `wait-for-a-thing` is merged, so until then this does nothing.

## A budget

Carrying on at a time never lifts a budget. If one still holds the project then, nothing is started, and it says so. When they set a time inside that week, it says so then too. A budget from a week that has ended doesn't hold: its reset time is compared with the clock, as no session is up to give the new week's figure.

From the top level, projects whose budget holds are left out and named, when the time is set and when it comes.

## Once, and late rather than never

- Kept in `carry-on.json` in the state folder. It's taken out of the file before anything is started, so it can't run twice.
- The clock is looked at every 10 seconds, only while something is set. A timer would stop while the Mac sleeps.
- After a restart nothing runs until 30 seconds after the tabs are back, so the Claudes have drawn their prompts. A server that's stopping leaves it to the next one. More than 10 minutes late, it says what time it was for.

## Token use

**Token use: none unasked.** The user asks for it, at a time they pick, so it's Kept on low: `CarryOnAt` in `internal/spend/list.go`. Nothing is spent while it waits. When it runs, each stopped session gets the two words "carry on", which starts one turn. One still working, or with a question up, is told in about 25 words at its next hook instead. A turn reads the whole conversation again: if Claude's cache of it has gone, as it will have after a long stop, a session holding 100,000 tokens costs about 100,000 tokens of input to start, before it does any work (reckoned, not measured). Waits it lets go can each start a turn too.

## Limits set before building

- Nothing while it waits but one look at the clock every 10 seconds, under 0.1 ms.
- Nothing at all with no time set.

## Our picks

The user can change any of these later.

- One for each project, and one for everything from the top level. A project with its own time is left out of the other, so it isn't started early.
- They all start at once, as "Carry on stopped sessions" does it.
- A bare `6` isn't taken, as it could be morning or evening. `off` clears it.
- A time that has gone today is tomorrow's, and the line says "tomorrow".
- It can be set with nothing stopped yet: they may be about to run Finish up and stop.
- It doesn't keep the Mac awake or wake it.
- **An agent can't set it.** The plan had it through `run_action`, but that takes no argument, and every action that starts sessions is theirs alone. The answer it gives says so.
- No key.

## Known limits

- The time offered for their usage needs the line in their status line script that the budget needs. Without it, only a session stopped at a limit gives one.
- A session with a question up is named, and told once they have answered it.
- A session that isn't at its prompt when the time comes is named and not tried again.
- A project left out with `off`, then given a time of its own, is back in the one for everything once its own has run.

## Tested by

