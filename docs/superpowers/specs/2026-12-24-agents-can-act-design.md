# Agents can do almost anything in InOut

The user, 24 December: "agents should be able to do almost any actions on inout term, even config - so you can just talk to an agent and it can do what you want."

## The rule

- What InOut can undo, an agent does when the user asks, and says what it did.
- What can't be undone, starts programs, or gives agents more power, InOut asks the user about in its own window. No tool or command answers that question.
- An agent never answers InOut's questions or another session's prompt, changes its own limits, or quits InOut.
- The rules are the server's, so the tools and the `inout` commands have the same ones.

InOut can't tell whether the user asked: `confirmed` is only what the agent says the user said. Nor is its question a wall, as an agent with a shell runs as the user and can edit the files. It's for mistakes, and for agents misled by something they read.

## Piece 1: projects

- `project_create`, `project_close`, `project_restore` and `roles_list` work for the harness and any main agent. Every other session is refused.
- `project_create` keeps the check for a project that covers the same work. A main agent also has to give `about`. With no `cwd`, the new session starts in the repo of the caller's project, when InOut knows which that is. Only the harness puts a new main agent above one a project already has.
- `project_close` and `project_restore` take an id or a name. An id is only ever that project. When an archived project and an open one share a name, closing means the open one and restoring the archived one. When it could still be two, the call is refused with their ids. The checks before closing are unchanged.
- Each is a line in `main-agent-acts.jsonl`, with `project` in place of `tab`.

## A closed main agent stays closed

On 24 December two finished main agents were closed with `close_tab`. Their projects stayed open, and both agents started again five minutes later. The server starts one only when a window asks for that project's harness, which its row, its key and the palette all do.

- Closing a project's main agent with `close_tab` marks the project (`mainFinished`), and the answer says how to archive it. A new main agent clears the mark, as do reopening the old one and restoring the project. Standing projects and repos' homes aren't marked.
- Going to the harness of a marked project asks "Start X's harness again?" first.

InOut doesn't archive the project itself: an agent may have closed the main agent only to start it again.

## Next

1. Settings and themes: one server call and `inout set`, using `internal/settings`' own checks, with undo. `shell`, `view`, `edit`, `standingProjects`, `plugins` and `improvements.excerpts` ask the user first.
2. The window: one call that lists and runs actions by name. Splits are on the server. Folding, zoom and opening pages need a new message to the window.
3. The rest: renaming projects, pins, deleting cards, and the commands that skip the question today (`inout plugin install --yes`, `inout improve apply`).

The MCP tools for 1 and 2 wait on their own branch, as a new tool needs an entry in `internal/mcp/server_test.go`.
