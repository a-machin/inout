# Several goes at one job

For a job that could go several ways: InOut starts two to four sessions on it, each told to go about it differently in a worktree of its own, and shows what they came to side by side. You pick one, and the others are closed when you say so.

It's for "I don't know if I want the filter as a float, a row or a page. I'd know in five seconds if I could see all three."

It costs about as many times one session as there are goes. So nothing starts a set by itself, and an agent's is asked about first, every time, whoever the agent is.

## Starting one

**You**, with "Try a job several ways" in the palette. A form asks for a short name, the job, and up to four ways. The first three are filled in with stock ways (the smallest change, the cleanest design, the boldest version), to type over or clear. Enter shows what it will start and what it costs, and `y` starts it.

**An agent**, with `inout goes start`. The question you get has the job, the ways, what it costs, and why the agent thinks it's worth it:

- `--size small`: one go is cheap, so three still are.
- `--size large --direction "<your words>"`: it's bigger, and this is what you said about where it should go. The question quotes it, so you can see whether you did.

Anything else is refused, and the help says when not to use it: when one way is plainly right, when a question to you would settle it, or for something large you haven't given a direction on. There's no way to check from code whether a job is large. Having the agent say which it is, and showing you that, makes it something you can check at a glance.

What's refused before you're asked: fewer than two ways or more than four, two the same, no git repo, and a branch or folder of that name that's there already.

## What each session is told

The job, its own way, that it's go 2 of 3 with the others' ways in a line, and:

- it has its own folder and branch, and commits there
- it doesn't wait for the others, read their branches or merge anything
- it ends with a reply saying what it did and what's good and bad about this way, and, when there's something to look at, a picture of it in plain text in a code block

That picture is what makes the page work at a glance: InOut can't draw images, and three diffs don't answer "float, row or page".

The goes start from the commit the asking session is on, not from the main checkout's. What isn't committed there isn't in them, and the question says so when there is any.

## Seeing them together

"Compare the ways a job was tried" in the palette, in the session panel. It opens by itself once you've started a set. Each go is a card: its way, its state, its branch, lines added and taken out, its last test run, and then

- while it works, the end of its screen, live
- once it has finished, its picture, then the rest of its last reply

Cards sit side by side when each gets at least 34 columns. Narrower than that shows one at a time, with the others named above it.

Git and the replies are read when the page opens, when one of the sessions changes state, and on `r`. There's no timer.

## Picking

`p` marks a go as the one you're keeping, and asks whether to close the others. It says which are still working. A yes closes those sessions, as closing them by hand does. Their branches and folders stay, "Tab history" opens them again, and the page goes on showing their branch and size. `p` on the picked one takes the mark off. Nothing is merged.

`inout goes list` tells an agent how each go stands and which you picked. An agent can't pick.

## With what's there already

- **Same-place edits**: two goes of one set aren't compared, on the rows or in what a session is told. They're still compared with everybody else.
- **Stages, focus mode, Finish up and stop, closing questions**: each go is a session like any other.
- **Limits**: InOut has none on how many sessions work at once. The question says how many are working and how many it would make, and the week's usage when that's known.
- **A restart** keeps the sets (`goes.json` in the state folder). A go that was closed and opened again is found by its folder.
- **The sessions list**: goes of an agent's set are under that agent. Yours are at the end of the project's sessions, one after the other. They share a name and are numbered, "Recipe filter 1 · a float". There's no heading of their own: the list draws none for groups, and stages are getting headings there.

Token use: nothing unasked. A set is started by you, or by an agent once you've said yes. Each session in it reads about 200 tokens of InOut's words on top of the job. Low doesn't change that, as it's always asked for, and the question says that token use is low. `goes` is on the list in `internal/spend`, and nothing new is told to a session outside a set: an agent finds the command in `inout help`. The same-place line that was there before still goes to a session outside the set that edits what a go has changed, once for each file and go, so three goes can mean three of them. That's off on low.

## Limits, set before building

| What | Limit | Measured on 31 December |
|---|---|---|
| InOut's words in each session of a set, without the job and the ways | 220 tokens (characters / 4) | 147 |
| Text in any other session | 0 | 0 of its own: no tool, instruction or hook was added. The same-place line can come more often, see "Token use" |
| The page with three goes, from the key to git and replies shown | half under 300 ms, none over 1 s | half under 263 ms, the slowest 425 ms, over 30 looks |

The page was measured in a copy of this repo (1,857 files), with three worktrees and a 3 MB conversation each, on a machine with a load of about 10. The window's own part, opening and drawing it, was 4 ms. Nearly all of the rest is `git diff`, which reads every file again in a worktree nothing has run `git status` in yet: about 205 ms, and 16 ms after that. With other sessions pushing the load to 20 it went over: half under 389 ms, and the slowest 2 s. The page is up and can be used meanwhile, with "looking at git…" where git's part goes.

What the question says it costs is "about 3 times what one session would use on it". There's no figure in tokens: that depends on the job, and InOut would be guessing.

## Our calls

1. Two to four goes, three to start with.
2. The one who asks names the ways. The stock ones are only in your form.
3. A command for agents, not a tool: a tool's description is read by every session.
4. An agent is always asked about, main agents too.
5. An agent doesn't own the goes it started, so closing or typing into one takes your yes, unless it's a main agent, which may do that to any session.
6. Picking only marks, and closing is a second yes. No merge.
7. A set more than a week old with none of its sessions open is forgotten when the next one starts. The branches and folders stay.

## When a reply comes late

Claude Code says a session has finished before its last reply is in the conversation, so a finished card could go on showing the screen. It happened to one of the first two real goes. While a finished go's conversation doesn't end in a reply, InOut looks again after half a second, then 1.5 seconds, then 4. After that `r` does it.

## Known limits

- A project's dev server runs from one worktree, so goes that are websites are looked at one after another.
- The picture is text, drawn by the session. It's what the session says it made, not a screenshot.

## Later

- `inout wait goes` for an agent that wants one message when all have finished, and one when you pick.
- ~~"Run them": start each go's program from its card.~~ See [from a go's card to what it made](2026-12-31-goes-own-screen-design.md).
- Taking away the folders and branches of the ones you didn't pick, when you say so.
