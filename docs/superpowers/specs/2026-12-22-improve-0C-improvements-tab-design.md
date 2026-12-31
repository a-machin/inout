# Improvements tab: design

This document outlines the screen where the user reviews what a weekly run wants to change in their instruction files. The calls in it are Claude's, recorded in the decisions pane (group "Weekly improvements build").

## Why

A weekly run ends with a branch of proposed edits to CLAUDE.md, skills, memory and settings. The user asked for "a diff of everything the session is changing, viewable like a git diff, with a short summary of the key highlights on top", and a way to ask the session about it.

## What the user sees

`ctrl+b I` opens the global float on the Improvements tab. `ctrl+|` opens the float on whichever tab it was last on.

```
 Weekly improvements 2026-W52 · ready 22 Dec 09:41        5 changes · 1 to accept · 1 to reject · 3 left
 - Kept being asked to drop em-dashes: the writing rule now covers commit messages
 - Test runs were started by hand after each edit: the builder role now says to run them
────────────────────────────────────────────────────────────────────────────────────────────────────────
 .claude/CLAUDE.md
   1  will accept   @@ -12,3 +12,4 @@ ## Writing in my voice
      Em-dashes were corrected in several sessions.
       Never do:
      +- Em-dashes in commit messages, just use `-`
▎  2                @@ -40,6 +41,8 @@ ## Talking to me
▎    ...
 .claude/settings.json   look closely: this can run something on this machine
   1                @@ -3,2 +3,3 @@
────────────────────────────────────────────────────────────────────────────────────────────────────────
 Write 1 change to your files and reject 1? 3 stay for later. y/n
```

- Summary: `summary.md`'s "Highlights", five bullets at most and never more than a third of the height.
- Diff: every file in one scroll, added lines green, removed lines red, each with its `+` or `-`. Long lines wrap. The change the cursor is on has the selected background on its header and a bar down its side.
- Under a change's header, the reason for it from `summary.md`'s "Changes", when there is one. `inout improve ready` reads the file with the same code (`improve.ParseSummary`), so a summary that passes shows here in full.
- The keys are in InOut's bottom bar, as in the board.

### Keys

| Key | What it does |
|---|---|
| `j` / `k`, arrows | next, previous change |
| `J` / `K`, shift+arrows | next, previous file |
| page up / page down, wheel | scroll without moving the cursor |
| `a` / `r` | mark this change to accept or reject, and move to the next. The same key again takes the mark off |
| `A` / `R` | the same for the rest of the file |
| `E` | mark everything left to accept, except what can run something on this machine (below) and changes to lines where the user rejected one before (`A` leaves those out too, and they say so under their header) |
| enter | asks, then applies every mark in one go |
| `s` | go to the session |
| esc | cancels the question, else closes the float |

`r` rather than the `x` the brief started from, because `x` closes things everywhere else in InOut (design guidelines). With vim keys off in the settings, `j/k/J/K` do nothing and the arrows are left. A change can be picked with a click, and the hints in the bottom bar can be clicked.

Marks are held by the tab's program until they're applied. They follow a change by its `id` (made from its content), not its number, so they survive the session committing again. A mark comes off when its change is rewritten, dropped or decided from the command line, and the tab says so. They're also lost if the program stops (an InOut update, a restart of the machine). Nothing has been written at that point, so all that's lost is the marking.

Everything that would go into a file is on the screen. A proposed line can hold escape sequences, zero-width characters or ones that reverse the text, which a terminal hides. They're spelt out (`␛`, `<U+202E>`), so nothing can be accepted unseen.

### Applying

One call for the whole review:

`inout improve apply <id> --hunks <path>:<n>,... --reject <path>:<n>,... --head <commit> --json`

- `--head` is the commit the user was looking at. If the session has committed since, nothing is written. The tab re-reads the diff, keeps the marks whose change is still there, and says to check again.
- A change that couldn't be applied because the file has changed since goes back to having no verdict, with "couldn't apply: <reason>" in red on its header until the next apply.
- Changes with a verdict say `accepted` or `rejected`. An accepted one can't be marked again.
- A file with a `blocked` reason shows the reason, and its changes can't be marked or counted.

### Changes that can run something

`~/.claude/settings.json` holds hooks and permissions, so a wrong line there runs a command or lets one run without asking. InOut's `settings.json` names programs to run, any file in a skill that isn't `.md` can be a script, and a `SKILL.md` can set hooks, allowed tools and a shell in its front matter. A skill's text can also hold commands Claude Code runs as it loads the skill (!`command`, or a code block opened with ```!). Those count when they change, and so does any file that becomes one that can be run. `inout improve diff --json` marks all of these `closerLook`. The file line says "look closely: this can run something on this machine", `E` leaves it out and says so, and the question before applying names it.

### Going to the session and back

`s` writes `focus.json` (the path, number and header of the change the user is on), then asks InOut to go to the session, which closes the float. The session answers "why this one?" from `focus.json`. `ctrl+|` comes back to the tab with the cursor where it was. `focus.json` is also written whenever the tab goes out of sight, so it's right when the user reaches the session another way.

When the session's tab is closed, a line under the title says so and `s` isn't in the hints.

### Which run

The newest run that's `ready` or `applied`, by `started` in `run.json`. A newer one that isn't there yet gets a line under the title:

| Newest run | Line |
|---|---|
| digesting or analysing | "A new run started 22 Dec 09:03, 2 changes so far" |
| ready, while marks are held on the one shown | "A newer run, 2026-W53, is ready. It shows once your marks here are applied or taken off." |
| failed | "The run that started 22 Dec 09:03 failed: <error>" |
| discarded | none |

With no finished run, that line is the whole screen. With no run at all: "No weekly review yet." and what will show here. A folder without a `run.json` is a run being made, so it's skipped. One whose `run.json` can't be read is left out and named.

The tab re-reads when it's shown and every three seconds while it shows. It reads nothing while it's out of sight.

## Not in this version

Each is a card on the board: the session beside the diff, a list of older runs, reopening a closed session from the tab, and enter on a notification opening the tab.

## How it's built

A built-in plugin, `internal/builtin/improvements`. Its main process only answers InOut's `initialize` and `shutdown`. The tab is a Bubble Tea program, shaped like the board's (`internal/boardview`).

It reads `run.json` and `summary.md` itself. Everything else goes through two small interfaces so tests can fake them: `Improve` (the `inout improve diff` and `apply` commands) and `Window` (go to a tab, is it open, esc unused). It never quotes a transcript, as it only reads the diff and the summary. An apply is never cut off part way, however long it takes; reading a diff is given up on after 30 seconds.

## Approaches considered

| Choice | Options | Picked |
|---|---|---|
| Diff and session | Split the float in InOut's core (250-400 lines in `internal/app`, each half 68 columns at 200 wide); switching | Switching. Side by side isn't small, so it's a card with what it would take |
| Reaching the repo | Import `internal/improve/repo`; run `inout improve` | Run the command. It's the agreed contract, and the tab doesn't wait for that package to exist |
| Applying | Write as each key is pressed; mark, then apply once | Mark, then apply. One commit for each review, and a slip of a key writes nothing |
| Drawing the diff | A library; our own | Our own. Nothing in `go.mod` draws one, and the hunks arrive already split |
| Marks | Kept in the run folder; kept by the program | The program. Another file in the shared folder isn't worth it for re-marking a handful of changes |

## Added after the second review

- A run also stays up while a change on it couldn't be applied, so the reason can be read. Rejecting that change lets a newer run show. When a newer run is ready, the question says that what's left won't be shown again, not that it stays for later.
- A mark comes off when its change gets a new verdict from the command line, whichever verdict it is.
- When a read takes the question down, a late `y`, `n` or esc does nothing and what the read said stays up.
- `E` also leaves out binary files, as their content can't be shown. `a` still takes one.
- An apply runs in its own process group, so closing the tab doesn't stop it part way.
- A `run.json` that can't be read only holds the tab on its run while that run has marks.
- A new file that can be run says so, once `diff --json` has `executable` for it.
