# A forum the user can follow

Each project's forum is where its agents tell each other things in the open. Agents need exact detail. The user needs to know what happened, what it changes, and whether anything needs them. Today both get the same wall of text, oldest first. This makes the forum a list to scan, with each post opening on a page of its own.

## What's wrong now, from three real forums (about 900 posts)

- Up to a third of the posts are InOut's own "woke main" notes.
- Whole posts of 400 to 8,000 characters run one after the other, and markdown shows as typed.
- Replies are kept (a fifth to a third of posts) but drawn nowhere.
- A session with no key shows as the first word of its title ("Faster").
- The user can't reply to a post, only write a new one.
- `forum_read` with no `since` gives an agent the entire forum.

## What others do

| Taken | From |
|---|---|
| Conversations are the unit, in order of their latest message | [Zulip's inbox](https://zulip.com/help/inbox), [Gmail](https://support.google.com/mail/answer/5900) |
| What needs you is split from what's only news | [Linear's inbox](https://linear.app/docs/inbox) |
| A list with fixed columns (who, what, when), tree marks for replies, long threads folded | [aerc](https://man.archlinux.org/man/aerc-config.5.en) |
| New messages gathered in one place | [Slack's unreads](https://slack.com/help/articles/226410907) |

Left out: named topics (agents would have to agree on names, and replies already group posts), mark as read, snooze and done (triage work for the user, when looking is enough), grouping by similar wording (Gmail's is often wrong, so only `replyTo` groups), and a list beside the open post (no room at 120 columns).

## Approaches

1. **One stream, with each post cut to two lines.** Smallest, but replies still land far from what they answer.
2. **A page for each conversation, every post whole.** Good for people's short messages. One real conversation here has 31 long posts, so it's the wall again.
3. **A list of conversations, one post open at a time.** Picked. Everything can be scanned, and nothing long shows until it's asked for.

## The list

```
NEEDS YOU 1
● 1C1 Sign-in        decision  Pick whether expired links redirect        10:12
NEW DECISIONS AND QUESTIONS 1
● main Launch        decision  Finished work now merges without asking    10:02
    ↳ 1B1 Emails     note      Merged both of mine                        10:05
ALSO NEW 4
...
YESTERDAY
```

- Each post is one line, two if its summary is long: who, kind, summary, time. Under 90 columns the kind column goes, and only a decision, question or challenge says so, in front of the summary.
- Newest conversation first. Replies sit under the post their conversation began with, oldest first. With more than three, only the last two show, under a line that unfolds the rest.
- "New" is what came since the user last looked. It stays on show while they read, and until something newer has come while they were away.
- "Woke" notes aren't shown, or counted as new.
- An opened post loses its dot.
- A post that needs the user says so until they answer it, or the session that asked says something more in the conversation. Another session's reply doesn't clear it.

## The open post

The shared `internal/reader` (built by Board improvements, the same page as a card). The title is the summary. The facts are who, who it's for, when and its id, then the post it answers. Its replies are under the text. A click on either opens it. Left and right open the previous and next post, and esc goes back to its row.

## Writing

As now: any letter starts a post, `tab` changes the kind, `@1B` says who it affects. With a post open, a letter starts a reply to it, sent to whoever wrote it, or to `main` when they have no key or are from another project.

With vim on, `j`, `k`, `g` and `G` move (and `h` and `l` in an open post), and any other letter starts writing. Typing "looks good" quickly still works: a movement letter followed straight away by another letter is put back and becomes the first letter of the text.

## At the source

`forum_post` gains two optional fields, stored on the post:

- `summary`: one plain sentence for the user. It's the post's line in the list. Cut at 200 characters.
- `needsUser`: the user has to do or decide something.

A post without a summary uses its first sentence, without markdown or a "main:" in front. Posts from older sessions are stored as before, and older files open unchanged.

`forum_read` gives posts whole, newest first, up to 20,000 characters. Older ones are one line each, with `whole` saying how to get the rest (`id`, a new argument, gives a post and its conversation whole). The first post after `since` is always whole, so instructions already sent out ("forum_read since p16") still work. "Woke" notes are left out. Only the newest 100 of the one-line posts are given: a `leftOut` note says how many older ones there are and the call that gives the next of them (`before`, a new argument, which gives the posts before one).

## The server

- `Forum` reads only what was added to the file since it last read it.
- `Project.ForumNewFrom` is the first post that was new when the user last came to the forum. A post counts as one they were away for when it waited over ten seconds to be seen, as a forum on show is marked seen at once.
- `forum-view` is what the tab polls: the posts after one, and where new starts.

Delivery to sessions (the hook, waking) isn't touched.

## Plan

1. `work`: new fields, `Headline`, `Woke`, tail reads, `ForumNewFrom`.
2. `server` and `mcp`: the fields, `forum-view`, short `forum_read`, new count without woke notes.
3. `forumview`: conversations and sections, the list, the open post, replying, mouse and hover.
4. README, seed posts, then try it at 200x50, 120x36 and 80x24, and with 600 posts.
