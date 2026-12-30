# Deliveries over a stream

InOut sends a Claude session text it shows as a prompt: answers from the Decisions pane, forum posts, words from another session. To hear of it, each session's mod keeps a program running, `inout deliveries watch`. At about 9 MB each that's some 745 MB for 80 sessions, for a program that nearly always waits.

Claude Code lets a mod hold open a web request over a socket file (`$.http.stream` with `socketPath`). So the mod now does that and runs no program.

## The stream

The server listens on `inout.sock.http`, beside its own socket. Only the user's account can open it. A session asks once:

```
GET /deliveries?tab=<tab>&session=<session>
```

It's answered a line at a time:

| Line | What it means | What the mod does |
| --- | --- | --- |
| `{"watching":true}` | always first, unless it ends at once | |
| `{"id","plugin","text"}` | a delivery | claims it once no turn runs, then gives it to Claude |
| `{"end":"renew"}` | this stream has been open long enough | opens the next at once, or after 2 s if this one was open under 30 s |
| `{"end":"replaced"}` | a newer watcher has the tab | stops |
| `{"end":"not current"}` | the tab has another session, or none yet | tries later |
| `{"end":"refused","why"}` | it isn't known to be in that tab | tries later |
| closed, with none of those | InOut went away | tries later |

"Later" is 2 s, doubling to 30 s.

Claude Code ends a stream at 10 minutes or 4 MB, whatever is on its way. InOut ends each first, at 8 to 9 minutes or 2 MB. The time varies so that sessions opened together don't all renew together.

## Nothing lost, nothing twice

To the server a stream is a watcher like the program was, and goes through the same code. A delivery is only given to Claude once the mod has claimed it, and it can be claimed once.

- **Across a renewal**: what was sent and not claimed is sent again on the next stream. The session's place is kept for 10 s, and what it had been sent isn't queued on the way, so a hook in between doesn't take what was meant as a prompt.
- **Across a restart of InOut**: as before, hooks leave these deliveries alone for 45 s (it was 35: a silent stream can now take 5 s of it), and the mod remembers what it gave and hadn't heard back about.
- **A stream the mod gave up on** can still be on its way through the server. Connections are numbered as they come, and an earlier one never replaces a later one. One that has been closed replaces nothing. The mod, told it was replaced after giving up on a stream, listens again, five times at most.
- **A session that stops reading** is cut off after 5 s and holds up nothing else.

## When there's no stream

The mod runs `inout deliveries watch` as before, and tries a stream again when that ends. That's for a Claude Code without streams, an older InOut, or another mod that listens in on requests (Claude Code then holds the answer back until its end, so nothing comes within 5 s). A session that's refused doesn't run it, as the program would be refused too. After a stream has worked, three in a row have to fail first: otherwise each restart of InOut would put sessions back on the program.

A Claude started by an older build runs the older mod, which only knows the program, and the server still answers that.

## Who may ask

The program asking has to be running in the tab it names, by the same check as every call (`notItsTab`). One InOut can't place, as inside tmux, is asked about once and refused until there's a yes.

## A build with another mod

Claude Code loads a mod again when its files change, up to 37 s later when tried. The old copy stops wherever it was, so a message it had claimed and not yet given Claude would be lost, and InOut would count it as given.

So InOut never changes a mod's files. Each build with another mod writes its own to a folder named after what's in it (`claude-plugin-<12 letters and digits>` in the state folder). A Claude started from then on loads that, and an open one keeps the mod it has. The folders of earlier builds stay, at about 1 MB each with the types Claude Code writes there, as an open shell may still name one.

A session that was open during the install therefore keeps its program, and gives its memory back when its Claude next starts: when it's restarted, wakes from sleep or is opened again.

Waiting for claims to be settled, changing the files and refusing the old copy any more was built first. A review found four more ways to lose a message or give it twice, so it went.

Token use: none. No model is called, and Claude is given the same text as before.

## Measured on 30 December

| | With the program | With a stream |
| --- | --- | --- |
| The program, each session | 9.2 to 10 MB (10 of 80 measured) | none |
| InOut's server, 80 idle sessions, processor a minute | 0.33 s | 0.34 s |
| InOut's server, memory after those 10 minutes | 120 MB | 111 MB |
| A real idle Claude, processor a minute | 0.02 to 0.03 s | 0.02 to 0.03 s |
| A real idle Claude, memory | 66 to 69 MB | 67 to 68 MB |

With 80 stand-ins coming back at once after the server was killed, three times, no stream took more than 0.17 s to begin and all were back within 2.4 s.

Each pair was measured side by side over 10 minutes, with the Mac's load between 6 and 14. The 80 were stand-ins for Claude, and the real ones were three on each build.
