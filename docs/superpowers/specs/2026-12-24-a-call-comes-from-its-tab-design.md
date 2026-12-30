# A call comes from the tab it says it's from

A session could set `INOUT_TAB_ID` to another tab's id and be taken for it. It could post to that session's forum, take its answers or read its closed tabs. Only calls claiming to be a main agent, `settings`, `themes` and `report` were checked. Now every call that names a tab is.

## Three answers

InOut looks at the program on the other end of the connection and what started it.

| The program | What happens |
| --- | --- |
| Runs in the tab it names | Taken |
| Runs in another tab | Refused, naming both tabs |
| Can't be told | Refused for now, and you're asked once |

`plugin-tools` and `plugin-instructions` aren't checked. They only list what the plugins have, and an MCP server asks once, as it starts, so a refusal would leave a Claude in tmux without those tools even after a yes. `ask` isn't checked, as it only puts a question to you and already says which program is asking. Nor is `theme-watch`, which only gives colours.

## Where it can't tell

| Case | What InOut sees | What happens |
| --- | --- | --- |
| tmux | The pane's shell is under tmux's server, which is under nothing in the tab | Asked about once for each pane |
| `screen` | The same, with `login` in between | Asked about once for each window |
| Its parent has ended, but it's still in the tab's terminal | Its terminal session is still the tab's | Taken, with no question |
| Its parent has ended and it has a session of its own | Nothing ties it to the tab | Asked about once for that program. A single `inout` command run that way is refused without asking, as it's over before you could answer |
| A container | On Linux, a program under the container's own. On a Mac, Docker's program in place of the real one, if the socket can be reached at all | Asked about. On a Mac that yes would cover everything Docker passes on for that tab |
| The tab it names has closed, as tmux can outlive it | No such tab | Refused, and a Claude is told at its next prompt |
| It ended before InOut looked | Nothing | Refused, saying so |

The first four were looked at with `ps` and `getsid` on a Mac on 24 December. The container row is from how Docker works, not tried.

## The question

It names the tab, the program and what started it. It has no time limit, and goes if the program ends or the tab closes. With no window open the call is refused, saying so, and the next one asks.

- **Yes:** that program and what it starts are in that tab, and no other, until it ends.
- **No:** refused until it ends, without asking again.

Answers are kept in `programs-apart.json` in the state folder, with when each program started, so another that gets the same number isn't taken for it. A restart doesn't ask again. A question still up doesn't hold up an update of InOut: the next server asks it at the next call.

## Never silent

- A tool or command gets the reason as its error.
- A Claude is told at its next prompt, and as it starts, by InOut's hook. It's asked to pass that on if you're waiting on something.
- The Codex hook in docs/agents.md now prints a refusal, which Codex adds to the conversation. A tab whose conversation id InOut doesn't need gives a plain answer in place of an error, so the hook stays quiet there.

After a yes a Claude in tmux also shows its state and gets forum posts. It hadn't since 3 December, when InOut began to take hooks only from a Claude started directly in the tab. Posts reach it with its next hook. InOut doesn't type into the tab to wake it, as another pane may be showing.

## Closed tabs

`closed-tabs`, `reopen-tab` and the two actions like them gave every closed tab to anyone. An ordinary session now gets those it opened, or could have read when they were open. It can't reopen a main agent's, or one in an archived project. Numbers count in the list it was given. In a shell of yours it goes by the program that asked, so an agent you run from a script there gets an ordinary session's list.

## What it doesn't stop

An agent with a shell runs as you. It can cut a program off from its tab and name no tab at all, which looks like you outside InOut. This guards against a mistake, or an agent talked into something, and isn't a wall.
