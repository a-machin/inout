# A good moment to get up

When sessions are working and nothing has needed the user for a while, one quiet line in the bottom bar says so. The one condition it was asked for with: it isn't annoying.

    Nothing has needed you for 25 minutes. A good moment to get up · stop for today

## Token use

Token use: none unasked. No model call, nothing typed into a session, no text added to a hook. It's the same on low and on high, so it isn't in `internal/spend/list.go`.

## Why it doesn't say how long they have

The idea was "Nothing needs you for about 12 minutes". That was measured on 511 past conversations on one Mac, over ten weeks. For each minute with a session working, nothing open and no answer to the user's own message due: how long until a session next asked, flagged, raised a decision or stopped on an error? At most one an hour was counted.

| Nothing has needed them for | Times it would have shown | and for 5 more minutes | 10 | 15 |
|---|---|---|---|---|
| any time | 34 | 64% | 58% | 50% |
| 15 min | 15 | 11 | 11 | 11 |
| 20 min | 13 | 11 | 11 | 9 |
| **25 min** | **8** | **8** | **7** | **7** |
| 30 min | 7 | 6 | 6 | 4 |

How many sessions were working made no difference that held up. Eight is few, and 25 minutes was picked by looking at the same eight, so it will do worse than that. It's not enough to put a number of minutes on. So the line says what has happened, which is so, and leaves the rest to the user. Keys pressed aren't on record, so only messages sent stood in for them, and the two rules about keys below aren't in the table. They can only make it come less often.

## When it shows

All of these, looked at every 10 seconds in the server (`internal/server/goodmoment.go`):

- a session is on a turn. One that has replied and left something running doesn't count, as that may only be a server
- nothing in any project needs the user, and nothing has for 25 minutes: a question, a flag, a stop on an error, a budget reached, a question of InOut's own or a plugin's, or a decision still open, one from a session that has closed included
- no session has been on a message or command of theirs in that time, or on the news of what it left running for one
- they last pressed, clicked or pasted something between 3 and 5 minutes ago: sooner they may be typing, later they may have got up already and would come back to it
- they've been back for 30 minutes since they last pressed nothing for 10
- it hasn't been said for an hour, and isn't stopped for today

It goes at the next key, click, paste or turn of the wheel, when something needs the user, when nothing works any more, and after 5 minutes.

`good-moment.json` in the state folder has when it was last said and the day it's stopped for, so a restart doesn't have it said again. If that can't be written it isn't said.

## Our picks

- **On by default.** It says only what's so, comes seldom, takes room only from keys, and only until the next key, and asks for nothing.
- **It takes the gap in the bottom bar.** Where it doesn't fit, as at 80 columns, the keys give way to it but for the one that lists them all. With too little room it's "A good moment to get up · stop for today", and with less nothing. `TestTheGoodMomentLinePushesOnlyKeysOut` compares the bar with and without it at every width from 40 to 220.
- **A click anywhere on it stops it for the day**, as does "Stop saying when to get up today" in the palette. It has no key. The day ends at 4 in the morning.
- **No sound.** Desktop notifications tell the user when a session needs them, with a sound if they've picked one. Another would be the same news twice.
- **Focus mode**: it goes by every project, so it never says nothing needs them while the bar says "2 need you elsewhere".
- **A page for time away** can't meet it, as it waits for half an hour back.
- **After InOut's server restarts** it says nothing for 25 minutes. A turn from before that counts as the user's until it ends, as nobody knows whose it is. So does any turn of an agent that isn't Claude.
- **No timer in the window.** How long it has been moves on with the tick there is while a session works.
- **Agents can't stop it for the day**, but can turn `goodMoments` off when asked, at once.

## Known limits

- Something that needs the user and is settled between two looks isn't seen.
- Pressing nothing for 10 minutes, to read say, counts as having got up.
- Two windows show it at once, and a key in one takes it from the other within 10 seconds.
