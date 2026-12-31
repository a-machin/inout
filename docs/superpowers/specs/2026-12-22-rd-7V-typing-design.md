# 7V Typing goes only where the user is looking

A key the user presses goes to the thing on screen that has the keys, or is held and shown as held, and never lands in another program. The brief is `briefs/7V-typing.md` in the project folder, and the rows are in `evidence/1F/known-gaps.md` there.

## What each row needs

| Row | Today | Change |
|---|---|---|
| A plugin's input box opens as the user types in a session | Waits for a 5 second pause, unless the last key was enter, or the user is in the strip | Waits after enter too, for a second. In the strip or a plugin's float, only that plugin's own box opens at once |
| Copy mode, and the session ends | Held after j and k. Not after enter, esc, ctrl+c or ctrl+d, which mean "ended it" in a program but are copy mode's own keys here, nor after 5 seconds of reading | In copy mode no key ends the program, and the wait has no time limit |
| Harness or notes, a pause over 5 seconds, an agent's goto | The float closes and the rest goes to the session | The float stays while it has something half typed |
| Enter in a session, a plugin opens its panel at once | The panel takes the typing | It waits for a second without a key |
| ctrl+b, a wait, then c, while typing is ignored | Fixed already (feaa26c) | A test exists |
| Notes line above | Fixed already by 6N | None |
| Keys ignored until a 1 second pause | Dropped, and the bar cuts the reason short | Held, and the bar says how many characters, never which, as it may be a password. Sent if the program they were for has the keys again after the pause, else dropped, and the bar says so |
| Keys after a Mac restart | Held per tab already (bec9f60), but not for the main harness: asked for before it's back, its float closes and the typing goes | The window waits for the harness to come back, and holds what's typed |
| Closing a session that isn't back | Fixed already (19e08d1) | A test through the window |
| Letters lost through `inout restart` | The window drops keys while the link is down, and the server lets go of the tabs before the windows | The window holds them for their tab. The server lets the windows go first, and reads what they had sent |
| Harness over a stuck tab, typing not shown for up to 10 seconds | Late, not lost: the server ignores the window's show until the move is given up | The server starts showing the float's tab at once |

## The three open points

**The 5 second rule.** Options: keep 5 seconds, make it longer, never close a float for a goto, or keep the float while something is half typed. Picked the last. Any fixed time is wrong for someone thinking mid-sentence, and never closing leaves a float over every tab an agent opens after the user has sent what they typed. "Half typed" is text or a paste in a harness, a floating shell or the notes since the last enter, ctrl+c or ctrl+d. In the notes enter is a new line, so they count until they close. Letters in the forum, the board and a plugin's float are commands, so those keep the 5 seconds. Plugins' own panels still wait 5 seconds, not until it's sent, or a line left in the harness would hold one back all day. The window still moves underneath, and the bar says so.

**Keys after what the user typed into goes away.** Options: drop them, send them wherever the keys are now after the pause, or hold them, say how many, and send only to the program they were for. Picked the last. Sending them on is the bug this workstream is about. Someone who never pauses sees the count in the bar go up.

**How long after the user's last key a change still counts.** Today, a session that ends 6 seconds after the user's last key leaves the next key to land in whatever shows next, even a tenth of a second later. Nobody can have read the new session by then. So the first second after such a change is held whenever the user's last key was typing there, however long ago. "Pause to type again" shows only if they were typing in the last 5 seconds, or press a key in that second.

## One place for held typing

`floatHeld` (by float), `tabTyped` (by the ask for a tab), `keptNotes` (by project) and `backHeld` (by tab) are let go on different events, and only the notes survive the float closing. One list would need all four rules on each entry, so it moves the difference rather than removing it. They stay. The link being down uses `backHeld`, so there's no fifth. What's held while typing is stopped is only a count for the bar and its messages.

## Constraints

Small edits in `keypress.go` and `model.go`, which `revamp-rest` changes too. New code goes in `typing.go` and a new `typingheld.go`. `dock.go` isn't touched, nor `strip.go` but for one line the decisions project agreed to: what the bar says while reconnecting.
