# A card when a session is stuck on you

A session that works by itself can stop at something only you can settle. Today its row goes purple, a corner message shows for 4 seconds and a desktop notification may come. Look away for those 4 seconds and nothing in front of you says so again. A question box did get noticed, but it takes the keys.

This is a small card at the top left of the window that stays until you deal with it and never takes the keys.

```
▎─────────────────────────────────────────────╮
▎ ◆ Kiln timer · Egg timer             +2 more › × │
▎ Building the timer page                      │
▎ Has a decision it can't make: Which colour   │
▎ the bell should be                           │
▎ ^⇧g go to the session · ^b j x dismiss       │
▎──────────────────────────────────────────────╯
```

## When it shows

Only for a session that can't go on:

- it raised its own flag (the flag tool or `inout look`), or a main agent raised one on it, or
- a decision marked as blocking it waits for you (the Decisions plugin's call on the tab).

Never for a finished turn, a permission prompt, a question in a reply, an error, a decision it's carrying on past, or a post that needs you. Those stay where they are. A forum post marked as needing you has to have a decision too, and that's what brings the card if it blocks.

And only when you aren't there already:

- You're looking at the session: no card. A flag raised while you're on it is shown there, as today, and makes none.
- You prompted it yourself in the last 5 minutes: you're talking to it, so the card waits until 5 minutes after that prompt. By then it has usually been settled. A prompt an agent or InOut typed doesn't count.

## When it goes

- You dismiss it. Nothing is answered, and the same question brings no second card. A flag you've been to the session about then stops counting as needing you. One you haven't shows until you go there, and a decision until it's settled.
- You answer: a prompt of your own to a session that flagged, an answer in its question box, enter in a tab whose agent isn't Claude (which tells InOut of no prompt), or the decision being answered in any pane.
- It's settled some other way: the session clears its flag, the decision stops blocking it, or the session ends.

Going to the session hides it while you're there. Leave with nothing answered and it's back, as the session is still stuck. The list, the projects' counts and the top bar's number go on counting it too: a visit only stops it calling out. Before that a visit put a flag out, so the list said "Nothing needs you" beside a card that said it couldn't go on.

It's kept with the tab, so it's there after InOut restarts. A decision's card comes back once the plugin says again that it's blocked, and a dismissed one stays dismissed.

## Keys

It never takes a key by itself. `ctrl+shift+g` goes to what the card is about, as it does for a corner message, and to a blocking decision when that's what it is.

The prefix then `j` gives the card the keys, as `Z` does for a pane's edge: `g` or enter goes to the session, `x` dismisses, `n` and `p` step through several, and esc or dismissing the last one gives the keys back. `g` is the same letter as in InOut's own question boxes. By mouse: a click on the card goes, `×` dismisses and `+2 more ›` steps.

## Where it's drawn

It's a second one of the overlays the corner message is, so it's over every view and gets no keys. It starts under the top bar at the left. If that covers the line you're typing on, it goes to the bottom left, just above the bar, until that line is clear of it. In a window too small for either it isn't drawn.

- It isn't drawn while a question box of InOut's is up, the prefix menu shows, or the notifications list is open, which has the same thing.
- It isn't over the palette's box, a session's loose ends, a tour or the two sliders, which are read as you use them. It goes to the corner that's clear, or isn't drawn unless it has the keys.
- It isn't over Catch me up or the overview for a session they list as needing the user. They start with those, right where the card goes, and their rows have its decision and its flag, as far as they fit. A row can be on the next page, so the corner message isn't left out there. With another float over the page the card is back. A session they don't list as waiting still has its card there.
- A corner message with the same flag or decision isn't shown as well. Nor is one for a question at the end of the reply that flagged, taken to be one asked within a minute of the flag. A later question and a permission question are. "Finished" isn't beside the session's own card or box when it stopped within a minute of getting stuck, as it stopped because it can't go on. It is when it finishes something later, or is only one of the card's "+2 more". Where the two would overlap, as at 80 columns, the message goes under the card.
- Several at once: the oldest, with "+2 more".
- In focus mode a card from another project waits until you leave it. "Needs you elsewhere" counts it already.

## How it's kept

The tab's `claude.Session` holds its own flag (`StuckOwn`) and a main agent's (`StuckTold`), so clearing one leaves the other, and the words of those dismissed since you last answered (`StuckDone`), and `TabRecord.StuckDone` the ids of the decisions whose card was dismissed. `Look` can't carry it: going to a tab clears that. The server works out each tab's card (`TabInfo.Stuck`), so every window shows and drops the same one, and wakes itself once when a card that waits for the 5 minutes is due. The window adds no timer and reads no file.

The plugin says which decisions block a tab in a new optional field of `tab/attention`, `about` (each an id and a title). A plugin from before that has the card say "Is blocked on a decision", with no title.

## Settings

One, "When a session is stuck on you": `notification` (as before), `card` (the default) or `box`. An agent's change to it asks you first, as only you decide how you hear. The screen with the two sliders is the second part and has a design of its own. Until it's in, `box` isn't offered.

## Our calls

- Permission prompts bring no card. They come often, and most are over in seconds.
- 5 minutes for "you're talking to it".
- No words added to what agents are told. The flag tool already says "only when you're stuck on them", and a decision already says whether it blocks.
- Dismissing says nothing to the session.
- The same question means the same words. Reworded, it's a new card.
- A flag and a blocking decision on one session show on one card, and dismissing takes both. Answering the decision leaves the flag's card until the session clears it, as InOut can't tell whether they were about the same thing.

Token use: none.
