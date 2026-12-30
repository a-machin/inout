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

## Our picks

- **Said once for a pair and a file.** The first of the two to edit there is told. The other isn't, but both rows are marked. It's remembered until InOut restarts.
- **A subagent's edit counts as its session's**, and the subagent is the one told, as it's the one editing.
- **No setting to turn it off.** One line for each pair and file is little enough. If it turns out noisy, that's the time to add one.
- **3 lines apart, not more.** Too many warnings and agents stop reading them. The same function catches most of what's further apart, in Go.
- **On low token use the note stops and the mark stays.** The mark costs nothing.
- **`≈` in the colour that context over 80% has.** Nothing else uses the character, and purple only means it needs you.
- **A session's folder is the worktree it last edited in**, if that's the same repo as the one it started in, else the one it started in.

## Not covered

- New files git hasn't been told about (never added). Counting them would match any untracked file every worktree has, such as local settings.
- Edits made by a shell command (`sed`) or in a notebook. They aren't warned about, but the marks still show them.
- Agents other than Claude, sessions in other repos, and closed sessions' branches.
- The main checkout, until a session there edits a file in it: what's changed there may be the user's own. From then on all of it counts as that session's.
- A session merging others into a batch has their changes too, so an edit can be told of both the batch's session and the one that made the change.
- A session started from main, compared with one started from an unmerged batch, sees all the batch's changes as that session's. They are unmerged changes it will meet, but the name can be of a session that didn't make them.
- A session that takes back one of the batch's changes. It looks the same as main never having had it.
- A merge done on GitHub shows once the repo has been fetched. A squashed one still shows as unmerged until the branch is brought up to date or its session closed.
- With two sessions in one folder a mark names the first. If that one closes, the mark goes until the next read. The note to a session names the one still open.
- A git that fails or takes over 10 seconds leaves that session out, marks and all, until a session in the repo next does something.
- `inout hook` gives up after a second, as it does for everything. If the server is slower than that, just after a restart or on a very busy computer, the note is lost, and that pair of sessions isn't told again about that file until InOut restarts. The mark still shows.
- Two sessions that have each merged the same two unmerged branches. One of those branches' changes can count as each session's own.
- In a window too short for the block's detail, "Off: token use is low" isn't shown.
- A branch with more than 3,000 changed files or 16 MB of changes.
- The marks are on the rows of a project's sessions and the top level's, not in Everything or on a harness's row.

## Does it spend tokens without being asked?

Token use: on high, one line added to a session as it edits, 211 characters in the example above (about 50 tokens), at most once for each pair of sessions and file until InOut restarts, and up to three at once. Nothing on low. No model is called and nothing is typed into a session.

On low the mark and the Session block's lines stay, as they come from git and cost nothing. The block then says "Off: token use is low", and a click on it opens the setting. A clash that wasn't said on low is said at the next edit there once it's back on high. There's no key to send the note once, as the mark already says what it would.

The setting is asked twice: before a clash is noted as told, and as the line is added to the hook's answer. It's `same-place` on the list in internal/spend/list.go.

## When my turn comes

Run in this order from the worktree. It stops at the first failure.

1. `df -h /`
2. `scripts/build`
3. `scripts/test -race ./internal/sameplace ./internal/claude ./internal/cli -run '(?i)(func|diff|carry|shares|meets|related|follow|split|replaced|rewritten|event|hook)'`
4. `scripts/test ./internal/app -run 'TestSessionBlockGoldens/session-sameplace' -update`, then `git diff --stat internal/app/testdata`. The screen was drawn by hand, so any difference is looked at before it's kept.
5. `scripts/test -race ./internal/app -run '(?i)(same|sessionblock|sessionlines|stateline|stalemark|listrow)'`
6. `scripts/test -race ./internal/server -run '(?i)(sameplace|onesessionisntread|sessionworkswhere|maincheckoutcounts|agotext|tablist|hookacross)'`

Then by hand, in a throwaway InOut with its own home, settings and state folders and a made-up repo with two worktrees. A stand-in plays each Claude, so no tokens are spent:

7. With the token use setting on high: Photo upload edits `handleKey`, then Login page does. Login page is told once, a second edit isn't, and both rows and the Session block have the mark.
8. Photo upload is merged into main, and the marks go within 30 seconds.
9. On low, Login page is told nothing and the block says so.
10. Time 20 hooks before an edit against 20 before a read, which does no work for this. The aim is under 10 ms more each.
