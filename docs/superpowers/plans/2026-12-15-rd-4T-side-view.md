# Side view Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** An agent can open a read-only view beside its own session, and A can switch to it, read it and close it.

**Architecture:** The MCP process turns text, a file or a command into text. The server cleans and keeps one view per tab in a file, and sends it to windows on that tab. The window draws it as a fifth focusable block in a split of the main area.

**Tech Stack:** Go, Bubble Tea v2, lipgloss v2.1.1, x/ansi v0.12.0, goldmark v1.8.2 (new).

**Spec:** `docs/superpowers/specs/2026-12-15-rd-4T-side-view-design.md`

## Global Constraints

- Built on `rd-integration` at 845f9ed, merged here as main said (p339). Tasks 5 and 6 wait for 4R's key tables, and then 4Q's floats for the parts that need them.
- The session never goes under 80 columns inside its border (`layout.TermMin`, 82). `SideMin` is 42.
- At most 256 KB (`side.MaxText = 256 << 10`); a command gets 30 seconds.
- An agent's call never changes focus, sends a key, or calls `leaveCopy`.
- Hints show only in the bottom bar. No em-dashes; the user is "A" in comments.
- Files owned by others (4R: `block.go`, `focus.go`, `mouse.go`, `keys`; 4Q: `float.go`) change only as agreed in the forum.
- Run tests with `env -u INOUT_TAB_ID -u INOUT_SOCKET`.

## Review Focus

- The agent replaces the view while A's close question is up: the new one stays (Task 6).
- The window narrows past the split while the view has focus: A still sees what has the keys (Task 5).
- A is dragging a selection as the view opens: the selection survives (Task 5).
- A question from the session while the view covers it: A is still notified (Task 5).
- A command that starts a background child holding its output open: the tool still answers at 30 seconds (Task 4).

## Files

| File | What it's for |
|---|---|
| `internal/side/side.go` (new) | The view's type, limits and cleaning |
| `internal/side/draw/draw.go` (new) | Markdown and text to styled lines. Its own package, so `protocol` doesn't import goldmark or lipgloss |
| `internal/layout/split.go` (new) | Dividing the main area |
| `internal/server/side.go` (new) | Keeping, sending and dropping views |
| `internal/mcp/side.go` (new) | The two tools, reading a file, running a command |
| `internal/app/sideview.go` (new) | The block: drawing, keys, mouse, when it shows |
| `protocol.go`, `server.go`, `claude.go`, `client.go`, `view.go`, `model.go`, `frame.go`, `shellmouse.go`, `catalogue.go` | Hooks only |

Tasks 1, 2 and 3 touch nothing in common once Task 1's type exists, so 2 and 3 can run together. The rest are in order.

### Task 1: The view and its cleaning

**Files:** Create `internal/side/side.go`, `internal/side/side_test.go`

**Produces:**
```go
const MaxText = 256 << 10
type Format string // Markdown = "markdown", Text = "text"
type View struct {
	Title  string `json:"title"`
	Text   string `json:"text"`
	Format Format `json:"format"`
	Rev    int64  `json:"rev"` // UnixNano when it was set
	At     time.Time `json:"at"`
}
func New(title, text string, f Format, at time.Time) (View, error)
```

- [ ] **Step 1: Failing tests.** `TestNewCleans`: `"a\x1b[31mb\x1b]0;t\x07\r\n\tc‮\xff"` gives `"ab\n    c�"`. `TestNewKeepsIndentation`: `"  x\n    y"` is unchanged. `TestNewRefuses`: an empty or blank title gives `give it a title`; `MaxText+1` bytes gives an error containing `256 KB`; format `"html"` gives `format is markdown or text`. `TestNewCutsTheTitle`: a 200-character title with a newline is one line of at most 80 characters.
- [ ] **Step 2:** `go test ./internal/side` fails to build.
- [ ] **Step 3:** Implement `New`: `strings.ToValidUTF8` with U+FFFD, then `ansi.Strip`, then drop control and bidi characters except `\n`. Reuse the character rules in `internal/claude/oneline.go` by exporting the predicate, not copying it. The size is checked before cleaning, and cleaning may make the text longer (tabs), which is fine.
- [ ] **Step 4:** Tests pass.
- [ ] **Step 5:** Commit `feat(side): a side view's content, cleaned and limited`.

### Task 2: Drawing it

**Files:** Create `internal/side/draw/draw.go`, `draw_test.go`, `testdata/*.golden`; modify `go.mod`, `go.sum`

**Consumes:** `side.View`. **Produces:**
```go
type Styles struct{ Text, Muted, Heading, Code lipgloss.Style }
// Lines (package draw) is v as lines for a view w cells wide. Lines from code, tables and
// text can be wider than w; the caller cuts them.
func Lines(v side.View, w int, s Styles) []string
```

- [ ] **Step 1: Failing tests.** Goldens at widths 40 and 120 of one fixture with every construct in the spec's Drawing section. `TestProseFits`: every prose line is at most `w` wide by `ansi.StringWidth`. `TestDiagramKeepsItsLines`: a fenced box drawing 60 wide comes back line for line at `w` 40. `TestWideCharacters`: a table with `日本` and `👩‍💻` has every row the same width. `TestRaggedTable`: rows with too few and too many cells don't panic. `TestHuge`: 256 KB on one line, 100,000 lines and 5,000 nested `>` each finish in under 2 seconds. `FuzzLines`: never panics for `w` from 1 to 200.
- [ ] **Step 2:** They fail.
- [ ] **Step 3:** `go get github.com/yuin/goldmark@v1.8.2`. Parse with `extension.Table`, `TaskList` and `Strikethrough`; walk the tree and wrap prose with `ansi.Wrap`. HTML blocks show as source. Indentation stops growing at 8 levels.
- [ ] **Step 4:** Tests pass, then `go test ./internal/side/draw -fuzz FuzzLines -fuzztime 60s`.
- [ ] **Step 5:** Commit `feat(side): markdown and text drawn to a width`.

### Task 3: Keeping and sending it

**Files:** Create `internal/server/side.go`, `side_test.go`; modify `internal/protocol/protocol.go` (`TabInfo`, `Message`, types), `internal/server/server.go` (`calls`, `tabsMessage`), `claude.go` (`arrived`, the SessionEnd hook), `client.go` (message switch), `tabs.go` (`drop`)

**Consumes:** `side.New`. **Produces:**
```go
// protocol
TypeSide      = "side"       // server to window: Tab, Side
TypeSideClose = "side-close" // window to server: Tab, Title
type SideInfo struct { Title string `json:"title"`; Rev int64 `json:"rev"` }
TabInfo.Side *SideInfo  `json:"side,omitempty"`
Message.Side *side.View `json:"side,omitempty"`
// calls, Caller is the session
"side-open"  {title, text, format} -> {"onScreen": bool, "replaced": string}
"side-close" {}                    -> {"closed": string} // "" for none
```
If `Message` has no `Title` already, add one.

- [ ] **Step 1: Failing tests.** `TestSideReachesWindowsOnTheTab`: two windows, one on the tab, and only that one gets `TypeSide`; both get `TabInfo.Side`. `TestSideOnArriving`: the other window goes there and gets it once, and not again on coming back at the same revision. `TestSideChangesNoFocus`: the window's focused tab and the PTY's input are as before. `TestSideSurvivesARestart`. `TestSideGoes`, a table: tab closed goes; SessionEnd `prompt_input_exit` goes; `clear` stays; `other` stays. `TestSideCloseNamesIt`: `TypeSideClose` with an old title changes nothing. `TestSideRefusesAFloatShell`: error `a shell in a float can't have a side view`; a harness is allowed. `TestSideBadFile`: an unreadable file and one for a missing tab are both removed at start, and the server starts.
- [ ] **Step 2:** They fail.
- [ ] **Step 3:** Implement with `map[string]side.View` under its own mutex, files in `paths.StateDir()/side`, and a per-client `sentSide map[string]int64`. Don't hold the mutex while writing or sending. No `lookTab`: the caller is the session. 4Q's shells belong to no tab once it merges, so use its test for a shell in a float, not `FloatOf`, when taking in that merge.
- [ ] **Step 4:** `env -u INOUT_TAB_ID -u INOUT_SOCKET go test -race ./internal/server -run Side` passes.
- [ ] **Step 5:** Commit `feat(server): a session's side view, kept and sent to its windows`.

### Task 4: The tools

**Files:** Create `internal/mcp/side.go`, `side_test.go`; modify `internal/mcp/server.go` (two registrations), `internal/plugin/catalogue.go` (`BuiltinTools`), `scripts/seeddemo/fake.go`

**Consumes:** the calls in Task 3. **Produces:** tools `open_side_view {title, text?, path?, argv?, format?}` and `close_side_view {}`; `seed-demo tool <key|tab> <name> <json>`, which has the fake Claude call a tool through a real `inout mcp`.

Description of `open_side_view`, exactly: `Opens a read-only view beside this session for the user to look at, such as a flowchart, a plan or an overview, or replaces the one there. Give one of text, path (a file) or argv (a command, run once in this folder for at most 30 seconds). It's a snapshot: call again to refresh it. It doesn't take the user's keys. It's about 45 columns wide beside the session, and up to the whole main area when the user makes it bigger. Markdown headings, lists, tables and code blocks are drawn. Draw diagrams with box characters inside a code block; Mermaid, HTML, images and colours are not drawn. One view per session, so put two things in one text under headings. At most 256 KB.`

- [ ] **Step 1: Failing tests.** `TestOneSource`: none or two of text, path and argv gives `give one of text, path or argv`. `TestFormatDefaults`: text and `.md` are markdown, `.go` and argv are text. `TestLongFileIsCut`: the last line is `Cut at 256 KB.` and the whole is within `MaxText`. `TestBinaryFile`: refused with `isn't a text file`. `TestCommand`: both outputs are there, and exit 3 ends with `Exit code 3.` `TestCommandHangs`: with the limit set to 200 ms, `sh -c 'sleep 60 & echo hi; wait'` answers within 2 seconds, shows `hi`, ends with `Stopped after 200ms.` (whole seconds read `Stopped after 30 seconds.`), and leaves no `sleep`. `TestAnswer`: `The user has this session on screen.` or `The user isn't looking at this session; its row shows there's a view.`
- [ ] **Step 2:** They fail.
- [ ] **Step 3:** Implement. Read at most `MaxText+1` bytes from a file or command. `Setpgid`, kill the group at the limit, and set `cmd.WaitDelay`.
- [ ] **Step 4:** `go test ./internal/mcp ./internal/plugin ./scripts/...` passes.
- [ ] **Step 5:** Commit `feat(mcp): open_side_view and close_side_view`.

### Task 5: Beside the session

**Files:** Create `internal/layout/split.go`, `split_test.go`, `internal/app/sideview.go`, `sideview_test.go`; modify `model.go` (`shown`, `covered`, `Update`), `view.go`, `frame.go`, `shellmouse.go`, `server.go` (app); by agreement `float.go` (`termArea`, `termOrigin`), `block.go`, `focus.go`

**Consumes:** `TypeSide`, `TabInfo.Side`, `draw.Lines`. **Produces:**
```go
// layout
const SideMin = 42
type Split struct { Term, Side Rect; Beside bool } // Side is zero when it has no place
func SplitMain(main Rect, big bool) Split
// app
BlockSide BlockID
func (m *Model) sideViewHidden(tab string) bool // for 4R's ◫
func (m *Model) mainSplit() layout.Split        // the open session's, with no view Term is the whole main area
func (m *Model) sessionArea() (w, h int)        // tabArea and tabOrigin stay the whole main area
func (m *Model) sessionOrigin() (x, y int)
func (m *Model) settleSide()                    // takes a new, changed or closed view, unless A is off the live screen
```

- [ ] **Step 1: Failing layout test.** For every main width from 20 to 400: `Term` is at least 82 whenever `Beside`; the two cover main with no overlap; `Side` is at most half; `Beside` starts at 124; at 131 they're 82 and 49; `big` gives `Side` all of main and the same `Term` as not big.
- [ ] **Step 2: Failing app tests.** `TestSideOpensWhileTyping`: type `ab`, take `TypeSide`, type `cd`; the session gets `abcd`, focus stays on the terminal, and the show sent is 80 columns. `TestSideWaitsForCopyMode`: in copy mode, scrolled back and mid-drag, taking it sends no show and keeps the selection, and it's beside once that ends. `TestSideNoRoom`: at 130 columns it isn't drawn, `sideViewHidden` is true and the title has `◫`. `TestSideCovers`: the show has `Covered` and the same size as before. `TestSideResize`: focused at 200, resized to 130, the view covers the main area; back at 200 it's beside. `TestSideGoesWhileFocused`: focus goes to the terminal. `TestSideOtherSession`: switching session shows no view, and coming back shows it. `TestSideScrollKept`: same title keeps the row, a new title starts at the top. Goldens `side-200x50`, `side-big-200x50`, `side-hidden-130x40`, `side-shown-90x30`.
- [ ] **Step 3:** They fail.
- [ ] **Step 4:** Implement. `big` is per session and per window, and means "covers the main area" at every width. `settleSide` runs at the end of `Update`. Cut lines with `ansi.Cut`; keep drawn lines by width and revision. The terminal's cursor is hidden while covered.
- [ ] **Step 5:** `go test ./internal/layout ./internal/app` passes; read each golden.
- [ ] **Step 6:** Commit `feat(app): the side view, beside the session or in its place`.

### Task 6: Switching to it and closing it

**Files:** Modify `internal/app/sideview.go`, `sideview_test.go`, `shellmouse.go`, and 4R's new tables in `internal/keys` (`SideView Action = "side-view"`, prefix `v`, group Session), help and README

**Consumes:** Task 5; 4R's key tables; `GoToFixed` and `ScopeOpen` (4R, 4Q). Without those two merged, leave the open-float case until they are.

If 4Q merges first (agreed in p335), add two things in its `floatscope.go`: `◫` on a harness tab when `sideViewHidden` says so, and prefix `v` let through, which closes the float and goes to that harness in the main area with its view. Test both: `TestSideMarkOnAFloatsHarness` and `TestSideKeyFromAFloat`.

- [ ] **Step 1: Failing tests.** A table of every row in the spec's Keys section. `TestSideKeysStay`: every printable key with the view focused sends the session nothing. `TestSideCloseAsks`: `x` shows `Close "Plan"?` with `The agent can open it again.`; `n` keeps it; `y` sends `TypeSideClose` with `Plan`. `TestSideReplacedWhileAsked`: the view becomes `Diagram`, `y` sends `Plan`, and `Diagram` is still drawn. `TestSideMouse`: a click focuses it, the wheel over it scrolls it and not the session, and the wheel over the session doesn't scroll it. `TestSideHints`: the bar has scroll, bigger, close and back, and the view's own text has none of them. `TestSideVimOff`: the arrows do what `hjkl` do.
- [ ] **Step 2:** They fail.
- [ ] **Step 3:** Implement as a `Block`, so `listKey` and `keys.Nav` do the moves. Reuse `m.ask`.
- [ ] **Step 4:** Tests pass, and update help and README.
- [ ] **Step 5:** Commit `feat(app): switch to the side view, make it bigger and close it`.

### Task 7: Real run, review and hand-over

- [ ] `wt-run.sh 4T /Users/aaronmachin/inout-rd-sideview start 200 50`, then `seed-demo tool` to open a flowchart and then an overview. Capture both, and again at 130x40 and 90x30, the close question, and a session off screen with a view. Save to `evidence/4T/` with a README.
- [ ] Check `SideMin` by eye at 193 and 200 columns and change it if the view is too thin to read.
- [ ] Ten minutes as A: keyboard only, then mouse only.
- [ ] `env -u INOUT_TAB_ID -u INOUT_SOCKET make test` and `make lint` are clean.
- [ ] A fresh reviewer reads the diff against this plan and the checklist in `docs/design-guidelines.md`. Fix what it finds and rerun the tests.
- [ ] Stop the throwaway and post the final `status` to main.
