# Reading an agent's status signal

23 December 2026. A package, `internal/progstatus`. Nothing in InOut uses it yet.

Coding agents can tell their terminal what they're doing by printing an escape sequence, OSC 7501: idle, working, blocked, done or error. This package turns those bytes into a state for the tab. It follows [the Program Status Protocol, revision 0.4](https://www.superlogical.com/rex/docs/build/program-status.md). Section names below are that spec's.

For example, Codex prints `ESC ]7501;state=blocked:app=codex:kind=permission ESC \` when it wants a command approved, and the package answers "blocked, on permission, from codex".

## What it's used through

A `Tracker` for each terminal. Whoever owns the emulator gives it:

- `Handle(data, replay)` for each OSC 7501, with what x-vt's `RegisterOscHandler(7501, ...)` gives a handler. It returns what to write back to the program ("" for nothing) and how a turn ended, if that report ended one.
- `Exit()` when the program exits, `Prompt()` at OSC 133 `A` (a new shell prompt), `Reset()` at `ESC c` (a full reset).

and reads `Status()` for the tab or `Records()` for everything reported. It isn't safe for use from several goroutines at once: call it under the lock that guards the emulator. It knows nothing of x-vt; `emulator_test.go` has the few lines that join the two.

The reply is returned, not written, so reading reports doesn't switch answering on. Claude asks once at startup, and starts reporting in every tab once it's answered.

## A tab's state

No report means unknown (""), never idle or done.

1. If any record is blocked, the tab is blocked. The main record's block comes first, then the child updated last.
2. Otherwise it's the main record's state.
3. With no main record, it's working if a child is working, otherwise unknown.

Why not the main record alone: Codex reports its "do you trust this folder?" question as a child, `startup/trust`, before it has any main record. Read from the main record alone that tab is unknown while it waits for an answer. The spec says of a blocked child under a working main record that "Both are true, and the terminal decides which to show". Blocked is the one that needs somebody, and it also holds typing back.

Children that are working don't change an idle or done main record, but `Status.Working` counts them, so a tab needn't look finished while subagents run. `Status.Main` is always the main record's own state.

## How a turn ended

`Handle` returns this with each live report, from the main record's state before and after it. It isn't left to the caller to compare: one write can hold `done` and then `idle`, which would read as stopped.

| From | To | Answer |
|---|---|---|
| anything else | done | Finished |
| anything else | error | Failed |
| working or blocked | idle | Stopped: cancelled, or finished by an agent that never says done |
| done or error | idle | nothing ended: the result has been seen |
| working or blocked | unknown | nothing said: the record was cleared, or the program went |

The spec has a cancelled program report idle, and one that finished report done. An agent that never sends done looks the same either way, and nothing in the protocol tells those apart. So "Stopped" is never to be shown as "finished". An error and an Esc, which InOut's hook code leaves at working, are both told apart from working here, if the agent reports them.

Codex at rust-v0.178.0, from its source:

- It doesn't ask first: it reports whenever its output is a terminal, except on old VTE versions.
- It sends all five states, with a kind on blocked. The pull request that added this sent only idle, working and blocked, but the release has more.
- A finished turn is done, a failed one error, one stopped with Esc idle. Done and error turn to idle once it takes them as seen.
- It reports only when its state changes.
- It clears every record on exit, on suspend and while an external editor has the terminal, then reports again.
- It sends no `msg` or `title`.

A done or failed child doesn't show in `Status`. `Records()` has it, also after the program exits.

## Replayed output

`term.Attach` builds the emulator from the holder's saved output, up to 8 MB, sent as the first Output frame. Every handler runs over it again, and `pumpInput` sends whatever the emulator replies to the program.

- **No reply is given to a replayed query.** It would be typed into a running agent.
- **The last replayed state is kept, and marked `Replayed`.** The holder saves everything the program prints, in order, so the last report is still the program's word, even if it was working when InOut stopped. Codex reports only changes, so dropping it would leave an idle Codex unknown until its next turn. The mark means "true, but not news": no sound, no notification, no "just finished". The next live report on that record takes it off.
- If the saved output has lost its oldest part, a report in that part is lost. An agent that reports only changes can redraw more than 8 MB in one long turn, so after a restart its tab can be unknown until its next report. If only a child's `working` is left, the tab is working though the main record had finished. `store.Modes` solves the same problem for terminal modes by saving them. Records could be saved the same way, but nothing here takes them back yet.
- Exit, prompt and reset are applied in a replay as they are live.

**The first attach to a program InOut has just started isn't a replay.** The holder starts the program before the server connects, so what it printed meanwhile, which can include the query, is in that same first frame and nobody has answered it. Pass `replay` as false there (`Tabs.launch`) and true when joining a program already running (`Tabs.bringBack`, `attachWaiting`). Otherwise Claude may miss its answer when the Mac is busy.

`term.Attach` can't follow this as it is. It needs to be told which kind of attach it is, the handlers have to be registered in `newTerm`, as `readFrames` starts before `Attach` returns, and replay ends after the first Output frame.

A query printed while no server was connected isn't answered: it can't be told from one that was.

## Events that drop records

Exit and prompt drop working, blocked and idle records and keep done and error. The spec leaves idle to the terminal ("MAY drop"): the program that was idle has gone, and idle would say it's ready to be typed to. A full reset drops everything. A soft reset and the alternate screen change nothing.

A prompt is only known if the shell prints OSC 133, and InOut doesn't set that up. An agent killed in a plain shell tab gives neither event, as the tab's own program is the shell, so it stays at working. Whoever joins this up should also call `Exit()` when `Term.Info` says the shell is in front again.

## Limits

All from "Limits". A report that breaks one is discarded whole and changes nothing.

- **4096 bytes.** The handler gets the text between `ESC ]` and the terminator, not which terminator it was (`ESC \` is two bytes, BEL one). The limit is 4092 bytes of data, which is 4096 with the longer one. A 4096-byte report ended by BEL is one byte over that and is discarded, which the spec allows ("Terminals MAY choose lower limits"). The largest real report is under 3300.
- **256 records**, the one updated longest ago going first. So 256 children newer than the main record push it out.
- Every well-formed pair is checked, also one a later pair with the same key replaces. A malformed pair is skipped, however long it is.
- An `app` over 32 bytes breaks a limit, so the report is discarded. One with a wrong character is only treated as absent.
- Text that isn't valid UTF-8 counts as not decoding.

`msg` and `title` are as the program sent them. Before showing one, pass it through `Shown`, which takes out text-direction overrides and characters that draw as nothing ("Security").

## What the emulator does first

- A whole 4096-byte sequence gets through. x-vt's buffer is 4 MB.
- Replies come out in the order the questions were printed, as each handler writes to one pipe and one goroutine reads it. So registering a handler is enough for the status reply to come before the device-attributes one. The holder does drop input once 64 pieces are waiting for a program that has stopped reading, so a reply can be lost, but not overtaken.
- x-vt drops most control characters written raw inside a sequence, so the package can't see them: `wor`, a line break and `king` arrive as `working`. CAN and SUB abandon the sequence. Those inside base64 text are seen, and refused.
- A sequence cut short by another escape sequence is handed over as if it had ended there, so a report cut off after `state=done` counts. x-vt also takes the one-byte terminator 0x9C.

## Not here

OSC 7577 (resuming), mapping OSC 9;4 progress, joining it to `internal/term`, delays before showing idle, and limits on how often a state may cause a sound.
