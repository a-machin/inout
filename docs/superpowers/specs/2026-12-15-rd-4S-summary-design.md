# 4S Session summary - design

This is the design for the Session block at the foot of column 2 in round two. A asked for it to be "the session summary we had before in nvim float term original, but obviously more streamlined", with notes the agent can add (feedback 7), and without key hints in it (feedback 5). A is away, so the choices below are Claude's calls and are in the decisions pane.

It's done when a session that was never told to keep a record still shows a useful summary, and an agent's note appears there when it calls the tool.

## What A sees

```
╭ SESSION ──────────────────────────╮
│ 5K1 Text box · builder            │
│ ◌ working 2m · Edit pane/text.go  │
│ Building the answer box in the    │
│ decisions pane, with vim keys.    │
│ Now: wiring vim keys into the box │
│ Plan ▰▰▰▱▱ 3 of 5                 │
│ Claude's notes · 14:02            │
│ - Left paste out, it needs a      │
│   server change                   │
│ - Check ctrl+c in the box first   │
│ Context 38% · ◆ 1 decision        │
╰───────────────────────────────────╯
```

| Line | From | Rows |
|---|---|---|
| Name and role | the tab | 1 |
| State, since when, the tool running, a plugin's label | the tab, as now | 1 |
| What it's for | the agent's record, else the built-in summary | up to 3 |
| Now, or the question it's asking in purple | see below | 2, a question 3 |
| Plan bar | the agent's plan, else the built-in summary's tasks | 1 |
| Claude's notes, with when they were written | the new tool | a heading, then each note whole when there's room, else up to 2 rows a note |
| Context, and open decisions | as now | 1 |

- A line with nothing to say is left out.
- "Asked", "Branch", the link count and the block's last row of keys go. `tab` no longer walks links in the block. The record still lists them, and prefix `l` has the links list.
- Open decisions stay on the context line. They take no extra row and a click on them opens the decisions.
- **Waiting on A:** what Claude asked (`NeedsYou`), or the line it flagged the tab with (`Look`), takes Now's place in purple.
- **Nothing to say yet:** A's last prompt in quotes, muted, up to 2 rows, where the summary goes: `"fix the login redirect"`. It goes as soon as there's a summary (main agreed this in p327: it fills a gap, where "Asked" was on every session all the time). With no prompt either, "No summary yet". This is also what A sees with "Claude's record" off and no record kept.
- **The forum, the board and the notes tab** aren't sessions, so the block doesn't describe them.
- **A shell:** its name, the command running in it (`$ make test`) when there is one, and its folder.

### Where the words come from

There are two sources. The agent's own record is what it writes with `decisions_session`. The built-in summary is what InOut writes after each turn with a small Claude (Haiku unless A changes it, on by default, and "Claude's record" on the settings page turns it off). The block doesn't use the second one today.

- Each field is taken from the agent's record first, and from the built-in summary when the agent's is empty. So a session that only gave itself a title still gets a summary.
- Now is the exception. If the agent's is from before A's last prompt, the newer of the two is used. An agent that wrote "researching" three hours ago shouldn't hide a summary from a minute ago.
- **Older than the last prompt:** "Now:" becomes "At 14:02:", with the time it was written. This covers a run that failed, the setting being off, and the turn still going. With no now line but an old summary, the line is "As of 14:02" in muted text.
- **After `/clear`:** the built-in summary belongs to the tab's notes, so it outlives the Claude session it was about. Each one will now say which session it's from and when the turn it read ended, and one from another session isn't shown. Files from before this change have neither: they're shown, dated by when the file changed.

### Height

The block is as tall as what it says, between 7 rows and half of column 2 (never capped below today's 11). Column 2's list gets the rest.

The notes show whole when everything fits; when it doesn't, each is cut to 2 rows first. When it still doesn't fit, notes give way first: the last row says "+2 more notes" and the record has them all, and with no room for even one note a row says "5 notes from Claude". Then the summary drops to 2 rows and 1, then Now to 1, then the notes row goes, and then rows go from the bottom. The close question takes over the block as it does now, and the block is never shorter than the question.

## The agent's notes

A tool on InOut's own MCP server:

```
session_notes { notes: string[] }   // the whole list; [] clears it
```

- Each call replaces the whole list, so there are no ids to keep and the agent has to think about what's still true.
- At most 5 notes of 160 characters each, plain text, one line each. Too many or too long is refused, saying the limit, so the agent rewrites it. Cutting it would leave A half a sentence.
- It takes no tab id: a session can only write its own. A Claude in a scratch shell, a pin, a plugin's space or a panel is refused, as it has no Session block. A subagent shares its session's tab and InOut can't tell them apart, so the description says the main session only.
- The notes belong to the Claude session. A restart, a reload, and closing and reopening the tab keep them. After `/clear`, or with a new Claude in the tab, they don't show.
- **A clears them with prefix `X`** (4R's letter), the palette, or a click on it in the bottom bar while the Session block has focus. It doesn't ask first. With none, the bottom bar says "No notes from Claude to clear".
- A note A cleared doesn't come back: if the agent sends the same words again in that session, InOut leaves it out and tells the agent so.
- It doesn't toast, flag, sound or take keys.

What tells an agent when to use it (the tool's description, as Claude Code can cut long server instructions):

> Puts up to 5 short notes in your session's summary in the user's window: what they need to know about this session and can't see elsewhere, such as a choice you made that they may want to change, something you left out on purpose, a risk, or what to check first. Each call replaces the whole list, so send every note that's still true; an empty list clears them. Not for progress, what you're doing now, your plan, links or questions: those have their own places. Main session only, not a subagent.

## The full record (`ctrl+shift+o`)

- Claude's notes get their own section under Now, in full.
- It opens for every Claude session, so prefix `R` covers what prefix `C` ("Claude's summary") showed and `C` goes (main asked for one of each, p351). With nothing written yet it says "Nothing written yet. It comes after its next turn."
- What the agent's record leaves empty is filled from the built-in summary, as in the block. From the built-in summary it also gets what a plan step is doing or what blocks it, links the agent's record doesn't have, DECIDED and DETAILS at the end, and an Ask's QUESTION at the top with its answer under ANSWER.
- `y` copies it all as text. The sessions under this one and the hashtags, which `C` had, are left out: column 2 lists those sessions.
- Plan notes, decisions and details can be long, so the window asks for them when the record opens and again when the summary changes, rather than getting them with every tab list.
- Its foot of keys, "o / esc close" on its border and "d to answer" go, as the bottom bar has them. 4R makes hints in floats clickable (p325). Clicks on a link or the decisions line stay.

## Approaches considered

1. **The server reads the built-in summary's file, as it does the agent's record (picked).** It's checked every 2 seconds with the tab's other facts and read only when it changed. It works with the notes plugin stopped, and there's no plugin protocol change.
2. The notes plugin pushes the summary through a new plugin method. Cleaner ownership, but it needs a new public method and the server would have to save what it was given across restarts.
3. The window reads the file. The window reads no session files today and would need the repo and note rules the server has.

For notes: saved with the tab (picked), rather than a file beside the record, because pins already work this way and a restart or reopen already carries them.

## Not in scope

- What the small Claude is told to write, or what it costs. It reads one turn each time (about 20,000 bytes at most), and A can turn it off.
- The notes plugin's own views (4Q), the prefix menu and README key tables (4R), and column 2's rows.
