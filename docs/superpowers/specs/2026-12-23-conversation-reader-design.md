# Shared conversation reader

23 December 2026. Nothing uses it yet.

Nine places in InOut read Claude Code's conversation files, through seven decoders of their own. This adds one reader that turns a conversation into entries that aren't Claude's in particular, so those nine can move onto it later and another agent can have a reader of its own.

For example, the timeline, the links list and the palette's history search each decode the same line their own way today, and each has its own list of what a "prompt that nobody typed" looks like. With this, each asks for the entries and looks at where the words came from.

- `internal/conversation` has the types and the `Reader` interface. It imports nothing of ours.
- `internal/claude` has Claude's: `claude.NewReader(projects)`, where projects is `~/.claude/projects`.

## Approaches

1. **An interface each agent implements (picked).** Callers don't know whose conversation they have.
2. Plain functions in `internal/claude` returning neutral types. Less code, but each of the nine callers would need its own `switch` on the agent.
3. A list of readers that packages add themselves to when imported. It hides who registers what, and one missing import gives "no such reader" only when the program runs.

`conversation.Readers` is a map from name to reader with a `Named` method. Whoever knows the agents (the agent definitions package) builds it with `"claude": claude.NewReader(...)`. That settles who registers Claude's: the neutral package never has to import it.

## The model

An `Entry` is one record of the file, with `Parts` in the order they were written. Research section 6 had one entry for each message or call. The code showed that doesn't work: whether a message counts as typed depends on what else is in its record (a tool's result beside it means it wasn't), and the digest and search join a record's text before judging it.

- **Nothing is dropped.** A `Message` part has its text exactly as recorded, with an `Origin`: person, agent, command, command output, inout, session, task notice, hook, summary, injected or program.
- **`Guessed`** is set where only the way the text starts says so. The record (Claude's summary of a turn) treats the two differently today, so the difference has to be there.
- **`Typed`** is what the person typed in the record, without reminders or editor notes put in with it.
- **`Role`** is who the record speaks as, and `Queued` a message sent while the agent worked. `Subagent` is set from the record or from where the file is.
- **`Raw`** is the line. It is where Claude-only things are: `toolUseResult`, thinking, output tokens, hook output, permission mode. Images and thinking are given as an `Other` part with a name and nothing else.

Nothing is redacted: each caller already redacts what it keeps.

## Settled

- **Reading in parts.** `Read` goes forward from a cursor. `ReadBack` goes from the end, newest first, for at most a number of bytes. All three readers of tails walk backwards already, and stopping at the first thing wanted means context % reads 256 KB rather than 4 MB. The record no longer needs a second read of the whole file: it carries on back.
- **A last line with no line end** is given with `Provisional` set, and the cursor stays before it. It is given again once finished. If it doesn't parse yet it is `Bad` as well.
- **A line that can't be read** is given with `Bad` set and its bytes, to callers who asked for everything. The timeline and the digest both count them. A field of an odd type doesn't make a line bad, as in the digest today.
- **A file that has gone** is `fs.ErrNotExist`. **One that is shorter than the cursor, or has no line end just before it,** is `ErrRewritten`, before any entry is given, so the caller can drop what it kept and read from 0. A rewritten file that is longer and has a line end at that very byte isn't noticed. Today none that is longer is.
- **Asking for less.** `Want` says which parts are needed. Lines that can't have any are passed over without decoding, as history search does now. The answer is the same as reading everything and dropping the rest, and a test holds it to that. Text beside a tool's result comes only with results: finding it would mean decoding all tool output.
- **Finding files.** `Find` by id, with the folder as a hint. `List` by ids, folder or time, with subagents if asked. `Subagents` for one conversation, nested ones included. Links aren't followed for a file, as the timeline already refuses them, but a linked project folder is.

## What each of today's readers gets

The tests are in `internal/claude/conversationparity_test.go`. "Same" means today's code and a stand-in on the shared reader read the same made-up conversations, whole and with the last line cut, and have to agree. "Expected" means today's code is private to its package, so the stand-in is held to a hand-written answer, in the shapes of that package's own tests.

| Reader | Uses | Leaves out | Test | How |
|---|---|---|---|---|
| Timeline, `activity.Read` | text, tool name, path, result status, edits, time | subagents, injected, summaries, other sessions, notices, text beside results | `TestTimelineAndChangesGetWhatTheyGetToday` | Same |
| Changes, `activity.ReadEdits` | successful edits, before and after, subagent files | the same, and calls that failed | the same test | Same |
| History search, `digest.Said` | words typed, replies, time, cursor | subagents, everything not typed, API errors, a last line with no end | `TestSearchGetsWhatItGetsToday` | Same |
| Weekly digest, `digest` scan | the above, and shell and `!` commands, errors, rejections, interruptions, hook errors, compactions, folder, ids | injected, a stopped call's error, a half-written last line | `TestDigestGetsWhatItGetsToday` | Expected |
| Links | all user and agent text, tool inputs, results, time | system records, queued messages, a last line with no end | `TestLinksGetWhatTheyGetToday` | Expected |
| Record and Ask cards, `record.ReadTurn` | last prompt and what followed, tool inputs, results, branch | subagents, interruptions, `isMeta`, notices, other sessions | `TestRecordGetsWhatItGetsToday` | Same |
| Context %, `claude.ReadContext` | last model and tokens in 4 MB | subagents | `TestContextGetsWhatItGetsToday` | Same |
| harness_history | user and agent text, first date | tool calls, results, thinking, queued | `TestHarnessHistoryGetsWhatItGetsToday` | Expected |
| Sleep, timers | tool names, subagents nested at any depth | everything else | `TestSleepGetsWhatItGetsToday` | Expected |

Not given, or given differently:

- **Saved tool outputs.** The digest counts `tool-results/*.txt` files. They aren't conversations, so it keeps that count to itself.
- **Fields of an odd type.** The timeline and context % pass over a whole line for one, and the shared reader reads the rest of it.
- **Dates that aren't dates.** harness_history shows the first ten characters of whatever `timestamp` says. Here it's a time, or none.
- **A message with an interruption and typed words in one record.** Search drops it when the interruption is first. `Typed` has the words, as the digest does.
- **A transcript that is itself a link.** Links, harness_history and the resume check follow one today.
- **A notebook edit** now has its path. The timeline shows none today.

For whoever moves the nine over: the timeline shows `!` output, unknown tags and InOut's own messages as prompts today, and the record can take a compaction summary or a slash command for the prompt. The stand-ins keep that. `Origin` makes stopping it a one-line change.

## Codex

From Codex's public source at `rust-v0.178.0`. No real files were opened, and there is no reader for it.

| Codex item | Goes to |
|---|---|
| `session_meta` | `Source` (id, `parent_thread_id`), and `Cwd`, `Branch` |
| `turn_context` | `Cwd`, `Model` of the entries after it. Reading back, they are "" |
| `message`, role user or assistant | `Message`, role user or agent |
| `message`, role developer | `Message`, role system, origin injected |
| typed or put in | `content_item_kinds` where there is one, else the text's start with `Guessed`. `user.text` is person, `agents_md.*` and `environments.*` injected, `shell.user_command` command, `multi_agent.*` session |
| `agent_message` between agents, `inter_agent_communication` | `Message`, origin session |
| `reasoning`, images, `world_state` and the like | `Other`, or an entry with no parts |
| `function_call`, `local_shell_call`, `custom_tool_call`, `web_search_call` | `ToolCall`, with kind shell for `exec_command` and edit for `apply_patch`. Each file in a patch is an `Edit` with its own path |
| `function_call_output`, `custom_tool_call_output` | `ToolResult` with the text and `Unknown` status |
| completed `CommandExecution`, `FileChange`, `McpToolCall`; older `patch_apply_end`, `mcp_tool_call_end` | `ToolResult` for the same call, with the status. `declined` is rejected |
| `turn_aborted` | `Interruption` |
| `compacted` | `Compaction`. Its `replacement_history` repeats old messages and isn't given |
| `token_count`, `token_usage_record` | `Usage`, with `Window` |
| `user_message`, `UserMessage` and other second copies of a message | not given: they'd be there twice |

What it changed here: a call's output doesn't say how it ended, so a result can be `Unknown` and a call can have two. An edit has its own path as a patch covers several files.

Left for a Codex reader to settle: a deleted or renamed file in a patch needs a field on `Edit`. A conversation taken back to an earlier point carries on in a second file. Codex can also compress or convert an old file, which has to come out as `ErrRewritten`. None of these changes what is here for Claude.
