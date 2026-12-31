# A budget in one sentence

"Stop this project at 85% of the week." InOut holds the project there: when the week's usage reaches 85%, its sessions finish up and stop, and the project says why.

The user's words: "but we should also have a way to do this from the command pallet so you don't even need to ask an agent - both avenues, and they should stop graceusly or not graceously as a setting - i.e. wrap up, write a small file on where they are and how another toally fresh agent would pick it up (like the othe rfeature)"

It's built on Finish up and stop (`finish-up-and-stop`), which does the graceful half: finish the step, commit, leave a file in `handovers/`, stop.

## The figure, and what it costs

- **What InOut could read before this:** nothing. It only knew a limit had been reached, from the error Claude ends on.
- **Where it comes from:** Claude Code gives `rate_limits.seven_day.used_percentage` (0 to 100) and `resets_at` to the status line command. Its docs say the status line "does not consume API tokens".
- **How it reaches InOut:** `inout usage`, called by a status line script with the same input on stdin. It sends the two numbers to the server, prints nothing, and never fails the script. The user's own script is theirs: the line that calls it waits for their yes. If they pick another way, only this part changes.
- **How fresh:** as each session finishes a reply. One long turn can take the week past the budget before InOut hears. It goes missing before a session's first reply, and on plans other than Pro, Max and Ultra.
- **It's the whole account's figure**, so InOut always says "the week is at 85%", never that a project used it.

## What the user sees

- **The palette:** "Set a usage budget", for the project they're in. It asks for the figure: "Stop at what % of the week?". 0 takes the budget away.
- **An agent:** "stop this project at 85% of the week" sets the same thing with the `settings` tool, which every session has. No new tool.
- **The project's settings** have both: "Stop at a share of the week" and "How it stops".
- **When it's reached:** the Session block and the project say "The week is at 85%. Stopped by your budget."
- **With no figure:** "InOut can't see your usage yet", and why: nothing has sent it, or the last figure is from a week that has ended.

## How it stops

| Setting | What happens |
|---|---|
| Finish up first (the default) | Finish up and stop, for this project's sessions only |
| At once | Each is paused where it is, as `esc` does. Nothing is typed as a prompt, killed or closed |

"At once" leaves no file and no commit, and the setting says so. A session with a question up is left alone, as `esc` would answer it.

**Close to it:** with "finish first", sessions are asked 2 points before the budget, so a step in progress ends near it and not after. The reason then says "The week is at 83%. Stopping for your budget of 85%." With a budget of 2% or less it's at the budget itself.

## Carrying on

- `c` on Finish up and stop's page lets them carry on, and the budget doesn't stop them again that week.
- Raising the budget lets them carry on too, and the new figure counts. That starts only those the budget stopped, not any the user stopped themselves, and changing how it stops starts none. With "finish first", raising it by a point or two may still leave it reached, as it stops 2 points early.
- When the week resets the sessions it stopped don't start by themselves. One that was waiting for something (`inout wait`) is woken then, if what it waited for has happened. The page stays until the user lets them carry on.

## Who is asked first

Raising a budget, taking it away, or letting sessions carry on spends more of their plan, so InOut asks them first when an agent does it. A budget can also stop sessions that are working, so it asks before a first one, one the week has already reached (or may have, with no figure yet), and any change to how it stops. An agent lowers one that stops nothing now without asking.

## Token use

**Token use: none unasked.** A budget the user set counts as asked for (settled, forum p52), so it holds with InOut's token use on low. Checking the figure costs nothing. When the budget is reached, "finish first" costs what Finish up and stop does: about 264 tokens a session, once, about 90 more for a main agent, and the work of finishing. "At once" adds no text. With no budget set, nothing happens.

## At the end of usage with no budget

Nothing starts by itself. "Finish up and stop" in the palette is still there for it.

## Left out

Budgets in money or tokens, one per session, one across projects, forecasts, the 5-hour limit.

## Tested by

- A made-up figure under, close to, at and over the budget. Both ways of stopping. The same figure sent twice asks once. A new week. Carrying on, by the page and by raising it. Another project's sessions are left alone.
- `inout usage` with no `rate_limits`, half of them, or nonsense: it prints nothing and exits 0.
- An agent asks first to raise it, to set the first one, to change how it stops, and to lower it to where sessions would stop now. Any other lowering it doesn't.
- Golden screens of the Session block and the palette's question.
- By hand in a throwaway InOut with a made-up figure piped into `inout usage`.

## Our picks

The user can change any of these later.

- `inout usage`, called by a status line script, over InOut starting Claude with its own status line or reading another program's file. It changes nothing of theirs. The one line in their script is a task for them, and until it's there everything else works and InOut says "InOut can't see your usage yet".
- Asked 2 points before the budget, with no setting for it.
- Stopped once a week, so a session they start themselves afterwards goes on.
- Raising a budget or taking it away asks them first. Setting or lowering one doesn't.
- No key.
- A session waiting for something (`inout wait`) in a project its budget has stopped stays held until the budget is raised or taken away, the user lets the sessions carry on, or a new week starts. The user starting one session again themselves doesn't let the others go, as the week is still at the budget.

## Known limits

- An agent that can write files could raise the budget in the project's `settings.json` itself, as with InOut's other settings. The question guards against a mistake.
- "At once" leaves a session with a question up, and doesn't come back to it once it's answered.
- Within a week the figure only goes up, as idle sessions send old ones. If the figure drops but the week still ends at the same time, InOut keeps the old one.
- When they sign in to another account, its figure counts from the first reply of a session that had already given the old account's. If every session was opened since, or InOut has restarted, it counts once it goes up and the old one hasn't for an hour. Until then the old figure stands. Two accounts used at once don't take turns: the one that counted first stays while it keeps going up. A budget that stops every session on that account is one way it stops going up, so an hour later the other account can count, and the stop ends if that one is under the budget.

- A project is stopped once a week. A session the user starts themselves after that goes on.
- With "at once", a session's work in the background isn't stopped.
- The message sessions get is Finish up and stop's own. It says the user asked, and doesn't name the budget.

## When my turn comes

After Finish up and stop's own commands, on this branch:

```
go vet ./internal/settings ./internal/protocol ./internal/keys ./internal/acts ./internal/cli ./internal/server ./internal/app ./cmd/inout
scripts/test ./internal/settings ./internal/keys ./internal/acts
scripts/test ./internal/cli -run '(?i)(usage|help)'
scripts/test ./internal/app -run 'TestTheSessionBlockSaysWhyItStopped' -update
scripts/test ./internal/app -run '(?i)(budget|sayswhyitstopped|rename|finishup)'
scripts/test ./internal/server -run '(?i)(budget|theweeksusage|finishup|finishundo|settings)'
```

Then by hand in the throwaway InOut, with a made-up figure piped into `inout usage`.
