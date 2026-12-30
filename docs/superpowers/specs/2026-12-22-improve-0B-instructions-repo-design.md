# Instructions repo: design

This document outlines how InOut keeps the user's instruction files (CLAUDE.md, skills, memory, roles, settings) in a git repo, and how a weekly run's proposed changes are shown and accepted.

## Why

The user's requirement (22 Dec): the instruction files are "a git repo with commits on changes so that we don't lose information". The weekly run also needs somewhere to propose changes that aren't live until the user accepts them.

## What it does

- `inout improve commit` records every edit made to a listed file since the last commit. It never changes the user's files.
- A run gets a branch `run/<id>` in its own folder. A session edits there, so nothing is live.
- `inout improve diff <id>` shows the proposed changes, and with `--json` numbers them. `inout improve apply <id>` writes the chosen ones to the real files, as one commit.

Not in scope: the timer, the session, the tab, undoing an accepted change (git has it), pushing anywhere.

## The repo

Git folder `$INOUT_STATE_DIR/instructions.git` (mode 0700, as settings files can hold tokens), work tree `$HOME` or `$INOUT_INSTRUCTIONS_HOME`. `~/.git` is never used: every call passes `--git-dir` and `--work-tree`, drops inherited `GIT_*` variables and ignores the global and system git config, so signing, hooks and diff settings can't change the result. The repo's own config turns off signing and hooks too, for the commits a session makes on a run branch.

### How a commit is made

InOut walks the listed paths itself, compares each file with the last commit, and writes the tree with git's plumbing (`hash-object`, `update-index --index-info`, `write-tree`, `commit-tree`, `update-ref`). It doesn't use `git add`:

- `git add .claude/skills` fails for everything when one skill folder is itself a git repo with no commit ("does not have a commit checked out"), tried 22 Dec in a throwaway home.
- `git add` follows global ignore files, so a listed file could go missing without a word.
- The walk only opens the listed folders. The rest of `$HOME` is never read.

### The list

A text file, `instructions.git/track`, made on first use with the defaults from the project's decisions. One path a line, relative to home; `*` is one name or part of one, `**` is everything below, `!` leaves something out, `#` is a comment. A line that can't be used (absolute, `..`, or starting with `**`, which would read all of `$HOME`) stops the commit with an error naming the line, rather than quietly tracking less.

Taking a path off the list drops it from the newest commit. The file and its history stay.

### What stays out, and is named

| What | Rule |
|---|---|
| Looks secret | `*.env`, `*token*`, `*secret*`, `*credential*`, `telegram*`, any case, on the file's name and any folder below the listed one. A project folder's own name doesn't count, or a repo called `token-service` would lose its memory files |
| Never tracked | `.claude/hooks/**`, `.claude/projects/**/*.jsonl` |
| Symlinks | the link itself and anything below it |
| Too big | over 1 MiB |
| Can't be read | a file or folder InOut has no permission to read |
| A git folder | `.git` inside a skill. The skill's files are tracked |

`.DS_Store` and `node_modules` are ignored without a line. A file already committed that grows too big, becomes a symlink or can't be read keeps its last committed version, so it never shows as deleted.

This goes by name, not content. A token pasted into `~/.claude/settings.json` is committed, to a folder only the user can read, on the machine it was already on.

## A run

`StartRun` commits hand edits, picks the id (ISO week, then `-2`, `-3`), makes `run/<id>` and its worktree at `improvements/runs/<id>/tree`, and keeps the commit it started from in `refs/improve/base/<id>`.

A diff is always base to the tip of the run branch, with every option that affects numbering fixed. The user can ask the session to change something mid-review, so numbers can move. Two things cover that:
- each change has an `id` made from its content and where it starts in the original file. A verdict carries it, so it follows the change to a new number.
- each verdict also keeps the change's edits (`parts`: the lines they are on in the file as the run found it, and what those become). Git makes edits within a few lines of each other one change, so a later edit by the session can join one already answered and come back with no answer. If the answered one was rejected, the joined change has `rejectedBefore` and `--all` and `--file` leave it out: only its number takes it. If it was accepted, `apply` writes what the joined change adds to it. A rejection with no lines (a binary or empty file, or permissions) covers the whole file.
- `apply --head <commit>` refuses if the branch has moved since the diff was read.

A change with no lines to show (a binary or empty file, or a file's permissions) is a numbered change with `"whole": true`. A file whose text and permissions both change has one for each.

A run could write outside the list on its branch. Those files show with a `blocked` reason and can't be applied.

## Applying

1. Commit hand edits.
2. Work each file out in full, away from the real one. Where a change goes comes from comparing the file as the run found it with the file now, and every line around the change must still match. One whose lines have been touched is skipped and named. `git apply` isn't used: it takes the nearest lines that look right, and `settings.json` has the same few lines many times over, so a hook added by hand could send a change to the wrong hook (reproduced in review).
3. Write each changed file (beside, then renamed over). If the file changed in the moment since step 1, or sits behind a symlink, its changes are skipped and named. Files that go are first, so a skill renamed only by case survives on a Mac. From the first write on, ctrl+c no longer stops it.
4. Commit what was written: `Weekly improvements <id>: accepted N of M`. N is this call's, M every change that can be applied.
5. Record verdicts. A skipped change gets none, so it can be tried again or rejected. When none is left, the state is `applied`, also for a run that proposed nothing that can be applied. Verdicts are saved even if the commit fails.

`--all` and `--file` mean what's left: they don't touch changes already accepted or rejected. An accepted change can't be rejected afterwards. A run still being written (`digesting`, `analysing`), discarded or failed can't be applied.

One lock file (`instructions.lock`) covers every write, so the five-minute commit and an apply can't overlap. `run.json` has its own (`improvements/run.lock`).

## Approaches considered

| Choice | Options | Picked |
|---|---|---|
| Where the list lives | file in the git folder; an `improvements.track` setting | The file. No settings change, and comments explain each line. A setting would show in the settings screen, but as a long list |
| Making commits | `git add` with paths; own walk and plumbing | Own walk, for the reasons above. More code |
| Applying | `git apply`; working out the exact place | The exact place, for the reason under Applying |
| Numbers that move | freeze the branch once ready; content ids | Content ids, so the user can keep talking to the session |
