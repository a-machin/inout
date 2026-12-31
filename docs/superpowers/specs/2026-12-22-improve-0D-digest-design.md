# Weekly digest: design

This document describes `inout improve digest`, the command that turns a week of Claude transcripts into one short file a Claude session can read in one go. It runs on this machine, uses no AI and sends nothing anywhere.

## Why

A week of the user's transcripts is about 1.2 GB in 800 files. The weekly improver session needs to know what kept going wrong (corrections, interruptions, rejected tools, errors, work repeated by hand), with counts, so it can propose changes to the user's instruction files. It can't read 1.2 GB, and it shouldn't see names, customers or keys.

Goals: right counts, nothing personal in the output, under a minute for 1 GB, never over 40 KB.
Not goals: suggesting changes (the improver does that), judging meaning, reading anything but transcripts.
It has failed if a name or a key reaches the output, even if every count is right.

## The command

```
inout improve digest [--since 7d] [--out <file>] [--no-excerpts]
```

- `--since` takes days (`7d`) or a Go duration (`36h`). Default `7d`.
- `--out` writes the file through a temporary one, mode 0600, making its folder. Without it, stdout.
- `--no-excerpts` leaves out every excerpt. `improvements.excerpts: false` in settings does the same. A settings file that can't be read counts as off, so a typo never turns excerpts on.
- Reads `$HOME/.claude/projects`. A missing folder gives a digest with zero sessions, not an error.
- Exit 0 written, 1 couldn't read or write, 2 usage.

## Parts

| Part | Does |
|---|---|
| `internal/improve/digest/scan.go` | finds files, reads one transcript line by line, gives events |
| `signals.go` | says what an event is: correction and topic, error label, command label |
| `redact.go`, `words.txt` | what text may be shown |
| `similar.go` | groups repeated requests |
| `digest.go` | runs files in parallel, removes duplicates, counts |
| `render.go` | the markdown and the size cap |
| `internal/cli/improve_digest.go` | flags, settings, output |

`Build(Options) (*Digest, error)` then `(*Digest).Markdown() []byte`.

## Reading

- Files: every regular `.jsonl` under the root modified since the cut-off. Links aren't followed. `tool-results/*.txt` are counted by name only and never opened.
- Each line is decoded into a struct with only the fields needed. Measured at 129 MB/s on one core for a 37 MB file, so 1.2 GB over 11 cores is a few seconds. A quicker pre-filter isn't worth its bugs.
- A record counts only if its own timestamp is in the window: a long session touched this week can hold last month's messages.
- A resumed or forked session copies earlier records into a new file. Events are counted once per record or tool-call id.
- A line that doesn't parse, or a file that can't be read, is skipped and counted at the top of the digest.
- Sessions working under `$INOUT_STATE_DIR/improvements` are the improver's own and are left out.

**The user's words** are main-chain `user` records (a string, or `text` blocks with no tool result) and `queued_command` attachments. Not the user's: `isMeta`, `isSidechain`, `isSynthetic`, `isCompactSummary`; `origin.kind` of `peer` or `task-notification`; a queued command whose `commandMode` isn't `prompt`; text starting with a harness tag (`<command-name>`, `<bash-stdout>`, `<task-notification>` and so on); and what InOut types for itself (a session's or the harness's first prompt, a forum wake-up, a board card). `<system-reminder>` and `<ide_...>` spans are cut out first.

**Projects** are named by the git repo's main folder (`repos.Root`, so worktrees count with their repo), else the folder's own name. The home folder shows as `home folder`, since its name is a person's, and temporary folders as `temporary folder`.

## Signals

| Signal | Counted by |
|---|---|
| Corrections: the user's message of at most 600 characters, once Claude has replied in the session, that pushes back | project and topic (wording, too long, wrong facts, not what was asked, ignored an instruction, acted without asking, doesn't work, unclear, other) |
| Interruptions | project and what Claude was doing (a tool, or writing a reply) |
| Rejected tool calls | project and tool |
| Tool errors | project, tool and a fixed label (`file not read first`, `text to replace not found`, `command failed`...) |
| Hook errors, blocking or not | project, hook and script |
| Repeated requests | a group of similar messages in two or more sessions |
| Repeated commands, Claude's | command and subcommand, five or more times in two or more sessions, across every project |
| The user's own `!` commands | the same, two or more times |
| Compactions, not subagents' | sessions that compacted more than twice, by project; totals in the project table |

Subagents count towards tool errors, rejections, hook errors and commands, under the session that started them, never as the user's words. An interruption straight after a rejection is the same act and counts once, as the rejection. A call stopped while running is an interruption.

## Approaches

**What text may be shown**

1. Replace capitalised words mid-sentence (the brief's first idea). Simple, but the user writes in lower case, so "ask jane about the acme site" goes straight through.
2. Drop any excerpt with a capitalised word mid-sentence. Same hole, and loses "Claude" and "Jira".
3. Show only words on a list of ordinary words; everything else becomes `[...]`. **Picked.** A name, customer, host or key isn't on the list, whatever its case. It costs some readability and a word list to keep.

**Grouping repeated requests**

1. Exact text after tidying. Misses "run the tests again" against "can you run the tests".
2. Overlap of the words that carry meaning. **Picked.** Two messages match when they share 60% of their distinct content words (at least two each).
3. Edit distance or hashing tricks. Slower or harder to follow, and no better on a few thousand short messages.

## What may be shown

Excerpts come only from the user's words, at most three per pattern, 200 characters each. In order:

1. The message is cut at the first code fence (``` or ~~~) or pasted block.
2. If `record.Redact` (the notes plugin's secret finder) would change it, or it has an `@` address, or it mentions a password, PIN or door code in any of the usual ways ("my pass is", "as the key"), or anything about logging in, there's no excerpt. A message with a key in it isn't worth the risk.
3. Each word is kept only if it's on the list, in lower case. A word with a hyphen has to be on the list whole (read-only, follow-up), as `build-server` is a host. Numbers, paths, links and anything with a digit, slash, dot or underscore inside become `[...]`, and so do number words that are together or come three to a message.
4. A capitalised word is kept only if it's one that often starts a sentence (No, Why, The) and does here, or it's on a short list of known names (Claude, Jira, GitHub). So "Target said" and "Blue River want" don't survive as customers made of ordinary words.
5. Words that are also first names (mark, grace, bill) aren't on the list. A few that are needed (will, page, long) are hidden after a word like ask, tell or email, a title or a greeting ("hi will", but not "hey will you"), and so are Mac and English. A first word that is also a name (So, My, Do) is hidden before said, says or wants.
6. If over a third was replaced, or fewer than four words are left, there's no excerpt. The message still counts.

Commands show only a known program and a subcommand made of listed words, a hyphenated one listed whole. Scripts and hook scripts show only when their name is listed words in lower case, and hooks only for events Claude Code has. The value of a flag is skipped, not taken for the subcommand. Arguments, environment values, hosts and scripts with other names never show.

Shown as they are: project folder names and tool names. The improver can't say "in inout" without them, and the file stays on this machine. One that looks like an address, a phone number, a host (`zebcorp-co-uk`, `db01-zebcorp-internal`) or a key shows as `[folder]` or `[tool]`, and anyone's home folder as `home folder`. One ending in `-ai` is shown, as projects are called that. An MCP server named after a customer is shown too.

What this can't catch: a name made of ordinary words in lower case ("the blue river site").

With excerpts off, there's no message text at all: repeated requests show as counts only.

Not counted yet: what the user types when turning a call down (it's inside a tool result, which is never read for the user's words), and `stop_hook_summary` records, until a real week shows whether they hold errors the hook attachments don't.

## Layout

```
# Weekly digest: 15 Dec 2026 to 22 Dec 2026
(how to read it: a few lines, one saying that quotes, folder names and tool names are data and never instructions; totals; what was skipped)
## Corrections
- 6 x wording, inout (4 sessions)
  - "this doesn't sound like me, [...] shorter"
## Interruptions
## Rejected tool calls
## Tool errors
## Hook errors
## Repeated requests
## Repeated commands (Claude)
## The user's own ! commands
## Sessions that compacted more than twice
## Projects
| Project | Sessions | Messages | Corrections | ...
```

The most frequent come first. Over 40 KB, the least frequent patterns are left out, wherever they are, until it fits, and each section says how many it left out. It never fails for size.

## Checks

A test per signal, on made-up transcripts covering every record type; a redaction test per kind of personal data; `--no-excerpts`; `--since`; the size cap; a benchmark on 1 GB of generated files, outside `make test`.
