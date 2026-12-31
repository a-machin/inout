# Weekly digest Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** `inout improve digest` turns a week of Claude transcripts into a redacted markdown file of at most 40 KB.

**Architecture:** One package, `internal/improve/digest`. Each transcript is scanned by itself into events (parallel over files), events are merged with duplicates removed, counted into sections, and rendered under a size cap. All text goes through one redactor.

**Tech Stack:** Go standard library, `record.Redact` (internal/builtin/notes/record), `repos.Root` (internal/repos).

**Spec:** docs/superpowers/specs/2026-12-22-improve-0D-digest-design.md

**Execution:** native, in one session: the tasks share one set of types. Two fresh reviewers at the end. Common.md says not to wait for the user to approve.

## Global Constraints

- No network, no AI. `tool-results/*.txt` are never opened.
- Fixtures are made up in code. No test reads `~/.claude`: every test passes a temp root or sets `HOME`, `INOUT_STATE_DIR` and `INOUT_CONFIG_DIR` to temp folders.
- Output at most 40 * 1024 bytes; excerpts at most 200 characters, 3 per pattern.
- Plain UK English, no em-dashes. Never "A" for the user in output.
- Don't touch `cmd/inout/main.go` or `internal/cli/help.go` (0B's).

## Review Focus

1. A half-written last line, or a broken one mid-file: skipped and counted, the rest still read. (Task 2)
2. A resumed session that repeats earlier records in a new file: counted once. (Task 4)
3. A project folder that no longer exists (a deleted worktree): named by its folder, no error. (Task 4)
4. A heredoc or quoted script in a Bash call: its contents never show as commands. (Task 3)
5. A name in lower case, with a possessive, or in non-ASCII letters: never shown. (Task 1)

### Task 1: What may be shown

**Files:** Create `internal/improve/digest/redact.go`, `words.txt`, `redact_test.go`

**Produces:**
- `excerpt(text string) string`: "" when the message mustn't be quoted
- `listed(word string) bool`: every part (split on `-`, `/`, `:`, `_`, `.`) is an ordinary word
- `safeName(name, instead string) string`: name, or instead when it looks like an address, host, IP or key

- [ ] Tests: `TestExcerptHides` (table: email, AWS key, GitHub token, IP, hostname, `Zebedee Quill`, `zebedee`, `Zebedee's`, `Željka`, phone number, URL with a token, path, `Blue River Council`: none survive); `TestExcerptKeeps` (`no, this doesn't sound like me, make it shorter` unchanged; `Claude` and `Jira` kept); `TestExcerptDrops` (over a third hidden, fewer than four words, a code fence only); `TestExcerptLength` (at most 200 characters); `TestSafeName`; `TestWordsHaveNoFirstNames` (mark, grace, bill, jane not listed)
- [ ] Run, see them fail; write it; run, see them pass; commit

### Task 2: Reading one transcript

**Files:** Create `scan.go`, `signals.go`, `scan_test.go`, `fixture_test.go` (writes made-up transcripts, one builder function per record type in background.md)

**Consumes:** nothing from Task 1.
**Produces:**
- `type kind int` with `typed, correction, interruption, rejection, toolError, hookError, command, ownCommand, compaction`
- `type event struct { kind kind; id, session, cwd, label, text string }`
- `scan(f source, since time.Time) (scanned, error)`; `scanned{events []event; cwd string; badLines int}`; `source{path, session string; subagent bool}`
- `findFiles(root string, since time.Time) (found, error)`: transcripts, tool-result counts by session, unreadable count

- [ ] Tests, one per signal: `TestTheUsersWords` (string, text blocks, queued command counted; meta, sidechain, peer, task notification, compaction summary, command tags, ``You are `0D1` ``, forum wake-up not), `TestCorrections` (topics; `no problem, carry on` isn't one; the first message of a session isn't one), `TestInterruptions` (tool and reply; one straight after a rejection counts once), `TestRejections`, `TestToolErrors` (labels), `TestHookErrors`, `TestCompactions`, `TestSubagents`, `TestSince`, `TestBrokenLines`, `TestFindFiles` (old file skipped, link not followed, tool-results counted)
- [ ] Fail, write, pass, commit

### Task 3: Commands

**Files:** Create `commands.go`, `commands_test.go`

**Produces:** `commandLabels(script string) []string`

- [ ] `TestCommandLabels` table: `make test` -> `make test`; `cd x && git -C /a/b rebase main` -> `git rebase`; `TOKEN=abc gh pr view 3` -> `gh pr view`; `ssh box.example.com` -> `ssh`; `docker compose up -d` -> `docker compose up`; `npm run zebedee` -> `npm run`; `./scripts/zebedee.sh` -> nothing; a heredoc with `git push` inside -> nothing for it; `echo "git push && make x"` -> nothing; `ls | grep x` -> nothing
- [ ] Fail, write, pass, commit

### Task 4: Counting and the markdown

**Files:** Create `similar.go`, `digest.go`, `render.go`, `digest_test.go`

**Consumes:** everything above.
**Produces:**
- `type Options struct { Root string; Since, Now time.Time; Excerpts bool; Skip string; MaxBytes int }`
- `Build(o Options) (*Digest, error)`, `(*Digest).Markdown() []byte`

- [ ] Tests: `TestDigestCounts` (a fixture week gives the exact lines, such as `- 3 x wording, inout (2 sessions)`), `TestRepeatedRequests` (two wordings in two sessions group; one session doesn't), `TestResumedSessionCountsOnce`, `TestDeletedFolder`, `TestImproverLeftOut`, `TestNothingPersonal` (the personal data in every field a transcript has, none in the output), `TestNoExcerpts` (no word of any message), `TestSizeCap` (thousands of patterns: at most MaxBytes, most frequent kept, says how many left out), `TestNoTranscripts`
- [ ] Fail, write, pass, commit

### Task 5: The setting

**Files:** Modify `internal/settings/settings.go`, `settings_test.go`, `README.md` (settings table)

**Produces:** `type Improvements struct { Excerpts bool }`, `Settings.Improvements`, default true

- [ ] `TestLoadDefaults` gains it; `TestLoadImprovementsExcerptsOff`; commit by itself

### Task 6: The command (needs 0B for the dispatch line)

**Files:** Create `internal/cli/improve_digest.go`, `improve_digest_test.go`; one line in `internal/cli/improve.go`

**Produces:** `improveDigest(args []string, stdout, stderr io.Writer) int`

- [ ] Tests: default to stdout; `--out` makes the folder, mode 0600; `--since 36h`, `--since 7d`, `--since x` exits 2; unknown flag exits 2; `--no-excerpts`, the setting off, and a broken settings file each give no excerpts
- [ ] Commit; the dispatch line in a commit of its own once `imp-repo` has it

### Task 7: Speed and the checks at the end

- [ ] `BenchmarkBuild` in `bench_test.go`: about 1 GB of generated transcripts (size from `DIGEST_BENCH_MB`, default 1024), under 60 s
- [ ] `make test`, `make lint`; a reviewer on the diff against this plan; a second trying to get personal data through; fixes; merge `improve`; final status
