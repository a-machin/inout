# Finding old sessions from the palette

This document outlines how the palette finds a session by what was said in it, open or closed. The user remembers a session talked about "CloudFront certificate" two weeks ago, opens the palette, types that, and sees the session with the line that matched, its project and its date. Enter goes to it if it's open, or resumes it in its own project if it's closed.

## What it searches

- Every Claude conversation that ran in a tab of InOut's bar. The list comes from the permanent record of tabs (`tab-record.jsonl`), so a tab that has dropped off the tab history is still found.
- Earlier conversations of the same tab. `/clear` starts a new conversation in the tab, and the record now keeps the ones before it too.
- Closed tabs with no conversation (shells) by name and project only.
- Only what the user and Claude said. Tool calls, their output, thinking, subagents, reminders and compaction summaries are left out. A first prompt written by another session counts, unless it has InOut's own opening ("You are `1B1`").

Conversations started in a plain terminal aren't searched, nor are closed shells of the floats, which the record doesn't have.

A session matches when every word typed is in one message, or in its name, title or project. "kitchen cloudfront" finds a session of the Kitchen Timer project that mentions CloudFront. The whole phrase ranks above the words apart, then the newest first. Text needs at least 3 letters typed. Capitals only matter in accented letters.

## Approaches

1. **One text file of everything said, made by the server, scanned on each search (picked).** What was said is about 2% of a transcript (9 MB of 457 MB in the user's state now), so a plain scan is quick enough. Nothing stays in memory between searches. A file per conversation was tried first and took 2 to 3 seconds a search, nearly all of it opening 500 files.
2. Search the transcripts themselves each time. No index, but it reads hundreds of MB for each letter typed.
3. SQLite with full text search. Quicker on far more data than this, but a new dependency and a second copy of the words in a form that's harder to check.

## The index

- `search/` in the state folder (folder 0700, files 0600): `said-<n>.txt`, one message a line, and `index.json`, which says how far into each transcript we've read. When a conversation goes, the text is written again without it under the next number.
- Text goes through the same `Redact` that Claude's record uses, so keys, tokens and passwords are never written. A message is cut at 64 KB.
- Reading carries on from where the last read stopped, with the reader the links plugin uses (moved to `internal/claude`). What counts as said comes from the weekly improvements digest, which already works that out.
- It's read a minute after the server starts, and when the palette opens. One read at a time, and it rests as long as it works, so it never takes more than half a core. A search meanwhile uses what's been read, and is answered again when the read ends.
- When a transcript has gone (Claude Code deletes old ones) or its tab leaves the record, its text is deleted too. It couldn't be resumed anyway.

## The palette

A HISTORY group after SESSIONS, two lines a row:

```
 HISTORY
 Certificate for the docs site · Kitchen Timer            closed · 09 Dec
   … so the CloudFront certificate has to be in us-east-1, which is why …
```

- Drawing never waits: the window sends the query to the server, and rows arrive in a message. Only the newest query of a window is searched.
- Rows that arrive don't move the highlight the user has put somewhere. The first answer for what's typed picks the best row. A later answer, once more has been read, only moves the highlight if it's on "Ask Claude" because nothing else matched.
- Rows for what was typed before stay until the answer comes, but Enter doesn't take one.
- `alt+t` shows open tabs only and `alt+s` closed sessions only. Pressing it again shows everything. With nothing typed `alt+s` lists the closed ones, newest first. Both work only while the palette is up, and the bottom bar shows them.

## Enter

Open: go to it. Closed: reopened as the tab history does, in its project (an archived project comes back). An earlier conversation of a tab opens as a new tab with that conversation resumed, in the tab's project and folder, because the tab itself has moved on. A harness's old conversation opens as a plain Claude at the top level, as only InOut starts a harness.

## Decisions in the palette

Not built. A plugin can only add fixed commands (`[[commands]]` in its manifest), not rows that depend on what's typed. It would need a new manifest entry and a request the server sends each such plugin with the query, answered with rows, plus a command run with the picked row's id.
