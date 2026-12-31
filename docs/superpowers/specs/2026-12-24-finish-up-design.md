# Finish up and stop

One command in the palette asks every working session to finish the step it's on, commit it, write down where it got to and stop. A page ticks them off, going by git rather than by what the session says. "Let them carry on" starts them again.

The user's words: "yes, I like this - it should be a pallet command only (or an agent tool so the user can ask for it). This would be good if we're reaching end of usage, especially!"

Example: it's Friday at 16:00 and five sessions are working in the Recipe app. The user picks "Finish up and stop · 5" and presses y. By 16:12 four rows are ticked. The fifth says "3 files not committed", so they press enter on it and look. On Monday they open the page and press `c`.

## What the user sees

- **The palette:** "Finish up and stop · 5", with how many sessions would be asked. It asks y or n first. It isn't listed when nothing is working and nobody has been asked.
- **The page** fills the session panel, as Changes does. Picking the command again opens it, for as long as there's anyone on it.

```
╭ Global › Finish up and stop ─────────────────────────────── esc × ╮
│ 2 of 5 have stopped. 1 has work that isn't committed.             │
│                                                                   │
│ ✓ Import recipes · Recipe app                       all committed │
│   The import works, the photos are next                           │
│ ✗ Offline mode · Recipe app                 3 files not committed │
│   Stopped half way through the sync test                          │
│ ◌ Login page · Recipe app                  finishing its step · 4m │
│ ● Photo upload · Recipe app                  waiting for you · 9m │
│ ◌ Release notes · Recipe app             not finished in time · 22m │
╰───────────────────────────────────────────────────────────────────╯
```

- **Keys on it:** enter goes to the session, `c` lets them carry on once they have said yes, `a` asks sessions that have started working since, esc closes. All are clickable in the bottom bar.
- **For an agent:** `inout act finish-up` and `inout act finish-up-undo`, and so `run_action`, which every session has already. No new tool. InOut asks the user in its window before either does anything. The question says how many are working and haven't been asked, and which, what being told costs, and which can't be asked. For carrying on it says how many start and which projects have their budget lifted. See "An agent running it" below.

## What it costs

- **Tokens:** each session is told once, in 1057 characters, about 264 tokens at four characters each. A main agent gets 268 characters more, and the path of a folder. Carrying on is 116 characters, or the words "carry on". The tool list doesn't grow.
- **Time:** with nobody asked, one check of a lock on each hook. Nothing runs on a timer. git runs once as each session stops and once each when the page opens. To measure once it compiles: a hook with nobody asked should take no longer than before, to within 0.1 ms.

## Does it spend tokens without being asked?

**Token use: none unasked.** It only runs when the user picks it, or asks an agent to and then presses y. So it works the same with InOut's token use on low, and is on InOut's token use list (`internal/spend/list.go`) as kept on low.

A budget the user has set counts as them asking (settled by the main agent, forum p52), so it holds on low too.

With nobody asked, the change to the hook adds nothing for a session to read.

When they do run it:

- **InOut calls no model.**
- **Text added to a hook:** about 264 tokens to each session asked, once, and about 92 more to a main agent. One told as it's about to stop takes one more turn, to commit and say where it got to.
- **An idle main agent** isn't woken. If something else wakes it in the 15 minutes, it's told in 294 characters, about 75 tokens.
- **Typed into a session:** only "carry on", when the user lets them carry on, which starts a turn in each that had stopped.

## Who is asked

Every Claude session that's in the middle of a turn, is waiting for the user part way through one, or has work running in the background. One in a float counts, and so do main agents. Shells, other agents and panels don't.

An idle main agent isn't asked, but it's left a note that it only gets if something wakes it in the time allowed. Without that, a session's last report would wake it and it could start the next piece of work.

## How they're told

InOut answers Claude's own hooks, so a session is told after the tool call it's on, in the middle of a turn. If it was about to stop, it's told then, and goes on for long enough to commit. Nothing is typed, so half a prompt in its box doesn't matter.

What a session is told is in `finishText` (internal/server/finishup.go). In short: finish the step you're on and no more, commit what's yours the way this repo does it, don't push, say where you got to with `session_notes`, then stop with a message a new agent could carry on from. A main agent is also told that its sessions have been asked, to take their reports, and to start nothing.

A session waiting on the user is told once they answer it. One that hasn't been reached two hours after it was asked never is, so that answering it on Monday doesn't tell it to stop.

## What a row says

| Row | When |
|---|---|
| ✓ all committed | it has stopped, and git has nothing uncommitted in its folder |
| ✓ stopped · not in git | it has stopped, and its folder isn't in a repo |
| ✗ 3 files not committed | it has stopped, and git lists files. New files count |
| ✗ in the middle of a merge | it has stopped part way through a merge, rebase, cherry-pick or revert, whatever else git says |
| ◌ still to be told | it hasn't used a tool or stopped since |
| ◌ finishing its step · 4m | it has been told and is working |
| ◌ work running in the background | its turn is over but a command or agent of its own isn't |
| ● waiting for you | it has a question up |
| ◌ not finished in time · 22m | 15 minutes have gone. Nothing is done to it |
| ◌ working again | it had stopped and something started it |

A session that hit an error, that the user stopped with esc or whose tab has closed says that before what git says.

The line under a name is the session's newest note if it left one after it was asked, else what its record says it's doing.

## Sessions waiting for something

A session waiting for another (`inout wait`, on its own branch) isn't woken while sessions are asked to stop, or it would start work just after the user stopped everything. `stopsNow` says when that is. The wake is held until the user lets them carry on. It's also let go once every session that was asked has closed, has been started again by the user themselves, or has gone two hours without being told, as when a question was up. A prompt InOut typed, such as a session's report to its main agent, doesn't count as the user starting it.

## Forum posts

A post doesn't wake a session that was asked to stop, or one in a project its budget has stopped. A session in the same project that was idle then counts too, as a main agent often is, until the user prompts it themselves. Otherwise each report would start a turn there, and maybe the next piece of work. The post waits, and comes with the session's next prompt or within seconds of the project no longer being stopped. The user's own post does wake it.

This is by session (`stopHolds`), where `stopsNow` holds every project while one session is still stopped by hand. Posts are how sessions work together, so one they never starts again mustn't keep them from all the others.

## What it leaves for a new agent

The user's words for the budget built on this: "wrap up, write a small file on where they are and how another toally fresh agent would pick it up".

InOut writes that file from the session's last message as it stops: `handovers/<key and name>.md` in the project's folder, which `project_path` gives, or in InOut's state folder at the top level. It has the session's folder and its Claude session id too. A main agent is told where they are. The session doesn't write it itself, as a write outside its repo could stop it on a permission prompt with nobody there. The session is told to put no password, key or token in it. InOut then takes out what looks like one, from the message and the tab's name, more strictly than it does elsewhere: after "password is" or "API key:" the rest of the line goes. It works by patterns, so it can miss one. The files stay on this computer, readable only by the user's account.

Each is written once per time asked, at the first stop within two hours.

For this, the Stop hook now passes Claude's last reply (up to 12,000 characters) to InOut's server. It's used only for a session that was asked to finish up, and otherwise dropped.

## The git check

`internal/gitstate` runs `git status` in the folder the session's last hook came from, or its tab's folder. It's run when the session stops and again each time the page opens, on the server and away from what draws. At most four run at once, each for up to 30 seconds. In the home folder new files aren't looked for, as that reads all of it. If git doesn't answer the row says "git didn't answer", never that it's committed.

## A hook that gives up

`inout hook` stops waiting for InOut after a second, so on a busy Mac it can miss what it was handed. It says so once it has printed Finish up and stop's words. If it hasn't within 10 seconds, the session goes back to not being told, the page says so, and its next hook is handed them again. The same goes for being told to carry on. If it's missed after a tool call and the session then stops, it's told at the stop. If it's missed at the stop itself, the session has just stopped, and isn't told when the user prompts it next. InOut restarting within those 10 seconds loses this, so the page can then say told of one that wasn't.

## Carrying on

`c` asks first, saying how many sessions start and how many projects have their budget lifted. Then it types "carry on" into each session that was told and has stopped, by the rules "Carry on stopped sessions" already has: its prompt box has to be empty. An asleep one is woken and given it as a prompt. One that's still going, or has something half typed, is told by its next hook that the user says to carry on. One that was never told just isn't. The bottom bar says how many.

A session that starts again after it stopped stays on the page as "working again". InOut can't tell the user's own prompt from a report that woke it, and `c` has to reach the second kind. One they stopped with esc before it was told, or that an error stopped first, isn't told when they start it again, and goes off the page.

## An agent running it

The user tells a session "finish up and stop". It runs `finish-up`, and InOut asks them in its window:

```
Ask every working session to finish up and stop?

Each finishes the step it's on, commits it and says where it got to.
Nothing is closed, and you can let them carry on. Being told is about
265 tokens each, 95 more for a main agent, and finishing takes what's left of
the step and a commit. An idle main agent is only told if something wakes it
in the next 15 minutes.

3 are working and haven't been asked: Import recipes, Login page, Photo upload.
```

- **On a no, or no answer,** nobody is told and the agent hears that nothing changed. The same goes for no InOut window being open.
- **On a yes** it does what the palette command does, and the agent hears how many were asked and which couldn't be.
- **It's asked about whoever wants it,** main agents and the harness too.

Our picks:

- **The count and the names are how things stand as it's asked.** A session that starts or stops before they answer doesn't make their yes void, as they said yes to every working session. Carrying on is stricter about budgets: if another project's budget stops it meanwhile, the yes doesn't count, as they weren't told that one would be lifted.
- **A yes to carrying on is for everyone asked by then,** as `c` on the page is, though the question names those asked when it went up.
- **The asking session is asked too.** It's working, and they said every one.
- **No new tool.** It's two names in the list `inout act` prints.

**Token use: none unasked.** It's the palette command's own cost, and only once the user presses y: 1057 characters or about 265 tokens to each Claude session, about 95 more to a main agent and about 200 to another agent, then the turn each takes to finish. The two new lines in the list `inout act` prints are about 55 tokens, for an agent that asks for the list. Low changes nothing.

## Our calls

- **It asks y or n in the palette.** It's one key, and it interrupts every session.
- **An agent running it asks the user in the window.** An agent that misread them would stop everything, and `finish-up-undo` types into every session.
- **15 minutes, with no setting.** A constant, `finishTime`.
- **Main agents are asked at the same time as their sessions.** A stopped main agent is woken by a report, so it doesn't have to outlast them.
- **The page is in the session panel.** Only Overview and Catch me up have the whole window (rule 6 of the design guidelines). It has no key of its own, as the user asked, though that rule gives a page one.
- **It's kept over a restart**, in `finishing.json` in the state folder, as `c` may be pressed days later.
- **"All committed" is about the folder.** Two sessions in one folder both show its uncommitted files, and so do edits the user made there themselves.

## Left out

- **Starting it by itself near the end of usage.** InOut can't see that coming: it only learns of a limit from the session that hits it (2026-12-24-limit-once-design.md), and by then nobody can commit. For the same reason there's no warning today to offer this from. Claude Code gives its status line how much of the limit is used, for a claude.ai login. Reading that is where this would hook on: at a set percentage, a notification that offers the command. To check when it's built: what the status line is sent in the version then current, and that InOut can read it without replacing a status line the user has set.
- **"Nothing new starts until Monday"** from the picture. It would mean refusing new sessions, scheduled runs and wakes.
- **A notification once they've all stopped.**

## Known limits

- A session is counted as told when InOut answers the hook. If the hook had given up waiting (a second), it wasn't, and the row says "not finished in time".
- An agent's yes to carrying on is checked against the budgets just before it acts. One reached in the instant between is lifted without having been named.
- Asking every session again makes the ones a budget asked yours, so raising that budget no longer starts them. Neither the palette's question nor an agent's says so.
- A session that works in a second folder is only checked in the last one it was in.

## When my turn comes

Run from the worktree, in this order, stopping at the first failure:

```
go vet ./internal/claude ./internal/gitstate ./internal/protocol ./internal/keys ./internal/acts ./internal/mcp ./internal/cli ./internal/server ./internal/app
scripts/test ./internal/claude ./internal/gitstate ./internal/keys ./internal/acts
scripts/test ./internal/app -run 'TestFinishUpPage' -update
scripts/test ./internal/app -run '(?i)(finishup|finishsays|keysset|showseverywhere|carryon|signedout)'
scripts/test ./internal/server -run '(?i)(finishup|finishundo|carryon|handsover|hookstop)' -bench 'FinishUpWithNobodyAsked'
```

`-update` writes only `internal/app/testdata/finish-up.golden`, which I then read against the picture above. The run after it compares against that file.

By hand, in a throwaway InOut. All of its folders are in the session's scratchpad, and its Claudes are the demo script's fake one, so it spends no tokens. InOut leaves Claude Code's hooks alone while `INOUT_STATE_DIR` is set.

```
T=<scratchpad>/try
export INOUT_STATE_DIR=$T/state INOUT_CONFIG_DIR=$T/config INOUT_DECISIONS_DIR=$T/decisions INOUT_SOCKET=
go build -o $T/inout ./cmd/inout
scripts/seed-demo fakebin $T
```

Then its window opens in a tab of my own, `scripts/seed-demo` fills it, and I run the command on three fake sessions: one with everything committed, one with a file left, one that keeps working. I check the ticks, the files in `handovers/`, `enter`, `a` and `c`, and that a no asks nobody. Then I quit that InOut from its own palette.

The agent half, on `finish-up-agents`:

```
scripts/test ./internal/acts
scripts/test ./internal/server -run '(?i)(finishingup|carryingon|yesfirst|carryon)'
scripts/test ./cmd/inout -run '^TestLittleIsSetUpAtStart$'
```
