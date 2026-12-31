# Wait for a thing, not a number

A session says what it's waiting for and ends its turn. InOut watches, and wakes it with one message when it happens. Its row says it's waiting, and a page shows who is waiting for whom.

The user's condition: "this needs to be really good and not fall into the same trap as claude code".

Token use: none unasked, but for one sentence. A waiting session uses none. When its wait ends it's given one message of 40 to 80 tokens and takes the turn it asked for. That turn reads the conversation again, as any prompt after a long gap does, so a session with a big one pays for that once per wait. It's what the session asked for, so this works on low too. The sentence is added to what every session is told as it starts, about 60 tokens, on low and high. It's kept on low because without it sessions go back to sleeping in a loop, which costs far more. It goes on the token-use setting's list as "Kept".

## The bars

| Their condition, as we read it | The bar | How it's met | Test |
|---|---|---|---|
| No paying to find out that nothing has happened | 0 tokens between asking and being woken | InOut looks. Nothing is typed or given to the session until the wait ends | `TestAWaitSaysNothingUntilItEnds` |
| The wake always comes | Every wait ends in exactly one message: it happened, the time ran out, or it can't happen any more | Tried again every 2 seconds until it's given. A wait with no limit is refused | `TestEveryEndingIsGivenOnce`, `TestAWaitNeedsALimit` |
| It outlives the process | Lasts through InOut restarting, and the session being reloaded, compacted or put to sleep | InOut keeps it in `waits.json`, by tab | `TestAWaitLastsThroughARestart`, `TestAWaitWakesAReloadedSession` |
| The user sees it | They can tell a waiting session from a working or finished one, and end it | The row says `◷38m`, and the Session block says for what | `TestARowSaysItWaits`, `TestTheUserEndsAWait` |
| It's cheap for the Mac | 20 waits: under 0.5% of one processor, under 1,000 file looks a minute, git only when a branch moved or every 5 minutes | It looks at file times, not git | Measured in a throwaway InOut before hand-over |

The three ways this goes wrong elsewhere:

| The trap | How this avoids it | Test |
|---|---|---|
| The wake never comes | Every wait has a limit, and says so when it runs out. An end that couldn't be given is tried again until it is | `TestEveryEndingIsGivenOnce` |
| The wait dies with the program | It's in `waits.json`, by real clock time, so a restart or a sleeping Mac doesn't lose it | `TestAWaitLastsThroughARestart`, `TestAWaitEndsAfterTheMacSlept` |
| Paying for turns that find nothing | The session's turn is over. InOut looks | `TestAWaitSaysNothingUntilItEnds` |

If it had happened before the wait was set, the command says so (`TestAWaitForWhatHasHappened`).

**Measured** on 24 December in a throwaway InOut: with no waits the server used 0.25% of one processor, and with 20 (18 on branches, 2 on sessions) 0.28%, over five and a half minutes. By the code, that's about 500 file looks a minute, and git for each branch every 5 minutes.

**Tried** on 30 December in a throwaway InOut with a stand-in for Claude. Each woke its session exactly once:

| What was done | What it was told | After |
|---|---|---|
| Nothing: the limit was a minute | "The time ran out: still waiting for T1 to finish." | 62 s after it was set |
| InOut was stopped and started in between, then the session finished | "T2 has finished." | 7 s |
| InOut was paused for 130 s, past the limit, as if the Mac slept, and the branch was merged meanwhile | "offline-mode (ca454f78c) is in main." | 1 s after it went on |
| The same, waiting for a time | "13:20 has passed: it's 13:22 now." | 1 s after it went on |
| The branch was deleted | "It can't happen any more: the branch dark-theme was deleted, and the last commit InOut saw on it, 5f16e8a26, isn't in main..." | 3 s |
| The session was closed | "It can't happen any more: T5 has closed." | 2 s |
| main moved without the branch | "The time ran out: still waiting for photo-crop to reach main. main has moved since, but without it." | 63 s after it was set |
| A pull request was merged, by a stand-in for `gh` | "gh pr view 41 says MERGED." | 15 s, as it's asked once a minute |
| A command ended in a shell | "The command in Build has ended. InOut can't say whether it worked..." | 2 s |
| The session waited for went on for 12 s with the end of a wait of its own | "T7 has finished." | under 1 s after it really had |

## What a session can wait for

| Command | Ends when |
|---|---|
| `inout wait main offline-mode --for 60m` | the branch's last commit (or a commit) is in `main`, or in the branch given with `--into` |
| `inout wait session 3 --for 2h` | that session finishes or stops part way. For a shell, when the command in it ends, or the next one if it's at its prompt |
| `inout wait check --says MERGED --unless CLOSED --for 4h -- gh pr view 41 --json state` | the answer has the word. `--unless` is the word that means it never will |
| `inout wait time 15:00`, `inout wait time 20m` | then |

`inout wait list` says what the session waits for, and `inout wait end` stops waiting.

If it's true already, the command says so and nothing is set. `--for` is from a minute to 7 days. A session can have 10 waits. One that would go round in a circle (A waits for B, which waits for A) is refused.

## How it ends

The message reads "InOut: a wait you set at 14:24, for 1B1 to finish, has ended. 1B1 has finished." These are the ones that can't happen any more:

- the branch was deleted and its last commit isn't in main
- the session closed, or stopped part way (it says why), or its Claude was closed and left a shell
- the check's `--unless` word came up
- The user ended it

**How it's given.** By the same rules, and with the same typing, as a forum post: only when the session's turn is over, never over something half typed, a question or a menu, and a sleeping session is started first. If the session is in a turn, its next hook gives it instead. Whichever is first has it. The end stays in the list until the session is known to have it (the hook says once it has printed it, or any hook of the turn that a typed one started comes; another agent says it has started), so one that got lost on the way is given again after 10 seconds, or a minute if typed. If it's still in the box then, as its Enter didn't take, only Enter is pressed. InOut can't read another agent's box, so one that has said nothing since gets Enter once more and the end counts as given. What was typed is kept in `waits.json`, so InOut still knows its own text in a box after a restart. No more than about 600 characters are typed at once, as Claude Code shows a longer paste as "[Pasted text]": the rest goes with that prompt's own hook, in the same turn. If InOut dies in the second between, the session could hear twice, never not at all.

**A session that was started again** says nothing until its next prompt, so it's woken if its box is empty. So is one that stopped on an error, once its limit has lifted. One the user paused with `esc` isn't: it's told with their next prompt there.

One thing differs from a forum post. A post waits while the user is looking at the session. A wait doesn't, or one they sit watching would never wake: it only waits until they haven't pressed a key there for 30 seconds.

**While a project is stopped** (by Finish up and stop, or its budget), an ended wait is held and given once the sessions are let carry on. That joins with the finish-up-and-stop branch at the place marked STOPS NOW.

**At its limit** InOut looks once more before it says the time ran out, as the Mac may have slept through both. For a branch the message says whether main has moved without it.

**What's there already.** InOut wakes a session for a forum post, a board card and its first prompt. Claude Code wakes one for its own background command. Neither knows about a branch, another session or a time, and neither is changed.

## What InOut looks at

- **A branch:** every 10 seconds, whether the few files git keeps the two branches in have changed. git itself runs only when they have, or every 5 minutes.
- **A session:** every 2 seconds, in memory. One whose turn is over but which is itself waiting, or has work in the background, hasn't finished. Nor has one that's being reloaded, one that a hook of InOut's or a plugin's sent on as it stopped, or one whose turn ended less than 5 seconds ago.
- **A check:** once a minute. Only `gh pr view`, `pr checks`, `run view`, `issue view` and `release view`, run without a shell, as InOut runs it outside the session's permissions. `--says` is matched as a whole word. What it printed is never put in the message, as others can write it.

Nothing is read while the window handles a key.

## What the user sees

- **The row:** `◷38m` in place of `✓` once the session's turn is over.
- **The Session block:** `Waiting for offline-mode to reach main · 38m, until 15:24`. In a block of under 10 rows it's one row, and it goes while the session asks something, so the question is never pushed out.
- **No "finished" notification** for a session that ended its turn to wait.
- **Catch me up** lists it under In progress.
- **Who is waiting for whom:** a page from the palette, or a click on the wait line in the Session block. Each thing that holds others up is at the top of its own tree, those that need the user first, then by how many each frees. Enter goes to the session, `x` ends the wait. It's made of the waits above and nothing else.

```
● Photo upload   Keep the old photo sizes?      frees 2
  └ ◷ Merging    Photo upload to finish             55m
    └ ◷ Offline mode   Merging to finish            22m

offline-mode to reach main                      frees 1
  └ ◷ Release notes                                  8m
```

- **Ending one:** "End this session's wait" in the palette, for the open session or the row highlighted in column 2.

## Our picks

- A command, not a tool. A tool's description would be sent to every session, about 150 tokens, and this is typed where a session would have typed `sleep`. It also works for agents other than Claude.
- A session needing the user doesn't end the waits on it. It shows on the page instead, at the top.
- Ending a wait by hand tells the session, or it would sit there for good.
- After `/clear`, `/exit` or `/resume` the wait is dropped, as the conversation that set it has gone. When the waiting tab closes it's dropped too. All are written in Notifications.
- What waits on a branch is shown under the open session that has that branch checked out, if there is one.
- The page has no key of its own after the prefix, as few are left.

## Limits

- Another agent than Claude that InOut hasn't heard from since InOut restarted isn't typed into, as InOut can't tell whether it's asking something, so its wait's end stays in the list until it says something. Whoever waits for such an agent hears that the time ran out.
- A Stop hook of the user's own, or a plugin's that takes over 5 seconds, that sends a session on: whoever waits for it can be told it has finished.
- A Claude that InOut hasn't heard from since it started, as its start hook was lost, isn't typed into by anything of InOut's. A wait's end stays in the list and goes with its next hook.
- A session that's told something as it stops (its own wait's end, or what a plugin sent) counts as still going until its next hook, for 10 minutes at most. One that says nothing for longer than that would read as finished.
- Claude Code cuts what InOut tells a session as it starts when it's long. The new sentence is near the top, so the same number of characters goes from the end, which is the part on decisions. That part is given again in full by the hook at the start.

- `main` is the one on this Mac. A pull request merged on GitHub shows up there after a fetch: use `check` for those. A squash merge never puts the branch's own commits in main, so it's `check` for those too.
- Rebased, merged and deleted within 10 seconds, a branch looks deleted without being merged. The message says to look in main for the work.
- A command that had ended before the wait on its shell was set isn't noticed: the next one is waited for.
- A branch with no commits of its own yet is in main already, and the command says that.
- A shell says that its command ended, not whether it worked. The branch that shows how a shell's command ended will know.
- An empty Enter at a shell's prompt counts as a command that ended.
- A session that sleeps or polls anyway isn't stopped, and isn't on the page.
- After `/clear`, the wait is dropped only if InOut looks before the next prompt, which is within 2 seconds.

## Left for later

A test run ending, a file appearing, and a kind of forum post. "frees 5" beside what waits for the user in Catch me up.

## Tests to run

Once, when nothing else is compiling:

- `scripts/test ./internal/cli ./internal/keys ./internal/acts ./internal/mcp`
- `scripts/test ./internal/server -run '^(TestAWait.*|TestEveryEndingIsGivenOnce|TestTheUserEndsAWait|TestWaitsFor.*|TestPostWakesDoneSession)$'`
- `scripts/test ./internal/app -run '^(TestARowSaysItWaits|TestWhoWaits.*|TestCatchUp.*|TestEvery.*)$'`

By hand, in a throwaway InOut: two made-up sessions, one waiting for the other, with InOut killed and started again between; a shell where a command is typed for the user to press Enter on; and 20 waits for ten minutes, to measure.
