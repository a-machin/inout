# Features use the shared conversation reader

23 December 2026. Follows docs/superpowers/specs/2026-12-23-conversation-reader-design.md.

The timeline, Changes, history search, the weekly digest, the links list, the record with its Ask cards, harness_history and context % each decoded Claude's conversation files themselves. They now take a `conversation.Reader` and their decoders are gone, so each works for any agent that has a reader. What they show for Claude stays the same.

## Which reader

`internal/readers` builds the readers, the only place that does. A feature is handed one and doesn't know whose it is.

Which agent a tab runs isn't on its record in this branch, so every caller asks for Claude's by `readers.Claude(home)`. These should go by the tab's agent once it is, with `readers.In(home).Named(definition.Conversation())`:

| Caller | For |
|---|---|
| `internal/app/activity.go`, `changes.go` | the tab each source comes from |
| `internal/server/improveprompt.go` | the tab being typed in |
| `internal/server/find.go` | each conversation in the tab record. The index has one reader, so it needs one for each agent, or an index each |
| `internal/server/claude.go` (context %) | the tab |
| `internal/builtin/links/serve.go` | the tab. The plugin has to be told its agent |
| `internal/builtin/notes/records.go` | the tab. The same |

The digest and harness_history stay on Claude's: the digest is about Claude's week, and the harness runs on Claude.

## Settled

- **Changes picks its subagents.** The reader gives every one, a workflow's too. Changes has only ever shown those straight in a session's `subagents` folder, so it still leaves the others out. The rule is about Claude's folders and lets through the subagents of an agent that keeps them elsewhere.
- **Saved positions aren't reset.** Search saves the byte after the last whole line it read, which is what a Claude `Cursor` is, so it carries on from what the build before saved. A test starts from a saved index in the old form. Links keeps its positions in memory only.
- **A rewritten conversation.** Search and links start again when a file is shorter than they had read, as before. They now also do when it's longer and there's no line end where they had got to.
- **Saved tool outputs** aren't conversations, so the digest still counts those files itself.
- **Pausing.** Search rests, and can be stopped, only at a message. Between two messages it passes over calls and their output without decoding them, at over a GB a second when the Mac isn't busy.
- **Context %** takes the window size from the record when there is one, as Codex has. Claude's never does, so its guess stays.
- **Links looks in the tab's own folder first**, then in every folder at most once a minute for a session it can't find. The first is a `List` of that folder, the second a `Find`.

## A transcript that is a link

Links, harness_history, the record's own search for a file, and the check before resuming follow a session's transcript that is itself a link. The reader doesn't, by id. Claude Code never makes one, and a synced home folder copies files or links whole folders, both of which still work. Someone could make one by hand, to resume a session from another folder. Its original is then in the projects folder too, under the same id, and is found there.

What's lost: a transcript linked to a file outside `~/.claude/projects` has no links listed and no record refreshed by hand. One linked into the harness's own folder isn't searched by harness_history. A record updated after a turn still follows it, as Claude's hook gives the path. The check before resuming is in restore.go and isn't changed here.

## What comes out differently

What the reader's spec lists, and these, all for records Claude Code isn't known to write:

- A project folder that is a link to outside `~/.claude/projects` is now read by the timeline, Changes and the digest too.
- A subagent's file that is a link was skipped by Changes and marked the history partial. It's now skipped without that.
- An empty line in the middle of a file no longer marks the timeline partial.
- A reply written as plain text, not blocks, is in the record too.
- A reply of Claude Code's own with nothing in it counts as a reply in the digest, so a message after it can count as pushing back.
- harness_history also looks where Claude Code keeps conversations for the harness's real folder, when its path goes through a link.
- A reply with `isSynthetic` set is taken as Claude Code's, not Claude's.

## Left

- `claude.TranscriptTurnEnded`, in `internal/claude`. It goes by two system lines only Claude Code writes, which the reader has no kind for.
- The sleep check, for 4H.
- The Ask prompt names `~/.claude/projects` for Claude to look in itself. Nothing is decoded there.

## Speed

Measured old and new in turn on a busy Mac, on the made-up files of each package's own benchmark.

- History search, first read of 256 MB, 12 runs of each in turn: 1.10 s of processor time for both, by the median (best 0.99 s old, 1.03 s new). It allocates about 3% more memory in all, one entry for each message.
- Digest of 512 MB: the same time, and 22% less memory.
- Links, first read of a 22 MB conversation: about 0.28 s, from 0.17 s, with the same memory. The reader goes over tool output twice more, as it decodes the line and then its blocks. It was 0.44 s before the reader stopped copying them out first. After that only what's new is read.

## Tests

`TestFeaturesShowTheSame` in `internal/claude` holds the timeline, Changes, the record, the search text and the digest to what the old code gave for six made-up conversations. Those answers were written by the old code before anything moved. While moving, each feature was also compared with a copy of its old code on random conversations; that copy isn't kept.
