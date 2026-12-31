# Rewind the screen

Claude redraws its screen all the time, so scrolling back doesn't always have what you saw: something red went past, the screen was drawn again and it's gone. "See what this tab showed earlier" steps the screen back through what it showed.

The user: "as long as it's performant, I'd be okay with this".

This is stage 1: going back on one tab. A track along the bottom with marks for messages and edits, and longer history, are stage 2 and not here.

## What it does

`ctrl+b ]`, or "See what this tab showed earlier" in the palette, freezes the session's screen. The bar says when the screen shown is from ("40 s ago, 14:03:22").

- Left and right go a screen back and forward, and so does the wheel. Up and down go 10 seconds, `pgup` and `pgdn` a minute, `home` to the earliest kept and `end` to the newest.
- Enter puts copy mode's cursor on that screen, and a mouse drag copies from it.
- `esc` goes back to now.

Nothing typed, pasted or clicked reaches the program meanwhile, and what it writes is there when you go back or step forward.

## How it works

The server has an emulator for each tab. Just before new output changes the screen, the server keeps the screen that was there, if it stood for 50 ms, or if none has been kept for 250 ms. So:

- there is no timer, and a tab that writes nothing costs nothing
- a drawing that comes in several writes is one step, not several
- a program that prints without stopping is kept four times a second.

A window that shows the tab has usually read the screen by then, and that reading is used again, so a tab on screen has nothing more to work out.

`internal/past` keeps them. Each different row is stored once in a chunk of about 64 KB or 30 seconds, and a screen is the list of rows that changed since the one before. Chunks go whole, the oldest first. A screen that is a lot by itself, with a colour for each cell, gets a bigger chunk, of up to 1 MB. A screen that stays for 30 seconds gets one of its own, so those before it go on time however long it stays.

The window is copy mode's frozen view with a past screen in its place. All that keeps keys, pastes and the mouse from the program in copy mode holds here too. It asks the server for one screen at a time, and keys held down while an answer is on its way are one ask when it comes.

Two places see to that, in `internal/app/pastinput.go`, and no other has to. `forPast` is asked of every message before anything else, and says whether it's for a past screen that's up, has just gone or couldn't be shown. `toProgram` is the only code that gives a program a key, a paste, a click or a turn of the wheel, and it refuses what is. One test tries every input with every way rewinding ends or doesn't start, and another fails when anything else makes input for a program.

Nothing pressed for a past screen reaches the program as rewinding ends either:

- When it ends by itself (the server restarts, the window changes size), typing, the wheel and clicks stop until the user pauses, and none of it is held for the program. The same goes for asking to rewind when it can't start.
- What the mouse does counts as the user leaving only if it copied, was on the bar's buttons or took the keys elsewhere. Anything else that ends rewinding, such as taking another pane out of the split, stops typing too.
- When the user copies, pins or sends some of a past screen to a plugin, that ends rewinding and typing stops in the same way. The bar had just said that enter copies, so an enter straight after a drag would answer Claude or run what's at the prompt. If the plugin opens something to type in, that has the keys at once.
- `esc` leaves, and no letter does. `q` did, so typing "quiche" at a past screen gave the program "uiche" and an enter. From the cursor `q` goes back to stepping, as `esc` does.
- `esc` again within 750 ms of the last is dropped, held down or pressed again, and the bar says to pause when it was pressed. So is the wheel while it runs on. If the window stalls for 750 ms while the key is held down, one repeat can still get through.
- A question, another pop-up, a plugin's float (a decision, say) or a shell an agent opens can wait for rewinding to end and open as it does. In the first second no click on it, or on its buttons in the bar, does anything, also when the user left with `esc`.
- The prefix leaves before the user has said what for, and nothing shows it. So when it's let go, or what follows it leaves the user at the same session or the strip under it (an arrow with no pane that way, say), typing stops too. What it opens or goes to has the keys at once. Pressed twice, it still sends the prefix to the program, as without rewinding, and then typing stops.
- `esc` from the cursor on a past screen goes back to stepping, not out.

## Never on disk

A screen can have a password on it. Past screens are in the server's memory and nowhere else: not in a file, a record, a log or the log of slow moments. What the user copies, pins or sends to a plugin from one goes where that always goes. They go within ten minutes of when they were last there, when the user runs `clear` or `reset` on its own in a zsh that InOut started, when the program ends or the tab closes, and when InOut restarts. Updating a tab to the newest InOut starts its history again.

Clearing goes by the shell's own marks for the command, not by the codes that wipe the screen: Claude prints the same ones to draw itself again, which is what rewinding is most for. So `ctrl+l`, `clear && something`, an alias and a shell without the marks leave them. `command clear`, `/usr/bin/clear` and `clear;` count. A past screen that's up in another window stays there until the user steps or leaves, as what copy mode has frozen does.

Agents can't read them. `read_tab` stays as it was, there is no MCP tool or command for it, and the server only answers a window that has the tab on screen.

## What it may cost, and what it does

Measured on an M3 Pro that was busy with other sessions' tests, with a made-up program that redraws like Claude 12 times a second at 160 by 50. Typing is 12 runs at ac821a54 against main 8e78527f, and drawing 24 at 53a891fc against main 9bf8e992, taken in turn, with the middle one given. A step back is from the first of those too. The memory figures were taken at 53864bdd, and the idle and processor ones before any merge with main.

| | Limit | Measured |
| --- | --- | --- |
| A key to the screen, beside a session printing | within 5% | 13.2 ms before, 13.3 ms after (+0.8%), and 2.6% quicker on average, so it's within what runs differ by |
| The same: nothing printing, four tabs printing off screen, the session typed into printing flat out | within 5% | +2.2%, 0.0%, +1.0%, and on average -1.1%, -0.5%, +1.1% |
| Drawing the whole window | within 5% | 1.24 ms before, 1.28 ms after (+3.0%, +0.2% on average). With 500 notes 1.31 and 1.29 (-1.3%). 12 earlier runs gave +0.6% and, with notes, +10%, which 24 on a like-for-like build didn't |
| Processor, a tab redrawing steadily | under 1% of one | 0.3% off screen, at most 0.5% for a program that never stops. Nothing measurable on screen |
| Processor, idle | 0 | Eleven idle shells and an open window for ten minutes: 1.07 s in all on main, 1.06 s with this, side by side |
| Memory, 50 tabs all redrawing for ten minutes | 100 MB | 91 MB, and they go back 7.8 minutes, not ten |
| How far back | ten minutes | 10 for a quiet tab, 9.6 for one session at work (2.4 MB), 7.8 with 50 at work, 34 seconds for a program that changes every row twelve times a second (its 4 MB is full). At the earliest the bar says how long ago it was and that earlier ones have gone |
| Memory, a tab | 4 MB | capped at 4 MB. Those 50 took 1.8 MB each |
| A step back | 50 ms | 2.3 ms in the window with its drawing, and 0.003 ms in the server, less the trip between them |

## Approaches not taken

- **Keeping the program's output and playing it again.** It has every screen, but a step back plays up to 4 MB through an emulator, which is over 50 ms, and it takes about 8 MB for ten minutes of such a tab.
- **Keeping them in the holder**, so a restart doesn't lose them. The holder would need an emulator of its own, one for each tab.
- **Reading the screen on a timer.** It costs something for idle tabs too, and gets half-drawn screens.

## Our picks

For the user to change:

- Ten minutes, 4 MB a tab, 100 MB in all.
- `]` after the prefix, beside copy mode's `[`. The prefix menu has no room for another line at 80 by 24, so it shares the side view's (`v ]`), as copy mode's has the letters.
- It opens on now, and left goes back, rather than going back one at once.
- Every tab is kept, shells too, and there's no setting to turn it off, as it costs too little to need one.
- Leaving the tab, or changing the window's size, ends it, as with copy mode.
- A past screen drawn for a bigger window shows its last rows, and is cut on the right.

## Known limits

- A screen that was there for less than 50 ms may not be kept.
- The ten minutes are by the clock. If it's put back by more than five seconds, every past screen goes, as they would stay for that much longer. A session that stopped half an hour ago has only the screen it stopped on.

Token use: none, on low and high alike. The window shows what the server had already.
