# Finished sessions

24 December 2026. A finished session's Claude holds 107 to 230 MB until somebody closes it. Nobody did, as telling a finished one from an idle one meant going into it. InOut now says which are finished, to a project's main agent and to the user. It never closes one for looking finished.

## What counts

Each session that isn't a harness or a main agent gets one of three answers:

- **Something is left**, and what.
- **InOut can't tell**, and why.
- **Nothing is left.** It's finished.

## What holds a session

These say something is left:

| What it says | When |
|---|---|
| it's starting, it's working, it hasn't started | as it says |
| it's waiting on something it left running | a background command or agent is going |
| it stopped part way through | an error, a usage limit, or it was interrupted |
| it's waiting on the user | a question or permission is up, it's flagged, or a plugin calls for it |
| something is half typed in it, or in its float | as it says |
| something is running in its float | as it says |
| a program it started is still running | such as a dev server |
| a timer or watch it set may not be over | a wake-up in the last hour, a watch not ended, or a cron job from the last 8 days not deleted |
| a session under it is still open | as it says |
| 2 forum posts for it that it hasn't been given | not counting posts to everyone |
| an answer for it that it hasn't been given | as it says |
| 1 decision still open for the user, "Which port?" | open for the user, being talked over, or answered and not sent |
| its own plan has 2 of 5 steps not done | the plan it keeps in the Decisions plugin |
| the last thing it said asks something | its last paragraph has a question |
| 3 files not committed in shop | in a worktree of its own, or files it edited itself |
| 2 commits on basket not in the main branch | the same |
| its conversation can't be read, so it couldn't be opened again | as it says |

These say InOut can't tell:

| What it says | When |
|---|---|
| its screen doesn't show an empty prompt with nothing running | the screen is drawn in a way InOut doesn't know, or its footer lists something |
| it moved to another conversation, and InOut looks only at the one it's in | after `/clear` or `/resume`, and still after InOut starts again |
| the last thing it said may ask something | a question further up, or words like "say the word" |
| it asked something earlier that nobody typed an answer to | it went on working after asking, or only a program or another session has written since |
| 1 decision still open for the user, "Which port?", moved here from another session so may not be its own | see below |
| 1 decision still open for the user, "Which port?", which they put off | parked in the Decisions plugin |
| there are uncommitted changes in shop that may be its own | see below |
| 2 commits on fix, made while it was going, not in the main branch | a branch it had checked out or made and then left, or one in a shared checkout |
| a git stash in shop may be its own | it used `git stash`, and one there is from its time |
| it changed files that git keeps in the home folder, where InOut doesn't look | git isn't run there: it can take seconds |
| a folder it worked in has gone, its folder has gone | as it says |
| it did something while InOut was looking, so ask again | as it says |
| git, the forum, its plan, a decision or its processes can't be read, or time ran out | each says which |

## Whose changes they are

Several sessions often sit in a repo's first checkout, with uncommitted changes that are mostly not theirs. So there it goes by the files the session changed with its edit tools. Any other changed file last written while the session was going "may be its own", as a shell command leaves no list of what it changed. One written before or after isn't. In a worktree of its own, everything counts.

Folders looked at: the tab's, each one its conversation says it was in, those it changed files in, and those its shell commands went to and had git change something in. A folder it only passed through never holds it: what's there is only ever "may be its own".

A branch counts as merged when its commits are in the main branch, or when the main branch has every file as the branch left it, which is how it looks after a squash. Once those files change again in the main branch, a squashed branch counts as unmerged.

## What it can miss

- Files written by a shell command in a folder no git command of the session's went to.
- Another branch it switched to within a command and left, if it neither made it nor sat on it.
- A worktree that has gone, of a repo the session was in no other folder of.
- A question put in words none of the rules know.
- A decision raised outside any session or tab.

## Whose decisions they are

The Decisions plugin can move a decision to another session, as it did after the restart on 24 December. A moved one keeps the tab it was raised in. So when that isn't this session's tab, InOut says it may not be its own instead of saying it holds the session. At 17:40 that was 17 of the 45 decisions open in open sessions.

## What it costs

The tab, forum and plan come first. Processes, decisions and the conversation are read only for sessions those don't hold, and git runs only for what's left after that. What was found is kept for a minute while the session does nothing. A conversation or a decision file is read on from where it was left, or again only if it changed. Nothing runs on a timer: only `project_status`, opening the Overview, and its list ask. `project_status` waits at most 6 seconds for it and says which it didn't reach. The looking then carries on for up to a minute, so asking again finds the rest.

## Where it shows

- **`project_status`**: `left` for a session something holds, and otherwise `finished` or `unsure`, with `memoryMB`. A repo's main agent gets them for the repo's own project, or for the one it names.
- **The Overview**: a line in the blank row under the filters, "6 sessions look ready to close and hold 0.9 GB". It doesn't say "finished", as a card says that of any session whose turn has ended. `x` or a click opens the list.
- **The list**: space ticks, `a` ticks all the ready ones and never one InOut can't tell, `x` closes. Each is looked at again first, and one with something new left, or that has done anything since it was listed, stays open. A tick goes when the session it's on changes. Only sessions quiet for half an hour are listed.
- **The memory notice** points at the Overview. It doesn't count finished sessions itself, as that means running git just when the computer has no memory to spare.

## Beside sleeping sessions

Sleeping gives a session's memory back by itself and keeps its tab. This is for the tabs as well, and for memory before a session has been idle long enough to sleep. A sleeping session can be finished too, and is listed with the little it still holds.
