# Closing questions

When a Claude session has done real work and gone quiet, InOut can ask it, once, what anyone will want to know later. The answers are kept with the session, so nobody has to wake it to find out. It asks by itself only when "Ask closing questions by itself" is on, and that's off as InOut comes.

Built on finish-up-and-stop at a221db1c.

## What it costs

Sizes are from the token counts in one Mac's Claude transcripts over 21 days (counts and times only, no text): 301 main sessions, 205 of them with real work. Costs are in input-token equivalents, using the published price ratios for Opus 5.6 and Sonnet 5.6: cached read 0.05, one-hour cache write 2, output 5.

| | Typical session |
|---|---|
| The message | about 90 tokens by length (limit 120) |
| Asked while cached | 15,000, or 22,000 if it thinks a lot first |
| Asked once the cache has gone | about 480,000 |
| Asking all the sessions that did real work, once each | 0.3% to 0.5% of what all main sessions used. Twice each at most, so about 1% at worst |

Asking in time costs 3% to 5% of asking late. It pays for itself if about 1 session in 20 would otherwise have been woken later to find one of these things out.

The reply is assumed at 600 tokens, or 2,000 with thinking.

**Tried once with a real Claude** (Opus 5.6, one small made-up job and a commit, 60,000 tokens of conversation, the wait made to look 45 minutes long). It answered all three by number, the third with "Nothing", in 503 characters, without a tool. That was 185 output tokens, with no thinking. The conversation had been closed and resumed for the try, and 31,000 tokens came from the cache while 29,000 were written again, so it cost about 60,000. By the same ratios it would have been about 4,000 had it all been cached, which this try didn't show. InOut doesn't ask a resumed session by itself, nor does an agent: it no longer counts as having finished until it has worked again. Asked by hand, it can cost this much.

**Not known yet:** a real session asked with all of it cached. The one real run cost about 60,000 after an exit and resume. The fully cached case is reckoned at about 4,000 for a conversation that size and hasn't been seen. So InOut keeps what each asking turn used, and the first real ones will show whether the figures above hold. A long conversation hasn't been tried either. How often a session would have been woken for one of these can't be told from the counts. How the weekly limit weighs cached reads isn't published, so the shares are by price. Subagents aren't in the totals.

## Token use

Token use: nothing by itself as InOut comes. With `askClosingQuestions` on and token use high it spends unasked: one turn for each session that did real work and went quiet, twice at most. On low nothing is sent, and with the setting on the Session block says "Closing questions off: token use is low" where the answers would be. With the setting off the block says nothing about it. The user can ask by hand whatever either is set to. It's on the list in `internal/spend/list.go` as `closing-questions`, which stops on low.

The extra turn mustn't set off another model call. The Notes plugin has a small Claude rewrite a session's record after each turn, so it isn't told of this one.

## The questions

The message says to answer from what the session already knows, using no tools: each tool call would read the whole conversation again.

| Question | Why it earns its place |
|---|---|
| What didn't you test or check? | A finished session's last message says what it did. What it left out is what someone finds later |
| What should whoever picks this up know that isn't in the commits? | The commits are there to read. This isn't written down anywhere |
| What was missing, or got in your way? | It's what to fix before the next session hits it |

The list is in one place, `internal/claude/closing.go`.

## When it asks

All of these, looked at again right before typing:

- "Ask closing questions by itself" is on.
- It's a Claude session with a tab of its own, in the conversation it was started with. Not a main agent, the harness or a shell.
- It finished by itself. Not stopped by an error, a limit or `esc`, not waiting on the user, and with nothing running in the background.
- It did real work since it was last asked: 10 minutes or more from the first prompt to the finish, and a file edited or a commit made.
- It has been quiet for 45 minutes and for less than 55. The cache lasts an hour. If InOut was closed or the Mac asleep through that, it isn't asked.
- The last request in its transcript used the one-hour cache. The five-minute kind, or not being able to tell, means it isn't asked. That one field and nothing else is taken from the transcript, in the background.
- It wasn't asked to finish up and stop: that has already left a hand-over file.
- It has been asked by itself fewer than twice.
- Nothing is half typed there, no question is up, and no key was just pressed: the same check "Carry on stopped sessions" makes.

## What you see

- The Session block has up to three lines: "Not tested: ...", "To know: ...", "In the way: ...", each cut to one row. A click opens the session's record, which has them in full.
- They come last in the block. When it's short of room, or under 10 rows, they're one row, "2 closing answers", and they go altogether before the summary is cut or while the session asks you something or is flagged.
- Under them, dim: "asked at 15:40 · about 4,000 tokens". In a narrower block it says it in fewer words rather than cut any: "asked 15:40 · about 4,000 tokens", then without "asked", then without the time. "Closing questions off: token use is low" goes to "Questions off: ...", then "Off: ...". That's what the turn used, in tokens of new input by the price ratios above. The record has the counts themselves: read from the cache, written to it, and in the reply. They come from the transcript, read in the background, and only times, counts, the model's name and what kind of line it is are taken. When they can't be read, or the turn went on to other work, nothing shows. For a model other than Opus 5.6 and Sonnet 5.6 only the record has them, as InOut doesn't know its prices.
- An answer of "nothing" shows no line. If the reply doesn't have the three parts, the whole of it is kept in the record and the block says "Closing answers" with its first line. Nothing is guessed.
- While it answers, the block says "answering closing questions" and the session still counts as finished everywhere else: no toast, no notification, no purple, and its finish time and last prompt stay as they were. If it uses a tool or asks for something, it's on other work, and that shows as usual.
- "Ask its closing questions" in the palette asks now. Agents can run it with `run_action`, but one asking isn't the user asking, so on low it says it's off.

## Keeping the answers

They're in the tab's record (`TabRecord.Closing`), with the conversation they came from. They go through `cleanSecrets` whole, then lose terminal codes, and only then are cut. A second set replaces the first. They stay when the tab closes and come back if it's reopened.

## Our picks

- **45 minutes quiet, not the first finish.** 187 of the 205 sessions were used again within an hour of their first finish after real work, so the answers would be about half-done work.
- **InOut looks every five minutes,** on the loop that puts sessions to sleep, so it asks between 45 and 50 minutes. No new timer.
- **Asked by hand doesn't count towards the two,** and has none of the checks on time, work or cache. It still never types over anything, or asks a session with something running in the background. An agent's asking needs the conversation to be cached, and token use to be high.
- **It's asked once about the same work, answered or not.** `esc`, an error or a lost answer doesn't have it asked again.
- **Closing waits for the answer, for up to a minute.** The minute is our pick, not measured. It covers closing the tab, archiving its project, and an agent or a plugin closing either. The window that asked says "Waiting for Login page's closing answers, up to a minute · esc closes now", and `esc` as the next key, or closing it again, closes at once. Once you've typed, pasted or clicked anything, or with a float or a question open, `esc` is for that. If you give the session, or one in a float over it, something else to do meanwhile, or half type something, both stay open, unless its project was archived. Asked by hand about work it was already asked about, closing in the second or so before Claude has taken the question doesn't wait. "Finish up and stop" closes nothing, so an answer just carries on.
- **A session that's closing isn't asked,** nor one that was asked to finish up. You can still ask the second by hand once it has stopped.
- **Forum posts and plugins' texts wait until it has answered,** so nothing else is done in that turn.
- **If you type something else before it answers,** the question is dropped and nothing is kept.
- **A setting of its own, off as InOut comes.** It spends the user's plan and its real cost isn't known, so turning it on is theirs to do, with the cost in its description. An agent changing it asks the user first. Choosing it in the palette opens Settings on it, as the palette has one line and would cut the cost off. That goes by `Costs` in the settings list, and it's the only setting with it: what `tokenUse` says is about what low leaves out, so that one still changes in the palette. Loading a setup file, undoing one, and an agent changing several settings at once say the whole of it too. On the Settings page it's only turned on with the whole description in view: a window too small for that says to make it bigger. It sits under token use in Settings, and low stops it whatever it's set to.

## Not covered

- Agents other than Claude.
- A session that only changed files through shell commands, without a commit, reads as having changed none.
- The cleaner goes by patterns, so an unusual secret in an answer can stay.
- After `/clear` a session isn't asked.
- Quitting InOut with all its tabs, and InOut restarting, don't wait for an answer.
- An answer comes whole, at the end of the turn, so when a minute isn't enough there's nothing to keep.

The list of finished sessions leaves out one that's answering, and closing from that list leaves it open and says why.

## Tests

Asked once after real work, and not: after a short job, with nothing changed, a main agent, an error, a finish-up, past 55 minutes, the short cache, a cache it can't tell, a third time. Off as InOut comes, with asking by hand and by an agent still working. Nothing on low with the setting on, and the line that says so only then. By hand on low. Answers cleaned before they're cut. No news, toast or summary from the turn. A golden screen of the block.

Closing: waits for the answer and keeps it, a minute at most, at once on `esc` or a second press, not for another window or an agent, a tab with a float, one used meanwhile, archiving with the main agent last. What it cost: made-up counts, a turn that can't be read in full, another model, one that closes at the same moment, and the line giving way first in a short block.
