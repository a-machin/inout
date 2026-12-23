# Agents, everything together

This checks that starting another agent, its state, typing to it and carrying on after a restart work with each other, and that Claude is unchanged. It adds tests and a few words in the window, and no new feature.

## The tests

`internal/server/together_test.go` has one stand-in agent, a shell script. It takes a message once Enter is pressed after it, works on it, can ask a question and can be told to keep working. As Codex it also prints the status signal, turns on pasting, reports its conversation's id with `inout report` at its first message, and can be started with `resume <id>`. It writes down everything it hears, so a test can say a message came exactly once.

| Test | What it goes through |
| --- | --- |
| `TestCodexFromStartToEnd` | Started from the window and by `start_session`. A message with Enter when it's finished, none when it's working or asking. A forum post that waits for its turn to end. `project_close` refused as it works. A new server with it still running, a reload that leaves it running, every program lost, a reload that restarts it, a close and reopen, each on the same conversation. Every message heard once |
| `TestTheSmallestAgentFromStartToEnd` | A file with a name and a command, started from the window and by `start_session`, with pasting on and off. Its state is never known, no post reaches it, no message is sent, `project_close` asks first, and there is never news of it. With its program lost, restarted by a reload, or closed and reopened, it is a shell |

Claude is covered by its own tests, which pass unchanged on the same code.

## What only Claude has

A session on another agent has no conversation InOut can read. Each place that needs one either leaves the thing out or says why in a few words, naming the agent. It never opens an empty page. The window knows by the kind of tab, or for one typed in a shell by whose state it shows.

## Not covered

- A real Codex.
- Refreshing the record of an agent typed in a shell says there is no Claude session to read yet, as plugins are not told which agent it is.
- Notes from another agent (`session_notes`) are refused, not shown.
- Some of Claude's flags are still named outside its own packages, in the code that starts and resumes a Claude.
