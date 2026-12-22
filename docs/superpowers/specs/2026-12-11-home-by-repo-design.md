# Home page by repo

This is a short design for a "by repo" view on the home page, and a fix for the home page's details panel being cut off at the right edge. Decided in d178 (A's d173, taken as Claude's call under step 2) and d179 (A's d172).

## Why

A: "it makes it particularly hard to see what's going on when tabs from the same repo is across multiple projects". kitchen-timer work is spread over six projects and ~/inout work over four places. The repo only shows as a dim, often cut-off folder label at the end of each tab row, so "what's running against kitchen-timer?" means reading every row.

The longer-term fix is projects belonging to repos (Repos in InOut, a separate planned project). This view doesn't change what a project is. It's a second way of looking at the same tabs, built so the later design can reuse or replace it.

Non-goals: projects getting a repo, a repo harness or memory, the tab bar on the left changing, anything saved to disk.

## Approaches

1. **A by-repo view on Home** (picked, d178). A key switches the tree to repos at the top, then projects, then tabs.
2. Wait for Repos in InOut. Nothing now; A keeps reading every row until the bigger design lands.
3. Filter Home by repo with `/`. Answers one repo at a time and you have to know its name, so no overall picture.

## What A sees

Press `r` on the home page. Press it again to go back. The strip shows `r by repo` (or `r by project` while in the by-repo view).

```
 ▾ kitchen-timer  ● 2
   ▾ AB-616 Session policy
       ◌ 1B1 Expired sign-in
   ▾ General
       · zsh
       ● Kitchen Timer stack rebase       cloud-console-rebase
 ▾ inout  ● 1
   ▾ InOut
       ✓ Builder
         ◌ 1A1 Sending                    inout-sending
   ▾ Decisions revamp
       ...
   ▾ Top level
       ◌ Builder                          inout-home-by-repo
 ▾ Not in a repo
   ▾ Top level
       · zsh
```

- A repo row is the repo folder's name (`kitchen-timer`, `inout`), bold, with `● n` when tabs in it need A or flagged A, as project rows do.
- Under it, every project with at least one tab in that repo, in the order the project view uses (live projects, unlisted ones, then archived ones, muted). Tabs outside any project go under a "Top level" row, last in the repo.
- Under each project, its tabs in that repo, in their usual order.
- A project with tabs in two repos shows under both, each time with only that repo's tabs.
- The worktree folder label at the end of a tab row only shows when it differs from the repo's name, so `inout-home-by-repo` shows and a plain `~/inout` tab doesn't repeat "inout".
- Highlighting a repo row shows its full path, how many tabs and projects are in it, and how many are waiting on A. Project and tab rows show the same details as today.
- Enter, fold, unfold, search, `m`, `a`, `n` and dragging a tab onto a project row do what they do in the project view. Enter on a repo row unfolds or folds it (there's nowhere to go).

## How it's built

- A tab's repo is `TabInfo.Repo`, which the server already fills with the git common directory. A worktree such as `~/inout-home-by-repo` is already `~/inout`, so worktrees group under their main checkout with no new code.
- Outside git, `Repo` is the tab's own folder, and it's empty until the server has worked it out. Both go under "Not in a repo", at the bottom. Whether a `Repo` is a git repo is worked out off the UI loop the way worktree folders are now (a `.git` in it), and kept in `homePage`.
- Repos are in order of their name, "Not in a repo" last. (Claude's call: predictable, and doesn't move when a tab opens.)
- `homeRebuild` makes the by-repo rows when `homePage.byRepo` is on. `homeRow` gains a `homeRepoRow` kind and a `repo` field. Project and tab rows keep their kinds, `project` and `tab`, so the next/previous work's numbers and clicks on Home (d137, d139, not yet built) apply to them the same way in both views.
- Row ids in the by-repo view are prefixed with the repo (`repo:<path>`, `<path>|project:<id>`, `<path>|<tab id>`), because a project can show under two repos. Folds are kept per view. The highlight moves to the same tab when switching views.
- A sub-session keeps its nesting when its parent tab is in the same repo and project; otherwise it sits directly under the project.
- `byRepo` lives in `homePage`, so it lasts while the window runs, like folds do. Nothing is written to disk.

## The details panel cut off (d179)

In A's screenshot the panel was about five columns wide. The layout sums come to the window's width on paper, so the cause isn't known yet. Claude reproduces it in a test at A's window size, finds the cause, and fixes it. Candidates found so far: `ansi.Wordwrap` only breaks at spaces, so a long path comes out wider than the panel; and characters whose width the terminal and InOut disagree on (emoji in tab names) push a row past the window.

## For Repos in InOut

What this view learns goes into the brief's dated section. Already worth noting: the git common directory is the repo's identity, and it already folds worktrees into their main checkout.
