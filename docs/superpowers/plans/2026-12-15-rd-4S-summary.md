# 4S Session summary Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** The Session block says what a session is for and where it's up to, from the agent's record or the built-in summary, with notes the agent adds through a new MCP tool.

**Architecture:** The server reads the built-in summary's `.claude.json` in `refreshFacts` beside the decisions record and sends it as `TabInfo.Auto`. Agent notes are saved on the tab's record like pins, set by the `session-notes` call and cleared by a window message. The window merges the two sources in one pure function that the block and the record float both draw from.

**Tech Stack:** Go, Bubble Tea v2, lipgloss, the MCP Go SDK, InOut's app test harness and goldens.

**Spec:** `docs/superpowers/specs/2026-12-15-rd-4S-summary-design.md`

## Global Constraints

- Build only after `git -C /Users/aaronmachin/inout-redesign merge-base --is-ancestor rd-integration redesign` succeeds, then `git merge redesign`. The code this plan names is as `rd-integration` has it (`cleanWhole`, `titleOf`, `Label` in `sessionFacts`; `home.go` is gone).
- Tasks 2, 3, 6 and 8 touch files outside the brief's list. Main said yes in p327, for the lines listed in p324 only: 4Q changes the same server files.
- Limits: 5 notes, 160 characters each. Summary 3 rows, Now 2, a question 3, a note 2. Block height from 7 up to `max(11, avail/2)`.
- Words exactly: `No summary yet`, `Now: `, `At 14:02: `, `As of 14:02`, `Claude's notes · 14:02`, `- `, `+2 more notes` (`+1 more note`), `No notes from Claude to clear`.
- Agent text is made safe with `claude.OneLineWhole(ansi.Strip(s))` on the server and `cleanWhole` in the window.
- Goldens at 200x50 and 140x40. Tests run with `env -u INOUT_TAB_ID -u INOUT_SOCKET`.
- Never A's InOut or `~/.claude`; real runs only through `wt-run.sh 4S`. Never a real Claude.
- Commits as in `git log`, ending with `Co-Authored-By: Claude Opus 5.5 <noreply@anthropic.com>`.

## Review Focus

1. `/clear` then new work in the same tab: neither the old summary nor the old notes show. Tests in Tasks 2 and 3.
2. A summary file half-written, not JSON, or an Ask's card: the last good one stays, and an Ask shows its answer. Test in Task 2.
3. Notes with colour codes, newlines, emoji or CJK: one safe line, counted in characters, never wider than the block. Tests in Tasks 3 and 5.
4. The block changes height as A moves with j/k, or a note arrives while the close question is up: the question stays whole and clicks land on the right row. Test in Task 5.
5. A short window (24 rows) with a full summary and five notes: name, state and context still show. Test in Task 5.

## Order

Task 1, 2 and 3 can run in parallel (2 reads fields 1 writes, but its tests write their own files). Then 4, 5, 6, 7, 8 in order: 5, 6 and 7 all use 4's lines. Task 6's prefix letter needs 4R's key tables.

---

### Task 1: The built-in summary says which session and turn it's from

**Files:**
- Modify: `internal/builtin/notes/record/dossier.go`, `internal/builtin/notes/record/run.go`
- Test: `internal/builtin/notes/record/run_test.go`

**Interfaces:**
- Produces: `Dossier` and `AskCard` each gain `Session string` (`json:"session,omitempty"`) and `At int64` (`json:"at,omitempty"`, unix seconds). `Run` sets them on what it returns: `Session` is the transcript's file name without `.jsonl`, `At` when `Run` began.

- [ ] **Step 1: Failing test** `TestRunSaysItsSession`, using the file's fake claude: a job with Transcript `<dir>/abc-123.jsonl` gives `d.Session == "abc-123"` and `d.At` between the times before and after; `Write` then puts `"session":"abc-123"` in `.claude.json`, and `.claude.md` doesn't contain `abc-123`. The same for `KindAsk`.
- [ ] **Step 2:** `go test ./internal/builtin/notes/record -run TestRunSaysItsSession` fails to compile.
- [ ] **Step 3:** Add the fields and set them after `parse`. The schemas and prompts don't change.
- [ ] **Step 4:** `go test ./internal/builtin/notes/...` passes.
- [ ] **Step 5:** Commit `feat(notes): the session summary says which session and turn it's from`.

### Task 2: The server sends the built-in summary

**Files:**
- Modify: `internal/server/record.go`, `internal/protocol/protocol.go`
- Modify: `internal/server/tabs.go` (`refreshFacts`, `entry`, `Tab`), `internal/server/server.go` (`tabsMessage`)
- Test: `internal/server/record_test.go`

**Interfaces:**
- Produces:
  - `TabInfo.Auto *SessionRecord` (`json:"auto,omitempty"`): the account InOut writes after each turn. Only Title, Summary, Now, PlanDone, PlanTotal and UpdatedAt are set.
  - `func readAuto(path string) (rec *protocol.SessionRecord, session string, err error)` in `record.go`
  - `func (ts *Tabs) autoPath(r store.TabRecord) string`: `<r.Repo>/.nvim/fterm/notes/<NoteID>.claude.json`, "" with no NoteID or Repo. It never asks git.
  - `Tab.Auto *protocol.SessionRecord`

- [ ] **Step 1: Failing tests**
  - `TestReadAuto`: `{"title":"T","summary":"S","now":"N","tasks":[{"name":"a","state":"done"},{"name":"b","state":"pending"}],"session":"s1","at":1797390000}` gives Summary `S`, Now `N`, PlanDone 1, PlanTotal 2, UpdatedAt 1797390000, session `s1`. Without `at`, UpdatedAt is the file's mod time. An Ask's card (`"question":"q","answer":"Yes: done"`) gives Summary `Yes: done`. `{` gives an error.
  - `TestAutoFollowsTheTab`: a Claude tab with session `s1` and a note shows `Auto` in the tabs message after `refreshFacts`; a rewritten file shows the new one; a broken file keeps the last; a file with `"session":"s0"` gives nil; after a SessionStart for `s2`, the `s1` file gives nil without the file changing; with no `session` in the file it shows.
- [ ] **Step 2:** `go test ./internal/server -run 'TestReadAuto|TestAutoFollowsTheTab'` fails.
- [ ] **Step 3:** Implement. `refreshFacts` keeps `autoPath`, `autoMod`, `autoRec` and `autoSession` on the entry, reads only when the path or mod time changed, and compares `autoSession` with the tab's current session each time. A tab with no session has no `Auto`.
- [ ] **Step 4:** Those tests and `go test ./internal/server -run 'Record|Facts'` pass.
- [ ] **Step 5:** Commit `feat(server): windows get the summary InOut writes after each turn`.

### Task 3: The agent's notes: tool, server and storage

**Files:**
- Create: `internal/server/sessionnotes.go`, `internal/server/sessionnotes_test.go`
- Modify: `internal/mcp/server.go`, `internal/mcp/server_test.go`, `internal/mcp/instructions.go`, `internal/protocol/protocol.go`
- Modify: `internal/store/store.go`, `internal/server/server.go` (one line in `tabsMessage`, one to register), `internal/server/closed.go` (`closedRecord`), `internal/server/client.go` (one case), `internal/plugin/catalogue.go` (`BuiltinTools`)

**Interfaces:**
- Produces:

```go
// store.TabRecord
AgentNotes *AgentNotes `json:"agentNotes,omitempty"`
type AgentNotes struct {
	Session string   `json:"session,omitempty"` // the Claude session they're from
	Notes   []string `json:"notes,omitempty"`
	At      int64    `json:"at,omitempty"`      // unix seconds
	Cleared []string `json:"cleared,omitempty"` // what A cleared in this session
}

// protocol
TabInfo.AgentNotes   []string `json:"agentNotes,omitempty"`
TabInfo.AgentNotesAt int64    `json:"agentNotesAt,omitempty"`
const TypeClearAgentNotes = "clear-agent-notes" // window to server: Tab

// server
const maxAgentNotes, agentNoteLength = 5, 160
func (s *Server) setAgentNotes(caller string, notes []string) (string, error) // op "session-notes", args {"notes": [...]}
func (ts *Tabs) ClearAgentNotes(tab string)
func agentNotesOf(r store.TabRecord) (notes []string, at int64) // none when they're another session's
```

  - MCP tool `session_notes`, args `notes []string` (required), op `session-notes`, description as the spec's quote.

- [ ] **Step 1: Failing server tests**
  - `TestSessionNotesReplace`: setting `["a","b"]` shows both with the time; `["c"]` shows only `c`; `[]` shows none. Answers: `"The user can see 2 notes."`, `"The user can see 1 note."`, `"Your notes are cleared."`
  - `TestSessionNotesLimits`: six notes gives the error `at most 5 notes: keep the ones the user most needs`; a note of 161 characters gives `note 1 is 161 characters, and the most is 160: shorten it`. Neither changes what's there. 160 CJK characters are taken.
  - `TestSessionNotesMadeSafe`: `"\x1b[31mred\x1b[0m\nline"` is stored as `red line`; blank ones are dropped.
  - `TestSessionNotesOnlyASession`: a shell tab with no Claude, and a Claude in a tab with `FloatOf` or `PanelOf`, get the error `only a session with its own row in InOut has notes`.
  - `TestSessionNotesClearedStayCleared`: after `["a","b"]` and `ClearAgentNotes`, `["a","c"]` shows only `c` and answers `"The user can see 1 note. Left out 1 the user cleared."`
  - `TestSessionNotesNewSession`: after `/clear` (SessionEnd reason clear, SessionStart `s2`), none show and `a` can be set again.
  - `TestSessionNotesKept`: they're there after saving and loading `tabs.json`, and after closing and reopening the tab once its Claude resumes the same session.
- [ ] **Step 2:** `go test ./internal/server -run TestSessionNotes` fails.
- [ ] **Step 3:** Implement. Clone before changing, as `AddPin` does. The current session is `r.Claude.ID`, else `r.ClaudeSession`; an empty one on either side matches. Clearing adds to `Cleared`, keeping the latest 20.
- [ ] **Step 4:** Passes.
- [ ] **Step 5: MCP.** Add `session_notes` to the list in `TestToolsAndInstructions` and test that a call sends op `session-notes` with `{"notes":["a"]}`. See it fail, then add the tool, the `BuiltinTools` name and this line in `Instructions`, after the one on `flag`: `Use session_notes for what the user needs to know about this session and can't see elsewhere; the tool says what counts.`
- [ ] **Step 6:** `go test ./internal/mcp ./internal/plugin ./internal/store ./internal/cli` passes.
- [ ] **Step 7:** Commit `feat: an agent can put notes in its session's summary`.

### Task 4: One account from the two sources

**Files:**
- Modify: `internal/app/sessionlines.go`
- Test: `internal/app/sessionlines_test.go`

**Interfaces:**
- Consumes: `TabInfo.Auto`, `TabInfo.AgentNotes`, `TabInfo.AgentNotesAt`.
- Produces:

```go
// account is what a session says about itself, from its record and the
// built-in summary.
type account struct {
	Summary             string
	Now                 string
	At                  int64 // when Now (or, with none, Summary) was written
	Old                 bool  // At is before A's last prompt
	PlanDone, PlanTotal int
}
func accountOf(t protocol.TabInfo) account
func nowLabel(a account, now time.Time) string // "Now: " or "At 14:02: "
func wrapTo(s string, w, n int) []string       // at most n rows, the last ending "…" when cut; replaces wrap2
func blockLines(th theme.Theme, f sessionFacts, w, h int) []styledLine // at most h rows
```

  - `linkLine`, `sessionFacts.Pick` and `actNextLink` go. `sessionLinks` and `linkLabel` stay for the record.

- [ ] **Step 1: Failing tests**
  - `TestAccountOf`, a table: record only; auto only; a record with only a title takes auto's summary, now and plan; a record's summary wins over auto's; a record's now from before PromptAt loses to a newer auto now; a record's now from after PromptAt wins; both from before PromptAt gives the newer with Old true; PromptAt 0 is never Old.
  - `TestBlockLines`, at w 33: the spec's drawing line for line; NeedsYou set shows the question in purple and no Now; Look does the same when NeedsYou is empty; Old with no Now gives `As of 14:02`; neither source gives LastPrompt as `"fix the login redirect"`, muted, at most 2 rows, and `No summary yet` with no LastPrompt; either source alone means no quoted prompt; a running shell gives `$ make test`, an idle one no such row.
  - `TestBlockNeverSaysWhatWent`: with a summary, a branch, a last prompt and links set, no row contains `Asked`, `Branch`, `link` or the prompt.
  - `TestBlockLinesFit`: five 160-character notes and a long summary at h 22, 17, 9 and 5. Never more than h rows or w cells. At 9 and up the name, state and context rows are there. With notes left out the last note row is `+N more notes` with the right N.
  - `TestStateLineStale` (main, p347): a tab with `Stale` set adds a muted ` · older build` to the end of its state line when the whole line still fits w, and nothing when it doesn't. A shell, which has no state line, doesn't say it.
- [ ] **Step 2:** `go test ./internal/app -run 'TestAccountOf|TestBlock'` fails.
- [ ] **Step 3:** Implement. To fit h: drop notes from the end (the "+N more" row counts as one, and the heading goes with the last note), then the summary to 2 and 1 rows, then Now or the question to 1, then cut rows from just above the context row.
- [ ] **Step 4:** Passes.
- [ ] **Step 5:** Commit `feat(app): a session's summary comes from its record or the one InOut writes`.

### Task 5: The block: height, no hints, no links

**Files:**
- Modify: `internal/app/sessionblock.go`
- Test: `internal/app/sessionblock_test.go`, goldens `internal/app/testdata/session-*.golden`

**Interfaces:**
- Consumes: Task 4's `blockLines(th, f, w, h)`.
- Produces: `Rows` gives `min(max(len(lines)+2, 7), max(11, avail/2))`, and with the close question up at least its own rows plus 2.

- [ ] **Step 1: Failing tests**
  - `TestSessionBlockGrows`: a bare session gives 7; the spec's drawing (11 rows) gives 13 at avail 48; five long notes give at most 24 at avail 48 and 11 at avail 20.
  - `TestSessionBlockHasNoHints`: no row of the View contains `o record`, `o notes`, `x close` or `⏎ open`, for each kind of session. `Hints` still has open, `o record` (not for a shell) and `x close` (not for a harness).
  - `TestCloseQuestionFits`: with the question up on a bare session, its whole text and `y close · n keep` show, still so after a tabs message that adds five notes, and a click on `y close` sends one `TypeClose`.
  - `TestSessionBlockNotASession`: with a tab of kind `notes`, `forum` or `board` open, the block says `Pick a session to see it here` and can't take focus.
  - `TestSessionBlockClicks`: in a block grown by notes, a click on the decisions text opens the decisions and one on a note does nothing.
- [ ] **Step 2:** They fail.
- [ ] **Step 3:** Implement: remove `pick`, `keyLine`, the link cases in `Do`, `Mouse` and `sync`, and the fixed `sessionRows`. The close question keeps its `y close · n keep`, as that's the question's answers and not a hint for a row.
- [ ] **Step 4:** Update goldens and read each diff: `session-s05` (record), `session-auto` (built-in only, new), `session-notes` (new), `session-waiting` (new), `session-norecord`, `session-harness`, `session-shell`, `session-close`, each at 200x50, and `session-notes-140` at 140x40. `session-s11-link` goes.
- [ ] **Step 5:** `go test ./internal/app` passes. Commit `feat(app): the Session block is a summary that grows with what it says`.

### Task 6: A clears the notes

**Files:**
- Modify: `internal/keys/keys.go` (constant, label, `All`, prefix `X` in 4R's SESSION group), `internal/app/keypress.go` (one case), `internal/app/tabcoming.go` (`aboutOpenTab`)
- Create: `internal/app/agentnotes.go`, `internal/app/agentnotes_test.go`

**Interfaces:**
- Produces: `keys.ClearAgentNotes keys.Action = "clear-agent-notes"`, label `Clear Claude's notes on this session`; `func (m *Model) clearAgentNotes(tab string) tea.Cmd`.

- [ ] **Step 1: Failing tests** `TestClearAgentNotes`: prefix `X` on a session with notes sends one `TypeClearAgentNotes` with its tab; with none it sends nothing and the bar says `No notes from Claude to clear`; from the Session block on a highlighted harness row it's the harness's; the Session block's `Hints` has `clear notes` only with notes, and a click on it does the same as the key; with a float up it does what rename does there.
- [ ] **Step 2:** They fail.
- [ ] **Step 3:** Implement. The tab is the block's `about` while the block or column 2 has focus, else the open one.
- [ ] **Step 4:** `go test ./internal/app ./internal/keys` passes. Commit `feat(app): prefix X clears the agent's notes`.

### Task 7: The full record

**Files:**
- Modify: `internal/app/recordfloat.go`, `internal/server/record.go`, `internal/server/client.go` (one case), `internal/protocol/protocol.go`, `internal/app/model.go` (one case for the answer)
- Test: `internal/app/recordfloat_test.go`, `internal/server/record_test.go`, golden `session-record-float.golden`, new goldens `record-auto.golden` and `record-ask.golden`

**Interfaces:**
- Consumes: `accountOf`, `nowLabel`, `autoPath`.
- Produces:

```go
const TypeRecord = "record" // window to server: ID, Tab; back to that window: the same, with Detail
type RecordDetail struct {
	Plan     []PlanStep    `json:"plan,omitempty"`
	Links    []SessionLink `json:"links,omitempty"`
	Decided  []string      `json:"decided,omitempty"`
	Details  []string      `json:"details,omitempty"`
	Question string        `json:"question,omitempty"` // an Ask's
}
// PlanStep gains Note `json:"note,omitempty"`: what it's doing, or what blocks it. Status can be "blocked".
// Message gains Detail *RecordDetail `json:"detail,omitempty"`.
func readDetail(path, session string) (*protocol.RecordDetail, error) // nil when it's another session's
```

- [ ] **Step 1: Failing server tests** `TestReadDetail`: task states map done to done, in_progress to active, pending to todo, blocked to blocked; a task's detail is its Note; a link's title, url and note become Label, URL and State; a link that isn't http or https is left out; an Ask's card gives Question; another session's file gives nil; every string is safe on one line. At most 30 of each list, each text at most 400 characters. `TestRecordAnswer`: a window sending `TypeRecord` gets one answer with its ID and Tab, and no other window does; a tab with no summary gets an answer with no Detail.
- [ ] **Step 2: Failing app tests**
  - `TestRecordShowsNotes`: `CLAUDE'S NOTES · 14:02` after NOW with every note uncut, and nothing when there are none.
  - `TestOpenRecordAlways`: a session with a record, with notes only, with the built-in summary only and with nothing each opens the float, and none runs a plugin command. A shell opens nothing. With nothing it says `Nothing written yet. It comes after its next turn.`
  - `TestRecordFillsFromAuto`: PURPOSE, NOW and the plan come from the agent's record, else the built-in one; both sources' links show once each by URL, the agent's first; DECIDED and DETAILS come last, before the times; an Ask has QUESTION then ANSWER in place of PURPOSE; `tab` then Enter opens a link that came from the detail.
  - `TestRecordAsks`: opening sends one `TypeRecord`; a tabs message with a new `Auto.UpdatedAt` sends one more; one with the same sends none; an answer for another tab or an old ID is ignored; with no answer the record still shows what the tab list gave.
  - `TestRecordCopies`: `y` puts the record's text on the clipboard with no colour codes.
  - `TestRecordHasNoHints`: no `tab links`, `o / esc close`, `d to answer` or right-hand `⏎`. `Hints` has tab, ⏎, d, y and esc. A click on a link still opens it.
- [ ] **Step 3:** They fail.
- [ ] **Step 4:** Implement. `recordChrome` becomes 2. NOW's heading is `NOW`, or `AT 14:02` when old. 4R makes a float's hints clickable (p325), so only the drawing changes here.
- [ ] **Step 5:** Passes, goldens read. Commit `feat(app): one record of a session, from its agent and from InOut's summary`.

The notes plugin's `notes.record` command, key `C`, space and view go once 4Q has answered (forum) and merged.

### Task 8: Seeds, docs, the real run and review

**Files:**
- Modify: `scripts/seeddemo/seed.go`, `README.md` (the Session block and record paragraphs, the `session_notes` tool, and the `tab` row, which is the record's now), `internal/app/help.go` words only if 4R says so

- [ ] **Step 1:** Seed one session with a built-in summary and no record, and one with three notes, set through the `session-notes` call as that tab. `go test ./scripts/...` passes.
- [ ] **Step 2:** README. `go test ./internal/app -run README` passes.
- [ ] **Step 3:** `wt-run.sh 4S <worktree> start 200 50`, and capture `record`, `auto`, `notes`, `waiting` and `shell` with both `text` and `shot`; again at 140x40. Press prefix `X`, restart the throwaway's InOut to see that notes stay, close and reopen the tab. Then ten minutes with the keyboard only and ten with the mouse only. Write `evidence/4S/README.md`. Stop it.
- [ ] **Step 4:** `env -u INOUT_TAB_ID -u INOUT_SOCKET make test` and `make lint` are clean.
- [ ] **Step 5:** A fresh review subagent reads `git diff redesign...` against this plan and the checklist at the end of `docs/design-guidelines.md`. Fix what it finds and rerun Step 4.
- [ ] **Step 6:** Commit, then the final status to main.
