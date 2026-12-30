# Points ticked off

When the user sends a message with three or more separate things in it, InOut keeps them as a list and shows which the session says are done, which it's still on, which it disagrees with and which it never mentioned.

The user's yes: "this is a great idea but it'll be importtnt to think about where this displays and that it tracks all thing snad it's easy to see al the things you said - it also shouldn't get crazy with this because it could flood the user with things they don't care about - but yes if you have answers to those, implement it!"

Example. The user sends "really good! but 1. the map jumps 2. fewer colours 3. where did search go". The session's reply has "1. Done - it stays put" and "2. Disagree - four is the fewest that can be told apart", and nothing about 3. The Session block then says "You said 3 things · 1 no answer · 1 disagreed · 1 done".

## 1. "where this displays"

- **In the Session block**, under what the session is doing, for the session they're looking at and no other. The counts, those the user has to look at first, then the points that aren't settled while there's room. The points give way when the block is short, after the plan's steps, and the line with the counts stays longest.
- **`p` on the Session block, or a click on the line, opens the full list** over the terminal: every point in full, its state and what the session said about it. The plan said enter, but enter there already goes to the session.
- **`m` in the list shows their whole message**, as they sent it, and `m` again goes back.
- **In column 2, only `?1`** in the warning colour, when a session has finished and one of their points had no answer. It goes when they send that session another message or dismiss the point. The points themselves stay.

Considered: the record (`ctrl+shift+o`), which is already long, and a line over the terminal, which would cover their work.

## 2. "it tracks all things" and "it's easy to see all the things you said"

- **Every item gets a line.** A paragraph after the list ("also the footer is wrong") is a point too, with the next number. What comes before the list ("really good! but") has no number, and is at the top of the full list.
- **When the split isn't certain there's no list**, rather than a wrong one. A list numbered 1, 2, 4 is one such.
- **States:** done, being done, not done, disagreed, no answer. The last is only said once the session has finished its turn.
- **Points that aren't settled stay** above the newer list until the session settles them or the user dismisses them with `x`. Done and disagreed ones go when the user sends their next message.
- **Each list has a letter**, which the session is told. A late answer names it ("Point B2: done"), so it goes to the right message however many they have sent since. Bare numbers are only ever about the newest.

## 3. "it shouldn't get crazy"

- **Three or more points, or there's no list.** Two are easy to check by eye. More than 20 is nearly always something pasted, so that has no list either.
- **No toast, notification, sound or purple.**
- **All settled is one line** ("You said 5 things · all done"), and it goes with their next message.
- **Only what they typed counts.** A message another agent typed, a session's first brief, a plugin's delivery, a slash command and Claude's own notices never make a list.

How often: of 4,205 typed messages in this Mac's Claude records, 348 (8%) have three or more points these rules find. 225 are numbered lines, 8 are numbered in one paragraph and 115 are bullets. Some of the 4,205 were typed by agents, which the count can't tell apart. Another 374 (9%) are over 400 characters with no list InOut can see. Those get none in this stage, so unnumbered, run-together feedback isn't tracked.

## How it splits

By rules, with no model (`internal/points`):

1. Lines that start `1.` `2.` or `1)` `2)`, counting up from 1. Bullets and paragraphs between two numbers belong to the first of them.
2. Otherwise the same numbers inside a paragraph, when every one found counts up from 1.
3. Otherwise lines that start `-`, `*` or `•` at the left edge. Indented ones belong to the point above.

A code block's numbers and dashes don't count, nor do quoted lines (`>`).

## How it ticks off

The session is told once, with their message, to give each point a line with its number and a word. InOut reads the reply when the turn ends.

- **Done needs the word.** "1. Done - ..." or "1. Answered - ..." counts. "1. The map no longer jumps" doesn't, and shows as no answer. That's the way round we want it: a missed tick costs them a look, a wrong one costs them the point.
- "Done" with any doubt after it ("but", "except", "not", "after the merge", "for the login page"), on its line, under it (a list after a blank line too), or in a paragraph before the next point, is being done. "Done button: ..." says nothing.
- When two lines for one number disagree, the one that says less is taken.
- Bare numbers count only in the first reply after their message. From then on, and after esc, a failed request, `/clear`, or a message from an agent or a plugin, only "Point B2: done" does, because the session's own numbered list could say "2. Done" about something else.
- A second list sent before the first is answered is asked for by name from the start ("Point B2: done").
- A turn that failed or that the user stopped leaves the points as being done, as does one with work still running in the background.

Only the first 12,000 characters of a reply are read, so an answer after that shows as no answer.

**Known way to be wrong:** a session that numbers its own list "1. Done", "2. Done" in the same reply, about other things. It has been told what the numbers mean, but nothing stops it. And the doubts are a list of words, so "Done" followed by a doubt in words it hasn't got is still ticked, though what the session said shows under it. So is one with a paragraph between it and the list that takes it back, or with the doubt in the reply's last paragraph.

## Token use

Token use: no model, ever. It adds one note to a message that has a list, so it goes through the token use setting.

| | Limit | Measured with Claude Opus on 30 December |
|---|---|---|
| Note, when the numbers are their own | 100 tokens | 89 (68 when the reply has to name its list from the start) |
| Note, when InOut had to number them (bullets, or a paragraph after the list), as it repeats the start of each | 350 tokens | 125 for 3 points, 337 for 20 |
| Any other message | 0 | 0 |

The session also writes a line for each point, about 20 tokens each by my guess, most of which it would have spent saying what it did anyway. Those lines and the note stay in its context.

On **low** no note is added. The list still shows, as splitting and reading the reply cost nothing, and a tick still appears if the session happens to answer by number. Under it is "Off: token use is low", with why in the full list, and a click there opens Settings. Without being asked most sessions won't answer by number, so on low a point with nothing said is "not matched", not "no answer", and column 2 has no mark.

The note goes through the setting's one check, `s.spend.Text(spend.PointsNote, ...)` in `internal/server/points.go`, and is on its list in `internal/spend/list.go`.

## Numbers to meet

| | Limit | How it's measured |
|---|---|---|
| Shown as done when the reply didn't say so | 0 | The replies in `internal/points/match_test.go` |
| Answered in other words but shown as no answer | Under 1 in 5, when the session was asked | The same replies |
| Splitting a 20,000 character message | 5 ms | A benchmark |

## Our picks

- `p`, not enter, opens the list. `x` dismisses a point and `X` a whole list.
- The lists are kept in the tab's record in InOut's state file, with their whole message, so they survive a restart. A list goes from there when it goes from the screen. At most 20 lists are kept for a session, the oldest going first.
- Low token use still shows the list, as only the note costs anything.
- "Not done" is a state of its own, for when a session says so without disagreeing.
- Everything kept goes through `record.Redact`, which takes out what looks like a password or key. It goes by patterns, so it can miss one.
- `?1` comes after `≈2` on a row and before the state, and the points go below everything else under the state line in the Session block, as agreed with the other sessions adding to both.
- A line straight under the last item is a point of its own, unless the items before it run over lines too.
- What an agent leaves unsent in a prompt box counts as the user's if they change it and send it, as does what an agent typed just before InOut restarted.
- Closing a tab loses its points, reopened or not.
- The tab list sent to windows has only the start of each point. The full text is asked for when the list is opened.
- Claude sessions only, as other agents don't pass on their replies this way.

## Left out

Points across sessions or projects, turning a point into a card, sending a follow-up for them, and a model to split unnumbered feedback (stage 2).

## My turn to compile

Once each, in order:

```sh
gofmt -l internal/points internal/server internal/app internal/protocol internal/store internal/claude
go vet ./internal/points ./internal/claude ./internal/server ./internal/app
scripts/test ./internal/points ./internal/claude
scripts/test ./internal/server -run '^(TestPoints.*|TestHook.*)$'
scripts/test ./internal/app -run '^TestPointsBlock$' -update
scripts/test ./internal/app -run '(?i)(points|session|record|listrow)'
scripts/test ./internal/points -run '^$' -bench . -benchtime 100x
```

The fifth writes one new golden screen, `points-block.golden`, to be read before going on.
