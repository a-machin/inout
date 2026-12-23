# Agents, everything together

This checks that starting another agent, its state, typing to it and carrying on after a restart work with each other, and that Claude is unchanged. It adds tests and a few words in the window, and no new feature.

## The tests

`internal/server/together_test.go` has one stand-in agent, a shell script. It takes a message once Enter is pressed after it, works on it, can ask a question and can be told to keep working. As Codex it also prints the status signal, turns on pasting, reports its conversation's id with `inout report` at its first message, and can be started with `resume <id>`. It writes down everything it hears, so a test can say a message came exactly once.

| Test | What it goes through |
| --- | --- |
| `TestCodexFromStartToEnd` | Started from the window and by `start_session`. A message with Enter when it's finished, none when it's working or asking. A forum post that waits for its turn to end. `project_close` refused as it works. A new server with it still running, every program lost, a reload, a close and reopen, each on the same conversation. Every message heard once |
| `TestTheSmallestAgentFromStartToEnd` | A file with a name and a command. Its state is never known, nothing is sent to it, no post reaches it, `project_close` asks first, and after a restart it's a shell |

Claude is covered by its own tests, which pass unchanged on the same code.

## What only Claude has

A session on another agent has no conversation InOut can read. Each place that needs one either leaves the thing out or says why in a few words, naming the agent. It never opens an empty page. A tab kind of `agent` is how the window knows.

## Not covered

- A real Codex.
- `session_notes` from another agent is refused, with a reason that isn't the real one.
- Some of Claude's flags are still named outside its own packages, in the code that starts and resumes a Claude.
