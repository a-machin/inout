# While you were away

A page for coming back after a long break: what happened in each project, what's left, and which questions still need an answer. It's a form of Catch me up, which stays as it is for an ordinary day.

Written from batch-6 at 108d07b5. 

## The user's three conditions

> yes, as long as we make it something A) easy to find, it should ideally understand you've been away for a while so does this for you and B) not too token heavy and C) informative - not misrepresenting

**A, easy to find, and it knows you've been away.** InOut keeps when a window was last used. Three days or more without a key or a click counts as being away.

- Open a new window after that and the page is there, saying "You've been away 15 days". Nothing has been typed in that window yet, so it takes no keys from anything.
- In a window that was open all along, the page doesn't open by itself, as your first keys may be meant for a session. The Catch me up button says "You've been away 15 days" instead, and that button or its usual key (the prefix then `y`) opens this page. With no top bar, the bottom bar says it. It says so until you've opened it.
- At any other time: `w` in Catch me up, on a line at its top, or "While you were away" in the palette.

**B, not too token heavy.** It spends none. Everything comes from records InOut already keeps and from git. Time is the cost to watch instead: at most 500ms for 12 projects and 2,000 decisions, git aside, measured by `BenchmarkAwayDigest`. It takes 106ms on an M3 Pro. Git gets 5 seconds a repo, and the page says so when it doesn't answer.

**C, informative, not misrepresenting.** Every line is a fact, and `space` on it shows where it came from: the commit, the post, the decision, or the session and when its summary was written. A count is only ever of lines you can open. What InOut doesn't know, it says. No live question may be folded as one that no longer matters: `TestNoLiveQuestionIsFolded` has made-up records with known answers, and the number allowed is 0.

## Token use

Token use: none unasked. No model call, nothing typed into a session, no text added to a hook. The page is the same on low and on high, and there's no stage 2 in this branch.

## What it shows

For each project, the ones with most questions first, then the ones where most happened:

| Line | From |
|---|---|
| What it's for | The project's description, or "Nobody has said what it's for" |
| What happened, as counts that open to a list | See below |
| What's left | Cards to do and being done, sessions still working |
| Its open questions | Decisions still waiting for an answer, and sessions waiting on you now, flagged ones included |
| Questions that no longer matter, folded | The four rules below, each with its reason |
| "Nothing left that InOut can see" | No questions, no cards, nothing working or stopped. `a` offers to archive it, and asks first |

What happened is made of:

| Count | What it is |
|---|---|
| merged, commits | What went on to `main` (or `master`, or what origin says is the main branch), here or on origin as last fetched |
| sessions finished | Open sessions that finished a turn while you were away and have done nothing since |
| sessions stopped part way | An error, a usage limit or a pause |
| sessions closed | With why |
| cards done | Moved to done |
| decisions answered, decisions taken without you | From the decisions records |
| forum posts | Status and decision posts, and any that said it needs you |

Projects where nothing happened share one row. A commit InOut can't tie to one project goes under its repo's name, saying that.

## When a question no longer matters

It's folded only when one of these is on record. Anything else stays in the list.

| Reason shown | Rule |
|---|---|
| "the session was closed on 14 Dec" | Its tab was closed on purpose (from the window, by `close_tab`, or with its project) after the question was last changed, and its conversation isn't open in another tab. One that crashed or was lost doesn't count |
| "its branch was merged on 12 Dec" | A merge on the main branch took in exactly the branch's last commit, after the question was last changed. Not when the branch has commits since, when another branch ends on the same commit, or when the session is working or waiting on you |
| "its branch was deleted" | The branch InOut last saw the session on has gone from the repo, and so has the session's folder, and InOut saw both there after the question was last changed |
| "replaced by a later question" | A decision says it supersedes this one, and was answered after this one was last changed. One that only follows it up doesn't count |

`z` shows them all, and again folds them. Nothing here answers or closes a question.

## Our picks

- **Three days**, and no setting for it. A weekend is under three days, a long weekend is over.
- **The page opens by itself only in a new window**, for the reason under A.
- **A page that opens or refreshes by itself isn't you being back.** Your first key, click, paste or turn of the wheel is, and nothing a window asks for by itself, such as the main harness it opens on. Otherwise InOut restarting while you're away would cut the time short.
- **The page opens over the main harness.** A new window with nothing waiting opens on the harness by itself, so the page takes its place there. `esc` then goes to the tab under it, with the harness on its usual key. The same goes for a shell that's waiting on you, which stays in what needs you.
- **With focus mode on, the page doesn't open by itself.** Focus mode keeps the window to one project, and this page names them all. The Catch me up button still says "You've been away 15 days", which names no project, and the page you open from it covers every project, as Catch me up does. Focus mode isn't in this branch, so the place is marked `FOCUS MODE` in `internal/app/away.go`: one condition to add when both are merged.
- **"A later one in its group was answered" isn't a rule**, though the plan had it. A group is often one review with many separate findings. Counted on real records, it would have folded 16 of 324 open questions, and none of the 16 had anything saying it was replaced.
- **What the page covers**: from when you left to when you came back. Opened more than 14 days after you came back, or with no break on record, it covers the last 7 days and says so.
- **Parked decisions aren't listed**, as you set those aside yourself.
- **A decision its session marked as already decided isn't a question**, as an earlier answer settles it, so it isn't on the page.
- **Every open question is listed or counted.** Those from sessions InOut has no record of, and those in projects archived already, are counts at the end, pointing at the decisions pane. Sessions in no project are under "Top level".
- **The state is one small file**, `away.json` in InOut's state folder: when a window was last used, the last break, and the branch each session was last on and when (a closed tab's record doesn't have it). It's written in the background, at most once a minute.
- **"Away" goes by the clock on the wall.** The one Go measures with stops while a Mac sleeps, which is most of a fortnight.
- **No act for agents**: it's your page, and they have the forum and `list_tabs`.

## Not covered

- Merges to a branch other than the main one, such as a batch branch.
- Closed tabs beyond the 200 InOut lists. The page says when it has reached that.
- A few sentences of story written by a model. If this reads too thin, that's a separate piece with its cost posted first.
- A branch renamed, and its folder moved, after a question was asked reads as deleted.
- A shell where another agent was typed and has since ended shows the last thing that agent said it was doing.
- A session InOut can't reach until it next starts, or that's still coming back after InOut started, shows what it last asked, and nothing if it was working. The page says how many there are of each. It doesn't fill them in by itself: opening it again does.
- A repo that has gone is said only when it's a project's, not when only a session was in it.

## Tests

```
scripts/test ./internal/server -run '(?i)(TestAway|TestWindowTypes|Decisions)' -bench BenchmarkAwayDigest -benchtime 20x
scripts/test ./internal/away ./internal/keys ./internal/acts ./internal/protocol
scripts/test ./internal/app -run '(TestAway|TestCatchUp|TestTopBar|TestNextAndPrevious|TestHelp|Bar|README|Readme)'
```

Two golden screens show the page: `away-200x50` and `away-100x30`.
