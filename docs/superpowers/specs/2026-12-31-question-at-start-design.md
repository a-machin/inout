# A session stopped at a question before it starts

Claude Code asks "Trust this repository?" at the start of a session in a repo it hasn't been told to trust. No hook comes until that's answered, and a Claude's "needs you" comes from its hooks. So the sessions list and the bar on the left said nothing, there was no notification, and a go's card had no state. Start three goes, walk away, and you came back to three questions and nothing done.

It isn't only goes. Any session InOut starts can stop there, and at anything else Claude Code asks before its first hook: signing in, a theme, or how to resume an old conversation.

## What it does

Every 5 seconds InOut looks at the screen of each Claude that no hook has come from since it started. One is marked as needing you when its screen has a choice picked and no box to type in, asking the same at two looks running. So the mark comes 5 to 10 seconds after the question.

What it asks is the nearest line above the choice that ends in `?` or `:` ("Trust this repository?", "Select login method:"), or "a question on its screen" with neither. The mark, the count, the notification and a go's card follow from that as for any other question box.

It goes on the session's first hook, whatever that is, or once two looks running find the choice gone. One that was paused is that again. A key typed there doesn't clear it, as it may only move the choice.

InOut never answers it and types nothing. You do, in the session.

## How it fits

- `Session.AtStart` says that `NeedsYou` was read off the screen. It's a dialog and not a question in a reply, so it isn't `Asked`: what's typed there picks a choice.
- Saying no at the question ends Claude, and its tab closes as before, with no news that it stopped unexpectedly.
- The weekly suggestions don't take a session stopped like this as begun, and keep their own notice after 5 minutes.
- Its process stays unknown until a hook says it, as before.

## Our calls

- For every session, not only goes.
- **The form for several goes doesn't say beforehand that a repo isn't trusted.** Claude Code keeps that in a file of its own in your home folder, which isn't documented for this, and InOut reads it nowhere.

## Known limits

- A session that had stopped on an error, brought back and asking something, goes on saying it stopped. It counts as needing you either way.
- A session waking from sleep isn't looked at. It has its own check, which says so at once for how to resume, and after 2 minutes for anything else.
- A `claude` you type in a shell yourself isn't looked at until its first hook. Until then it's a shell to InOut.
- A list whose arrow is at the very edge of the screen, such as picking what to resume, isn't seen as a choice.
- It goes by how Claude Code draws a choice, so a new version of it could stop this working.

Token use: none. It reads the screen InOut already has.
