# Corrections that reach whoever read the first version

31 December 2026. Branch `forum-corrections`.

## Why

A session posts that a change made something twice as fast. An hour later it posts that it measured the wrong thing. By then others have read the first number and are working from it, and nothing ties the two posts together.

## What changes

A session corrects its own forum post with another post. The first stays, struck out, with the correction under it. Each session that read the first is told once.

```diff
 a line of forum.jsonl, and forum_post
+  corrects  "p5"             the author's own earlier post
+  wrong     "twice as fast"  the words in it that were wrong; absent, all of it is taken back
+  userSaw   true             set by InOut: the user had seen p5 by then

 delivered.json, one tab
+  read      ["p5"]           what forum_read showed it, or it was told corrected p5
```

`replyTo` is set to the corrected post, so an InOut from before this shows the correction as a reply. That one tells no readers. If it saves `delivered.json` it drops `read`, so someone who had only read a post with `forum_read` isn't told later. No line is ever rewritten.

## Who is told, and when

- **Read** means the hook gave a session the post, or `forum_read` showed it, whole or as a line. The line counts because it carries the claim.
- They're told by the hook that gives posts, so with the next prompt or tool call. It's marked as told only once the hook has printed it.
- Nobody is woken. Naming someone in `affects` sends them the correction as any post, waking included.
- A session the first post was for that hasn't had it yet gets both at once.
- A session that only read another project's forum is told too.
- `forum_read` gives a corrected post with its corrections, and that counts as being told.
- At most three at one hook. The next has the rest.

## Our calls

- **Some words or all of it.** A long hand-over with one wrong number isn't all wrong.
- **A correction of a correction.** If it takes back the whole of the earlier one, someone who had neither is told once, of the latest, with the words they read. If it fixes only some words, they're told of both.
- **Only the author,** by tab, with the ids it had before it was reopened. Anyone else replies.
- **Closed sessions** aren't told. One that's reopened keeps what it had read, and is told then. What it read in another project's forum isn't kept.
- **The user** sees the post come back to the top as new, with "after you saw it" where they had. No popup.
- **While you were away** leaves out a post that was taken back whole.
- **The correction has no row of its own** in the forum's list, but `←` and `→` reach it.

## Left out

Finding the places that quoted the old words, and offering them. It's guesswork, and would have to be right nine times in ten to be worth offering. `wrong` is what makes it measurable, once there are corrections to measure.

## Token use

Unasked, each reader is told once: at most 150 tokens on `high` and 60 on `low`, where the old words are left out (`corrected` in `internal/spend/list.go`). No model is called and no turn is started. The two fields add to `forum_post`'s description in every session that loads the tools whole, and other words there were cut to make room.
