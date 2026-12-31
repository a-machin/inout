# Loose ends

A session that leaves debug logging in, or skips a test, often says so in the middle of a long answer and then gets a clean tick. With this it records what it left behind as it finishes. Its row says "mostly done ✓2" in place of a tick, and one key sends it back to finish them.

It relies on the agent noticing. A plain tick still means only that the agent said nothing.

## What makes one

| Where from | Needs | Counts as |
|---|---|---|
| The session calls `loose_ends` with a line for each | nothing: it works as InOut comes | one each, 8 at most, 160 characters each |
| Its answer to "What didn't you test or check?" | [closing questions](2026-12-30-closing-questions-design.md), asked by hand or by themselves | one, however long |

"Nothing" doesn't count, nor does "Nothing - I ran them all". The answer counts until the session is given something else to do, as from then on it's about older work. The other two closing answers ("To know" and "In the way") aren't unfinished work, so they don't count.

## Token use

Costs are in tokens of new input, reckoned with the price ratios on the closing questions page.

| | Without closing questions | With them on |
|---|---|---|
| Every session | a sentence as it starts, about 45 tokens, and again after `/clear` or each time its conversation is compacted. The tool's description is about 110 more where Claude Code loads every tool whole | the same |
| A session with nothing left | nothing more | one turn, about 15,000 in a typical long session |
| A session with something left | one tool call. In a step with another call that's about 100 tokens of output. By itself it reads the conversation from the cache once more, so about the same 15,000 | both |
| Sending it back | what the message and the work take, only when the user asks. Quiet for over an hour, it reads the whole conversation again, and the pop-up says so first | the same |

So closing questions stay off as InOut comes, and nothing here turns them on. What they add is asking the sessions that didn't think to say.

On low the sentence isn't said (`loose-ends` in `internal/spend/list.go`, stops). The tool is still there, so a session told to use it can. Sending one back is only ever asked for, so it goes ahead (`finish-loose-ends`).

The sentence goes with the plugins' instructions, not in `Instructions` in internal/mcp: that's static, so low couldn't leave it out, and it's 12 characters off the most some versions of Claude Code take whole.

## What you see

- **The row** of a finished session: `mostly done ✓2` in the warning colour. "mostly done" goes where the stage word does and in its place, only with the name whole beside it. Without room it's `✓2`. The count is what says it without colour.
- **The Session block:** "✓ mostly done · 2 loose ends · 14:54", then a row for each. Short of room they go down to none, as the first line has the count. A click opens the pop-up.
- **Claude's record** has them under LOOSE ENDS.
- **Catch me up** says "2 loose ends: debug logging still on in overlay.go" for a finished session, in place of its summary.
- **The finished list and `project_status`** no longer call the session finished: it has "2 loose ends" left, with the first. So a main agent hears of them without anything new to call.
- **Closing it** with `x` asks first, as it does with anything else unfinished.
- **`prefix &`** ("What this session left undone" in the palette) opens a pop-up with them whole: `f` sends the session back to finish them, `enter` says they're fine as they are, `esc` leaves them. Keys do nothing for the first 0.4 seconds.

While the session works, or needs the user, none of it shows but in the record.

## Sending it back

InOut types one message, through the same checks as closing questions (nothing half typed, no question up, at its prompt): that the user wants the loose ends finished, even any it was told to leave before, and to call `loose_ends` with what's still left. Without the part about before, a small Claude tried by hand did nothing, as it had been told to leave them. One that's asleep has to be opened first, and InOut says so. They stay recorded until it does. If it finishes without saying, the row says mostly done again: InOut never takes them off by itself.

"Fine as it is" clears them, and the agent can't put the same words back in that conversation.

## Our picks

- **A tool, not a line looked for in the reply.** Reading replies would be free, but it would guess, and "I left the old table in place" can be the plan.
- **A tool of its own, not a field in `session_notes`.** Notes are for the user to read and a count on the row would then be of both.
- **No action for agents.** A main agent has `project_status` and `send_to_tab`, which do the same.
- **A tick still, not another symbol.** The session has finished. What waits on the user is purple, and this doesn't.
- **Claude sessions only,** as with notes.
- **`prefix &`,** as every letter that fits is taken. In the menu pins moved up beside decisions to make room for it.

## Not covered

- What the agent doesn't notice or doesn't say.
- The pop-up toast as it finishes still says it has finished: it comes before anyone can look, and the row is right.
- After `/clear` they're another conversation's, and don't show.
