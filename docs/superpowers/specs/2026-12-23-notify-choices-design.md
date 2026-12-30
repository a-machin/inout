# Notifications you choose

## What changes for the user

- The settings page has a Notifications group. Turn "Notify: finished" off and the Mac still says when a session is stuck, but not each time one is done.
- A session that flags its tab, or is held up on a decision, now reaches the Mac as "needs you". Before, only a question asked in the session itself did.
- A sound, if wanted, and a quiet time such as `22:00-07:00`.
- With nothing changed, the rest is as it was. `"notify": false` still turns everything off.

```json
"notify": true,
"notifications": {"needsYou": true, "finished": false, "stopped": true, "sound": "Glass", "quiet": "22:00-07:00"}
```

## The shape

- `internal/settings` has the `Notifications` object, its five entries in the list, and `QuietAt`, which compares the time of day with the two times.
- `internal/server/notify.go`: `tellOf` is where news of a session is let through or not, by its kind, its project, quiet time and what was just said. `tellDesktop` adds the sound and sends it. The weekly improvements go straight to `tellDesktop`.
- A flag comes from `look`, and a held-up session from a plugin's `tab/attention`, each only when no window is on the tab.

## Approaches to the kinds

- **A switch each for needs you, finished and stopped** (picked): three rows, and each is something the user would want without the others.
- One list of levels ("everything", "only when stuck", "nothing"): one row, but no way to have finished without stopped.
- A choice of Mac, InOut or neither for each kind: covers the pop-up notices too, but it's more to take in, and those only show in a window that's already open.

## My calls

- Flags and decisions count as "needs you" rather than having switches of their own: they're the same purple in the window.
- They're on from the start, as being told a session is stuck is the point.
- A question is always sent, and nothing is left out because of one: a session stuck on a question the user never heard about is the worst this can do. So a question and a flag seconds apart are two.
- A flag and a decision within 10 seconds are one, and finishing just after either adds none. Going to the session or giving it a new prompt starts afresh. Whichever was left out is sent once the other ends, if it's still there. That can give one too many, and what was left out is forgotten if InOut's server restarts: the tab is still marked.
- A session that flags the same line again after 10 seconds is sent again.
- A session that finishes and is held up on a decision a moment later, with no flag, gives two: joining them would mean holding back every "finished".
- A second decision while the first is open isn't sent. Decisions only tells InOut new words ("blocked on 2 decisions"), which could as well be one fewer. It would need to say which.
- A decision that was already waiting before a restart isn't sent again. InOut can't tell it from a new one raised on the same tab in the first minute after, so that isn't sent either.
- Quiet means quiet: a session that needs the user waits too, and nothing is sent afterwards.
- Quiet time is one setting holding both times, so it can't be half set. It goes by the clock on the wall.
- One sound for every kind. Off is the default, as today.
- A project will only have its own `notify`, which is enough to silence a busy one. The project settings page brings that: here `notifies` only looks at the main setting.

## Left out

- Pop-up notices inside InOut: unchanged, and how long they stay (4 and 6 seconds) isn't a setting. Nobody has asked, and the Notifications list keeps what they said.
- Grouping many at once. Ten sessions finishing is ten notifications, as today, and turning "finished" off is the answer to that. Grouping would hold the first one back and need a timer.
- A switch for the weekly improvements' notices: two or three a week, which `notify` and quiet time cover.
- Playing a sound as it's picked, and sounds from the person's own Library folder.
- A time zone changed while InOut's server runs: quiet time goes by the one it started in, as the weekly run's time does.
