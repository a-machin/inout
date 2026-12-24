# Two sessions changing the same function

Each session works in its own copy of the repo (a git worktree), so it can't see what the others have changed. Two of them can rewrite the same function, and nobody knows until the second one merges. InOut has every session's folder, so it can say so when the edit is made.

## What the user sees

Photo upload changed `handleKey` in `src/keys.go` 40 minutes ago and hasn't merged. Login page is about to edit the same function. Login page's Claude is given this with its edit:

> InOut: another session, Photo upload, has unmerged changes to the same function (handleKey) in src/keys.go, last changed 40m ago on branch photo-upload. Your edit goes ahead, and this is said once for this file.

The edit is never stopped or held up. Once it has landed, both rows in column 2 have a mark, `≈` and the other's number, and the Session block says where:

```
1 Login page               ≈2 ◌14m
2 Photo upload             ≈1 ◌52m

◌ working 14m
≈ Same function as 2 Photo upload
  keys.go, handleKey
```

The mark goes when either branch is merged, the change is taken back or the session is closed.

## What counts as the same place

- The same function in the same `.go` file. Methods with the same name on different types are different functions.
- In any file, lines within 3 of each other, the number git shows round a change.

Lines are compared as lines of main as it is now. Each branch started from a different main, so line 200 in one can be line 260 in another.

These don't count, as each would warn about something that isn't a clash:

- The same change in both, such as a commit picked onto two branches.
- What two branches both have from a third that isn't merged, such as a batch they were both started from. They're compared from where the two split instead of from main.
- What main has done, when one of them has merged main in.
- Two sessions in one folder. They already see each other's edits.

## How it works

`inout hook` works out which lines the edit covers, by finding the text it replaces in the file, and sends the file, lines and function with the PreToolUse it sends already. The server answers from what it has in memory. The hook never waits for git.

In the background the server reads each session's changes from git: from where its branch left main to its files as they are now, committed or not. It reads a folder again after its session edits (at most every 5 seconds) or runs a command, finishes a turn or starts (at most every 30). It reads the others in the repo again when main has moved, which is how a merge clears a mark. With only one session in a repo it runs nothing.

The Session block gives the mark's lines up when it's short: one line under 10 rows, and none while the session is asking something.

Measured with git alone on 24 December, on 15 of this repo's worktrees: about 150 ms for most and 570 ms for the largest (1.3 MB of changes). Four sessions started from one unmerged batch took 70 to 135 ms more each, to be compared from where they split. Across a dozen sessions that's too slow for every edit, and fine in the background.

Main is `main` or `master`, or what `origin/HEAD` names when it's something else. The copy on `origin` is used when it's ahead of the local one.

## Our calls

- **Said once for a pair and a file.** The first of the two to edit there is told. The other isn't, but both rows are marked. It's remembered until InOut restarts.
- **A subagent's edit counts as its session's**, and the subagent is the one told, as it's the one editing.
- **No setting to turn it off.** One line for each pair and file is little enough. If it turns out noisy, that's the time to add one.
- **`≈` in the colour that context over 80% has.** Nothing else uses the character, and purple only means it needs you.
- **A session's folder is the worktree it last edited in**, if that's the same repo as the one it started in, else the one it started in.

## Not covered

- New files git hasn't been told about (never added). Counting them would match any untracked file every worktree has, such as local settings.
- Edits made by a shell command (`sed`) or in a notebook. They aren't warned about, but the marks still show them.
- Agents other than Claude, sessions in other repos, and closed sessions' branches.
- The main checkout, until a session there edits a file in it: what's changed there may be the user's own. From then on all of it counts as that session's.
- A session merging others into a batch has their changes too, so an edit can be told of both the batch's session and the one that made the change.
- A merge done on GitHub shows once the repo has been fetched. A squashed one still shows as unmerged until the branch is brought up to date or its session closed.
- A branch with more than 3,000 changed files or 16 MB of changes.
- The marks are on the rows of a project's sessions and the top level's, not in Everything or on a harness's row.
