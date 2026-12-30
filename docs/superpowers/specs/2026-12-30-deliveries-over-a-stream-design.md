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
| `{"end":"refused","why"}` | it can't have a stream | runs the program |
| closed, with none of those | InOut went away | tries later |

"Later" is 2 s, doubling to 30 s.

Claude Code ends a stream at 10 minutes or 4 MB, whatever is on its way. InOut ends each first, at 8 to 9 minutes or 2 MB. The time varies so that sessions opened together don't all renew together.

## Nothing lost, nothing twice

To the server a stream is a watcher like the program was, and goes through the same code. A delivery is only given to Claude once the mod has claimed it, and it can be claimed once.

- **Across a renewal**: what was sent and not claimed is sent again on the next stream. The session's place is kept for 10 s, and what it had been sent isn't queued on the way, so a hook in between doesn't take what was meant as a prompt.
- **Across a restart of InOut**: as before, hooks leave these deliveries alone for 45 s (it was 35: a silent stream can now take 5 s of it), and the mod remembers what it gave and hadn't heard back about.
- **A stream the mod gave up on** can still be on its way through the server. Connections are numbered as they come, and an earlier one never replaces a later one.
- **A session that stops reading** is cut off after 5 s and holds up nothing else.

## When there's no stream

The mod runs `inout deliveries watch` as before, and tries a stream again when that ends. That's for a Claude Code without streams, an older InOut, another mod that listens in on requests (Claude Code then holds the answer back until its end, so nothing comes within 5 s), and a refusal. After a stream has worked, three in a row have to fail first: otherwise each restart of InOut would put sessions back on the program.

A Claude started by an older build runs the older mod, which only knows the program, and the server still answers that.

## Who may ask

The program asking has to be running in the tab it names. Anything else is refused.

## Replacing the mod

Claude Code loads a mod again when its files change, and the mod then forgets what it had just given. So an InOut that finds an older mod replaces it 45 s after it starts, once sessions have come back and said what they were given. With no mod there at all it's written at once.

Token use: none. No model is called, and Claude is given the same text as before.

## Measured on 30 December

| | With the program | With a stream |
| --- | --- | --- |
| The program, each session | 9.2 to 10 MB (10 of 80 measured) | none |
| InOut's server, 80 idle sessions, processor a minute | 0.33 s | 0.34 s |
| InOut's server, memory after those 10 minutes | 120 MB | 111 MB |
| A real idle Claude, processor a minute | 0.02 to 0.03 s | 0.02 to 0.03 s |
| A real idle Claude, memory | 66 to 69 MB | 67 to 68 MB |

Each pair was measured side by side over 10 minutes, with the Mac's load between 6 and 14. The 80 were stand-ins for Claude, and the real ones were three on each build.
