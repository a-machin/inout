# Stopped sessions say so

A Claude session whose turn stopped part way through used to go on saying "working". This is how InOut finds out, and what it shows.

## What tells us

Claude Code runs a hook for each, and InOut only goes by those. A session that is quiet is never taken as stopped.

| What happened | Hook | State |
|---|---|---|
| The turn finished | `Stop` | `done`, or `working` with a count while commands or agents it started still run |
| A request failed, or it reached a usage limit | `StopFailure` | `error`, with why |
| The user pressed esc | `Interrupt`, source `user` | `paused` |
| Something else interrupted it | `Interrupt`, any other source | `error`, "interrupted" |

Why is a few words: "usage limit until 9pm", "needs signing in", "Connection lost mid-response". The time is the one Claude Code gives, as it gives it.

An older Claude Code stops at its start to ask about a hook it doesn't know, so the two new hooks are only added to its settings when `claude --version` is 2.1.335 or later. InOut adds them when its server starts. A session that was already running gets them when it is next started.

## What the user sees

- `error` waits on the user as a question does: `✗` in red in the lists, counted with what needs you, in Overview's Waiting and at the top of Catch me up as "stopped: usage limit until 9pm", with a toast and a notification.
- `paused` shows a muted `‖` and "paused 5m", and has its own group at the end of Catch me up. No toast, no notification: the user did it.
- `working` with something left in the background says "working 2m · 2 in the background".

The next prompt clears either.

## What agents see

- `list_tabs` and `project_status` give the state, `stopped` (why) and `background` (how many).
- A session's main agent is told in the forum when it stops on an error (only a session with a key: one the user started themselves is theirs), once for each prompt, with how to start it again, and to tell the user rather than keep restarting it if it happens again. At a usage limit it isn't woken for it, as it has reached the limit too.

## Not covered

- Nothing starts a session again by itself, and nothing wakes a main agent when a limit ends.
- Pressing esc with a message already queued starts that message with no hook, so the row says "paused" until the first tool runs. A prompt sent the moment after esc can do the same.
- If a background agent asks for a permission after the session stopped, the row says "working" once that is answered.
- A process that is killed is still told as "its program exited", as before.
