# Posts that can wait for a session's next turn

24 December 2026. Workstream 2J of InOut performance, branch `perf-tokens`.
Agreed with the project's main agent (its forum, p535 and p537).

## Why

A forum post wakes every session it names. On 24 December that was 657 turns,
about 15% of the day's tokens. In 224 of them (1.8% of the day) the session
only read, wrote its own notes or answered in words. Most of those posts named
several sessions, and some said of one that it had nothing to do.

A post's kind doesn't say whether it can wait: of 238 status posts to main
agents, 179 were acted on. Only the post's author knows, so they say.

## What changes

`forum_post` takes `later`: the names in `affects` with nothing to do about the
post now.

    affects: ["1E1", "2N1"], later: ["1E1"]

2N1 is woken as today. 1E1 isn't. It's given the post at the start of its next
turn, before it does anything, by the hook that gives it every other post.

| Case | What happens |
|---|---|
| Not in `later` | As today |
| In `later`, and working | As today: its next tool call gives it the post |
| In `later`, and idle | No wake. Its next prompt, whoever sends it, brings the post |
| Idle for 45 minutes since the oldest post it hasn't been given | One wake, which brings everything held, oldest first |
| Asleep | Not woken for it. It has the post when it next wakes |
| Token use is `low` | No wake at 45 minutes either: it has the post at its next turn |
| Token use goes back to `high` | Posts already past 45 minutes wake it then |

45 minutes is because Claude's cache lasts an hour. A wake after that writes the
whole conversation again, about 20 times the price of reading it.

**`later` is ignored, and the post arrives at once,** for:
- a question or a challenge
- a contract
- a reply to a question or challenge the session itself posted
- a post that says "ready to merge"
- a post from the user, or from InOut ("stopped part way through")

So a wrong mark can't hold any of these. A name in `later` that isn't in
`affects` is refused, saying so, as it's likely a typing mistake.

## Can a session act on old information?

No session starts a turn without being given what's held for it, as the prompt's
hook gives it first. What can happen is that an idle session stays idle for up to
45 minutes when it should have been told to do something, because its author
marked the post wrongly. On `low` that lasts until its next turn. `forum_read`
gives `later` with a post in full. The forum tab doesn't show it yet.

## How

- `work.Post` gets `Later []string`, kept in forum.jsonl. An older InOut ignores
  it and wakes as today.
- `Post.CanWait` in internal/work is the rule above, with no I/O. The rest is in
  internal/server/later.go.
- `Server.wake` and `wakeWaiting` pass over a post that can wait and isn't due.
  `unseenPosts` doesn't change, so the hook gives held posts with the rest.
- Nothing new is saved. Whether a post is held is worked out from the forum and
  delivered.json, so a restart loses nothing.
- `watchForums` already looks at each project on a timer. It gets a time at which
  the project's next held post is due, so a quiet project costs one comparison.
  It looks afresh every ten minutes at most, for a tab that has come back since,
  and tries a session it couldn't wake again after a minute.
- One marked place asks the token use setting (`MayWake(spend.ForumWake, false)`)
  before the 45-minute wake. Until `token-use` is merged it acts as `high`.

## Tests

- A held post doesn't wake an idle session, and its next prompt gives it.
- Several held posts arrive together, oldest first, once each.
- The same after a restart, and one that came due while InOut was closed wakes it.
- One wake at 45 minutes for all of them, and none after they've been given.
- Each kind that's never held wakes at once though it's marked.
- A post naming two sessions wakes the one not in `later`.
- Asleep: not woken. On `low`: not woken at 45 minutes, and woken on `high`.
- A quiet project reads no forum on the timer (counted).

## Left out

- **Not waking a session that has finished.** "Close what's finished" is working
  out how to tell. It can use the same check once that's certain.
- **Holding by kind, or gathering posts for a minute.** Both delay posts that
  were acted on: 274 of them on 24 December for a saving of 1.7%.

## Token use

None unasked. The tool's description grows by one sentence. The most this can
save is about 1.5% of a day like 24 December, worked out from counts, and less
in use, as it depends on agents marking posts.

The line in the instructions that would teach it is the user's to add:
"In `later`, name anyone in `affects` with nothing to do about it now."

## Changed after review

- Who a post is held for is saved as it's posted, in `delivered.json` with what
  each session has been given. Working it out afterwards lost posts: when 1B2
  started while 1B1 had one waiting, neither got it.
- A held post isn't passed on when its session closes or stops being the main
  agent. The one that follows reads the forum when it starts, as it does for
  every earlier post. Passing them on was tried, and gave some posts twice.
- Posts nobody holds go to the same sessions as before all this.
- Nothing is held for Codex and other agents: only Claude's prompts bring posts,
  so another agent could have worked on without knowing one was there.
- The wake comes 45 minutes after the post or 55 minutes after the session's last
  turn, whichever is sooner, unless those 55 minutes were up before the post came.
  Claude's cache lasts an hour from the last turn, not from the post.
- A reply from another project is never held, as the question it answers is in
  the other project's forum and can't be looked up.

## Known limits

- A session whose Claude was started again after a reboot, or whose tab was closed
  and reopened, isn't woken at 45 minutes, as InOut wakes none until they've had
  a turn. The post still comes with its next prompt.
- Opening a sleeping session that has an overdue held post, then leaving it
  without typing, wakes it for the post.
- A project with a due post for a session that can't be woken has its forum looked
  at each minute, not every ten.
- Claude is given posts with a prompt, or just after it uses a tool. A turn that
  starts with no prompt gets them after its first tool.
- A post made in the moment a new session starts can reach both that one and the
  one before it, as it could before.
- If 1B2 closes with a post held for it and 1B1 is still open, 1B1 has the post
  with its next prompt, but isn't woken for it until it has had a turn.
