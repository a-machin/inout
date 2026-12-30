# InOut's token use: low or high

One setting, `tokenUse`. `high` is how InOut works today, and the default. `low` stops what InOut spends tokens on by itself, says so where something is missing, and leaves the rest working. It never changes what the user's own sessions do or which model they use.

Nothing here has been compiled yet. Written from batch-6 at 108d07b5.

## What the user sees

**In Settings**, the first row of Sessions: "InOut's token use", `low` or `high`. The list of groups is settled and InOut's own is last, so the first row of Sessions is the nearest to the top that still fits: what `low` turns off is mostly about sessions. Search finds it by usage, tokens, plan, cost, limit, allowance and summaries. The palette has it too.

What the row says:

> What InOut uses of your plan by itself. On low you may not be told when a session has asked you something, and InOut doesn't write session summaries or Ask answer cards, start the weekly improvements, or send always-there projects their first message. For one summary, press r in Claude's record. What your own sessions use doesn't change, and that's usually far more.

Under it, once there's a full day to go on: "InOut's own calls: about 4M tokens a day, over 3 days. Low turns these off." With no full day there's no number.

**Beside a session**, where its summary goes:

| | On `low` |
|---|---|
| The agent wrote its own summary | As today. It costs nothing extra |
| InOut wrote one earlier | The summary, then a quiet "From 14:02. Not updated: token use is low" |
| There's none | The last prompt, as today, then "Off: token use is low" in place of "No summary yet" |

A click on the quiet line opens the setting. Claude's record has the same line, with enter on it opening the setting and `r` for "summarise once". Prefix then the usual key, or the palette's "Refresh Claude's record", does the same.

**The Asks list**: an Ask with no answer card says "Off: token use is low. Open it to read the answer".

**Weekly improvements**: its page and its settings row say "Off: token use is low" when the weekly run is on. When it's off already, they say what they say today.

## How each thing behaves

| What | On `low` | Switching while it's going | Back on `high` |
|---|---|---|---|
| Session records, answer cards | Nothing is queued | One waiting to start is dropped. One running is ended and its reply thrown away. The last record stays, as a record is only ever written whole | Each session gets its next one after its next turn, so they come back spread out |
| A record asked for once | Runs, showing "Refreshing Claude's record…". A second press while it runs does nothing | Carries on | - |
| Improve prompt | Works, as it's only ever asked for | Carries on | - |
| Weekly run InOut started | None starts, no digest is made, and nothing is said | Its session is ended with its tab and conversation kept, and the run is marked stopped because token use is low | Starts at the next due time, not at once for one that was missed. It never turns on a weekly run that was off |
| Weekly run the user started | Works | Carries on | - |
| First prompt of the harness and standing projects | The session opens and waits. The Session block says "Its first message wasn't sent: token use is low" | - | Sent for sessions started from then on |
| Asking for a project's description | Isn't asked, and isn't marked as asked | - | Asked at that main agent's next prompt |
| Forum wakes | As today until InOut performance holds those marked as able to wait. The rest always wake | Theirs | Theirs |

**Being told a session has asked something.** A record sometimes flags a tab when Claude stopped on a question. On `low` a plain rule does part of that: when the last line of Claude's reply ends in a question mark, the tab is flagged with that line. It reads the reply from the conversation's file, as the record does, and calls no model. It misses a question in the middle of a reply, which is why the setting's words say so.

## The parts

- **`internal/spend`**: `Gate`, `Permit` and the list, as in the contract. Each entry on the list says what it is, what it does on `low`, and, for one that carries on, why.
- **Server**: one Gate, set wherever the settings are taken up (`useSettings`), at start included.
- **Notes plugin**: its own Gate, set from `tokenUse` in `initialize` and `tokenUse/changed`.
- **`oneshot.Run`** refuses an Ask with no Permit, and runs on the Permit's context, so `low` kills the program and what it started, as closing InOut does now.
- **Changing it**: an agent setting `low` isn't asked about, and `high` is, as is clearing it or undoing back to `high`.

## Counting what InOut uses

`oneshot` adds a line to `token-use.jsonl` in InOut's state folder after each call: the day, what it was for, the model, and tokens in, out, cache read and cache written, as claude reports them. Never any text, tab or project. A failed call with no figures adds nothing. The server drops lines older than 35 days when it starts.

The number is the mean of the full days on `high` in the last seven that have any calls. It counts only what `low` turns off, so not an improved prompt. The window reads the file in the background when Settings opens.

## The test that catches something new

It reads the source, so it needs nothing running. It fails on:

1. **A program started** (`exec.Command`, `CommandContext`, `os.StartProcess`, `syscall.Exec`, a pty start) unless its name is written out and is a known plain tool such as `git`, or the function is listed with a reason. `claude` always has to be listed.
2. **A model's web address** anywhere outside tests.
3. **Text added to a session**: a function that types into a tab, gives a new session a prompt, or adds to a hook's answer or the MCP instructions, unless it's listed.
4. **A listed function that's gone**, so the list stays true.

What it prints says what was called, to call `Start`, `Asked`, `Text` or `MayWake` first, and how to list it. It can't see a plugin in another repo, or text added in a way nobody has used before.

## My calls

- An Ask's card stops too, though the user opened the Ask: the card is a second model's rewrite of an answer that's already there.
- The agent's own summary still shows on `low`. The session writes it as part of its work.
- The standing projects' first message is left out rather than typed and not sent, as something half typed stops forum posts reaching the session.
- An older window ignores the setting and shows "No summary yet". An older server ignores it and goes on spending until InOut is restarted, as an install does.
- A value that isn't understood counts as `low` when InOut starts, as whoever wrote it may have meant to save tokens. While it runs, the last one that worked stays. Any capitals are taken.
- Nothing that calls a model can be on the list as carrying on: `Start` and `Asked` refuse such an entry. Only text and waking a session can be.
- An agent that starts the weekly run or anything else on the list is InOut asking, not the user, so it's refused on `low` and told who can.
- The number beside the setting gives calls as well as tokens, leaves out text the model had read before, and is only for what `low` turns off. There's none until a full day has been counted.
- A weekly session that hasn't begun has its tab closed when it's ended, as there is no conversation to keep.
- Whether the user or an agent started the weekly run goes by the process that asked, not by the tab it says it's in.
- A question in a reply still flags the session on `low` when the reply's last line ends in a question mark. That takes no model, and misses one put another way.

## Left out

Shorter instructions, tools, roles and posts, as they save 0.1 to 0.4% and hold safety wording. Subagents, which are the sessions' own. A level for one project.
