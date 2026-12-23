# Signed out, said once

When Claude's sign-in expires every session stops on it, main agents included. InOut says so once, and once the user has signed in again one action carries them all on.

On the night of 23 December fifteen sessions stopped this way: six within 22 seconds, the last 16 minutes later. A session only finds out at its next request, so the count is never final when it's first said.

## What the user sees

- **One notification**, half a minute after the first session stops: "Signed out: 6 sessions stopped so far. Type /login in one of them". It goes by the same switch and quiet time as any stopped session. The rest stop without another.
- **One toast** in the window, whose count goes up while it shows: "✗ Signed out · 6 stopped so far", then "/login in one, then carry on from the palette". Clicking it goes to the session that stopped first. Ones that stop after it has gone have no toast.
- **One entry** in Notifications: "Signed out, so sessions are stopping". Under Needs you there is one row for them all, with the count as it is now, and opening it goes to the session that stopped first.
- Catch me up starts "Signed out: 13 sessions stopped. Type /login in one, then carry on from the palette." Its rows, the lists and Overview keep a `✗` on each session with "needs signing in", so none is hidden.

It's said again if the sign-in fails again after it has worked: a session given a prompt since the last failure got as far as using a tool or finishing, or every one that had stopped was started again.

## Carrying on

"Carry on the sessions that signing out stopped" is in the palette while there are any, with how many. It has no key. It types "carry on" and Enter into each of them, whichever project it's in, and says how it went: "Carrying on 12 sessions. Not 2A Import: something is half typed there".

It only types where a forum post could be: the prompt box open and empty, and Claude in front. That a window is on the tab doesn't stop it, as the user has just asked for it. Run before signing in, they all stop again and it says signed out again.

Signing in is `/login` in any one session. The others pick the new sign-in up at their next request.

## Main agents

A session that signing out stopped isn't posted to its project's main agent. Main is signed out too, and once carried on it would start again sessions the action already has.

## Not covered

- Nothing signs in, or carries on, by itself.
- A usage limit stops every session at once too, and still says so for each.
- The server restarting in the half minute before the notification loses the notification. The entry and the marks stay.
