# A tour of a finished change

One key asks the session that made a change for a tour of it: up to six stops, in the order that makes sense. Each says what changed, why, and what to check, next to the code it's about.

## Who writes it, and when

| | Costs | Verdict |
|---|---|---|
| The session, when the user asks | one turn with one command in it, only for the changes the user wants to be shown | this one |
| The session, as it finishes | about 600 tokens of output for every session that changed something, and most changes are never toured | no |
| A model call of its own, from the diff | reading the diff, about 10,000 tokens for 1,000 lines | no: it never saw why, so "why" would be a guess |

The user asks with `prefix *`. A question first says what it costs. InOut types one message into the session, by the same rules as [loose ends](2026-12-31-loose-ends-design.md) (at its prompt, nothing half typed), and it answers with `inout tour set`, given the stops as JSON. That's a command and not a tool because a tool's description is in every session's conversation, and this is asked for in few of them.

## Token use

About 250 tokens for the message, 600 to 1,000 for the answer, and the conversation read from the cache twice: about 28,000 tokens of new input for a conversation of 200,000. After an hour's quiet the cache has gone and the whole conversation is read at full price, about 420,000. The question says which it is, or both while InOut can't tell: some sessions' cache lasts five minutes, not an hour. Opening a tour again costs nothing.

It's never asked for by itself. On low it still goes ahead, as the user asked (`tour` in `internal/spend/list.go`).

## True to the code

Each stop has a file, a line number and that line as it is.

- **As it's given:** InOut reads the file. A line that isn't in it, a file outside the session's checkout, or a line with nothing to find it by (`}`) refuses the whole tour, saying which stop and why, so the session puts it right in the same turn. Where the line is there once under another number, InOut puts the number right. Where it's there several times, the number has to be right.
- **As it's opened:** InOut reads the files again, in the server. A line that has moved shows where it is now, "moved from 88". One whose words are in the file more than once, such as `return nil, err`, counts as moved only with the same two lines before it and after it. One that was there once needs only one of those sides, so an edit beside it doesn't lose it. One that isn't there any more says "This line has changed since the tour was written", with the line as it was and no code beside it. One whose words are still there, but maybe as another line, says InOut can't tell. A file that has gone says so.

InOut checks where a stop points, not what it says. The page says so at the first stop.

## What you see

A pop-up over the session:

```
╭ Tour · 2D1 Overlay ──────────────────────── 2 of 5 ╮
│ Esc closes the overlay first                       │
│ Before, esc went to the program under it, so a     │
│ half-typed answer was lost.                        │
│                                                    │
│ overlay.go:88 · moved from 81                      │
│    86  func (o *overlay) key(k string) bool {      │
│    87      switch k {                              │
│ ›  88      case "esc":                             │
│                                                    │
│ Check: does esc still clear a half-typed answer?   │
╰────────────────────────────────────────────────────╯
```

`n` and `p` go to the next stop and back, `j` and `k` scroll, `enter` gives the code the whole pop-up to scroll (`esc` or `enter` goes back to the stop), `r` closes it with "About stop 2 (overlay.go:88): " in the session's prompt, not sent, `w` asks for a new one, and `esc` closes it.

- While it's being written `prefix *` says so. When it's there the bottom bar says so, and nothing opens by itself.
- The Session block's line "See: tour" opens it. A recording of the change is a word on the same line.
- A tour stays with its conversation, through closing and reopening the tab. After more work it says when it was written.

## Our picks

- **The code in the pop-up, not in the side view.** The side view belongs to the session, and can have a page in it already.
- **`inout tour set` checks by the session's own checkout,** or another worktree of the same repo when the command ran there, and follows no link out of it. A session started outside git has the checkout the command ran in. The home folder is never taken, unless it's the session's own checkout.
- **Only finished work.** One stopped by an error or by the user can't be asked. A tour that fails leaves the session finished, as it was.
- **The turn is the tour's alone.** Messages and posts that wait for the session come after it, and plugins aren't told of it: the notes plugin would have a model write the session's record again.
- **Six stops at most,** 60 characters for a title, 300 for why, 200 for the check. No fewest: a small change has one.
- **No mark on the row.** It has nothing for the user to do.
- **`prefix *`,** as a plugin loses its key to one of InOut's, and `T` is the example plugin's.
- **Claude sessions only.**

## Not covered

- A line there twice isn't followed once the two lines on either side of it are edited.
- Claude Code may ask before it runs `inout tour set`, by the user's own permission settings. InOut allows nothing by itself.
- A worktree that has been removed after a merge: its stops say the file has gone.
- A session that's asleep has to be opened first.
