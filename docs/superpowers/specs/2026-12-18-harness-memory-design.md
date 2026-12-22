# Harness memory: what's saved, and temporary memories that end

The harness's `memory.md` is a diary. Its instructions say "after every turn, add to it", so on 17 Dec it held 57 entries (about 5,000 tokens, all read by every fresh harness). Of those, 15 were "new session, read memory, waiting for A" or "took A to tab X", and 36 were things `projects_list`, the decisions pane or Jira already says, or work that had finished. Six were worth keeping: three for good and three for a while. Nothing ever ends, apart from folding old days once the file passes 200 lines. At about 350 characters a line, that's around 17,000 tokens.

A wants only meaningful things saved, and some memories permanent and some temporary.

## Approaches

| | What | Why not |
|---|---|---|
| 1 | Change the instructions only | The harness has to notice that something is over and delete it. The InOut main agent's `notes.md` already works this way, and still lists finished work. |
| **2 (picked)** | Instructions, plus end dates on temporary memories, which InOut acts on | - |
| 3 | A JSON file per memory, and a command that compiles them into `memory.md` | It ends memories the same way as 2. Its advantage is several sessions saving at once, and there is only ever one harness. Hand edits to `memory.md` would be overwritten by the next compile. |

A picked 2 (decision d347).

## Goals

- A fresh harness reads a short file of things worth knowing.
- Temporary memories end without the harness having to remember to remove them.
- A can read, correct and delete a memory by editing one plain file.
- Nothing is lost: ended memories are moved, not deleted.

Not doing: a tool for saving memories, JSON files, or automatic tidying for the standing projects' main agents. InOut doesn't restart them fresh, so there's no natural moment to tidy.

## The file

```
# Harness memory

## For good
- Writers stop at the draft. Jira and Confluence edits go to a ticket-editor.

## For now
- Repos in InOut: A asked for a planned project, not made yet. Brief is in projects/inout/. (until 2026-12-31)
- decisions-revamp is finished but still open. (until project decisions-revamp is archived)
```

A "For now" entry is a line starting with `- `, plus any indented lines under it. It ends with one of:

- `(until YYYY-MM-DD)`: it ends once that date has passed (local time), so it's still there on the day itself.
- `(until project <id> is archived)`: it ends once the project with that id is archived, using the ids `projects_list` gives.

## What InOut does

Each time InOut starts a harness (the first one, or a fresh one after it has sat idle), it tidies `memory.md` in the harness's folder first. This is in `harnessFolder`, which both paths already call. Under `## For now` only:

- An entry whose date has passed, or whose project is archived, moves to the end of `memory-ended.md` in the same folder, under a `## Ended YYYY-MM-DD` heading for the day it was moved.
- An entry with no end gets ` (until <today + 14 days>)` added, so you can see and change it.
- An entry naming a project InOut doesn't know counts as ended, because a project id that doesn't exist will never be archived. It goes to `memory-ended.md` like any other ended entry. (my call)

Everything else (`For good`, other headings, text outside entries) is left exactly as it is. A file with no `## For now` heading isn't changed. When nothing changes, the file isn't written. When it is, it's written to a temporary file and renamed over the original, so an editor or a reader never sees half a file. `memory-ended.md` is written before `memory.md`, so a failure in between could duplicate an entry but never lose one. A failure is logged and the harness still starts.

Two writers at once: there's only ever one harness, and InOut only starts a fresh one when the last one is idle (not working or waiting on A). So the tidy never runs while the harness is writing. If A has the file open in an editor, that's the same as today.

## The instructions

The memory section of `internal/roles/builtin/harness.md` is rewritten:

- Save only what a fresh harness would need and can't get from InOut's tools: A's preferences and rules, lessons learnt, and things promised or in progress that have no record anywhere else.
- Never save: sessions starting, reading the memory, taking A to a tab, projects made or sessions started (`projects_list` and `project_status` say so), or decisions waiting (the pane says so).
- Change or delete entries in place, rather than adding a new one each turn. Delete a "For now" entry as soon as it's over.
- Every "For now" entry ends with an `(until ...)`. Prefer the project form when the memory is about one project.
- The 200-line folding rule goes.

`internal/roles/builtin/standing.md` gets the same "what to save, what never to save" lines for `notes.md`.

InOut only copies a shipped role into `~/.config/inout/roles` when no file of that name is there yet, so A's own `harness.md` and `standing.md` don't change by themselves. With A's yes, the builder copies the new memory section into A's files. The rest of A's files stay as they are.

## Carrying the memory over

With A's yes, the builder:

- copies today's `memory.md` whole to `memory-before-2026-12-18.md`
- writes the new `memory.md` from the entries worth keeping, which A sees first

The README's line on the harness's memory is updated.

## Left to the builder

- Where the tidy code lives (a new file beside `harness.go`) and its tests.
- The exact wording of the instructions, in the plain style of the rest of the role file.
