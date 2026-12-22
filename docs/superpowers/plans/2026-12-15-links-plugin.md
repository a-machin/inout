# Links Plugin Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** A built-in `links` plugin: prefix then `l` drops a list of every link seen in the focused tab (scrollback, plus Claude's transcript in a Claude tab), newest first, Enter opens, `p` or a click on the pin pins it.

**Architecture:** A pure scanner package (`internal/linkscan`) finds and classifies links. The server gains `tab/links` (scan the whole scrollback server-side). The plugin list API gains per-tab rows, a clickable mark column and a `list/opened` notification. The built-in in `internal/builtin/links` follows `internal/builtin/notes`: own JSON-RPC client, data folder, fake-host tests.

**Tech Stack:** Go, the repo's plugin host (JSON-RPC over stdio), lipgloss for drawing.

**Spec:** `docs/superpowers/specs/2026-12-15-links-plugin-design.md`

## Global Constraints

- Tests never touch A's live InOut: set `INOUT_CONFIG_DIR` and `INOUT_STATE_DIR` to `t.TempDir()`, blank `INOUT_SOCKET` and `INOUT_TAB_ID` wherever a test could reach them. Never run an installed `inout`, `make install` or `inout restart`. Never write under `~/.config/inout`, `~/.local/share/inout` or `~/.claude`.
- `make build test lint` passes at the end of each task (TestInfoIsQuick and TestReplayOnConnect are known flaky; rerun alone).
- Commits end with a blank line and `Co-Authored-By: Claude Opus 5.5 <noreply@anthropic.com>`.
- Keep `internal/app` changes to `pluginlist.go`, `droplist.go` and the one message-dispatch line they need; the redesign is rewriting the rest. Don't touch `internal/keys/keys.go`.
- New API pieces are API level 1 additions and are documented in `docs/plugins.md` in the same task.
- Prefix key is `l` (free); `L` stays reload.
- UK English in docs and user-facing text; no em-dashes.

## Review Focus

1. A URL wrapped across two terminal rows must come out whole (Task 2 test `TestTabLinksJoinsWrappedRows`).
2. Trailing punctuation and markdown: `(see https://x.y/a).`, `<https://x.y>`, `[t](https://x.y/a)` and `` `path/x.go` `` must give `https://x.y/a`, `https://x.y`, `path/x.go` (Task 1 table test).
3. Two tabs: tab A's links never show when the list opens on tab B, even before the plugin answers (Task 3 `TestPluginListRowsForOtherTabHidden`, Task 4 `TestRowsAreTabScoped`).
4. A huge transcript (tens of MB) opened twice reads only new bytes the second time (Task 5 `TestTranscriptReadsOnlyNewBytes`).
5. A pinned link that scrolled out of the scrollback still shows, pinned, after the plugin restarts (Task 4 `TestPinSurvivesRestartAndScrollOut`).

---

### Task 1: The link scanner

**Files:**
- Create: `internal/linkscan/linkscan.go`, `internal/linkscan/linkscan_test.go`

**Interfaces:**
- Produces:
  - `type Kind string` with consts `PR Kind = "pull request"`, `Artifact Kind = "artifact"`, `Web Kind = "web"`, `File Kind = "file"`.
  - `type Link struct { Text string; Kind Kind; Line int }` (`Text` is the URL or the path with its `:line[:col]` stripped; `Line` 0 when none).
  - `func Find(s string) []Link` in order of appearance, duplicates kept.
  - `func FindURLs(s string) []Link` (web kinds only, for tool output).
  - `func Classify(url string) Kind`.
  - `func Short(l Link) string`: PR `owner/repo #41` (GitLab `group/repo !12`), artifact `claude.ai artifact <first 8 of id>`, web host plus path without scheme (no trailing `/`), file the path plus `:line` when Line > 0.

- [ ] **Step 1: Write table tests** `TestFind` with these cases (input → `[]Link`):
  - `"open https://github.com/example/inout/pull/41."` → `{https://github.com/example/inout/pull/41, PR, 0}`
  - `"(see https://x.y/a)."` → `https://x.y/a` Web; `"<https://x.y>"` → `https://x.y`; `"[t](https://x.y/a)"` → `https://x.y/a`; `"https://en.wikipedia.org/wiki/Go_(language)"` keeps the balanced `)`.
  - `"https://gitlab.com/g/r/-/merge_requests/12"` → PR; `"https://claude.ai/artifact/0f3a9c1e-..."` and `"https://claude.ai/public/artifacts/..."` → Artifact.
  - `"Update(internal/app/view.go)"` → `internal/app/view.go` File; `` "`docs/x.md:42`" `` → `docs/x.md` Line 42; `"/Users/a/b.txt:3:9"` → Line 3; `"~/notes/todo.md"` → File.
  - Not files: `"and/or"`, `"1/2"`, `"v1.2/3"`, `"https://x.y/a.go"` (only the URL), `"a.go"` (no slash).
  - `TestShort` for each kind; `TestFindURLs` skips files.
- [ ] **Step 2: Run** `go test ./internal/linkscan/` → FAIL (package missing).
- [ ] **Step 3: Implement.** URL regex `https?://[^\s<>"'\x60]+`, then trim trailing `.,;:!?'"*` and a closing `)`/`]` that has no opener inside the match. Path regex: optional `~/` or `/` or `./`, then segments of `[\w.@+-]+` joined by `/`, at least one `/`, last segment containing a `.` followed by letters/digits, optional `:\d+(:\d+)?`; a path inside a URL match is skipped; the leading char before a path must not be a letter, digit or `:`.
- [ ] **Step 4: Run** `go test ./internal/linkscan/` → PASS.
- [ ] **Step 5: Commit** `feat(linkscan): find and classify links in text`.

### Task 2: `tab/links` on the server

**Files:**
- Modify: `internal/term/term.go` (new method), `internal/term/term_test.go`
- Modify: `internal/server/plugins.go` (beside `tab/read`, ~line 460), `internal/server/calls.go` if a helper fits there, `internal/plugin/permissions.go:11`, `internal/server/plugins_test.go`
- Modify: `docs/plugins.md` (methods table near `tab/read`, level 1 table)

**Interfaces:**
- Consumes: `linkscan.Find`.
- Produces: `func (t *Term) LinkTargets() []string`: the OSC 8 hyperlink URLs held in the scrollback and screen cells, oldest first, distinct (keep the last appearance). If the scrollback doesn't keep cell links (check `third_party/x-vt/scrollback.go:101`), return those on the screen only and say so in the doc comment.
- Produces: plugin method `tab/links {tab}` → `{"links":[{"text","kind","line","row"}]}`: every `linkscan.Find` hit over the whole of `tab.Term.PlainLines(0, 1<<30)` with wrapped rows joined (as `lastLines` in `calls.go:667` joins them), plus `LinkTargets()` classified with `linkscan.Classify`, one entry per distinct `text`+`line` at its last appearance, ordered oldest first by that appearance; `row` is the joined line index (OSC 8 targets get the row they were found on, or the last row when unknown). Permission `tabs.read-screen`. Errors as `tab/read`'s.

- [ ] **Step 1: Failing tests.** `TestTabLinksJoinsWrappedRows` (a tab whose term is fed a URL longer than its width; `tab/links` returns it whole), `TestTabLinksWholeScrollback` (feed 2,000 lines with a URL on line 10 and another on line 1,990; both returned, line-10 first), `TestTabLinksDistinctLastAppearance` (same URL on rows 1 and 50 plus another on row 20 → order: the other, then the repeated one), `TestTabLinksNeedsReadScreen`, and `TestLinkTargets` in term_test feeding `\x1b]8;;https://a.b/c\x1b\\label\x1b]8;;\x1b\\`. Follow the existing `tab/read` tests in `plugins_test.go` for setup.
- [ ] **Step 2: Run** `go test ./internal/term/ ./internal/server/ -run 'TabLinks|LinkTargets'` → FAIL.
- [ ] **Step 3: Implement** as above; add `"tab/links": "tabs.read-screen"` to the permission map; document it in `docs/plugins.md` (methods table, and the level 1 list).
- [ ] **Step 4: Run** the same tests → PASS; `go test ./internal/server/ ./internal/term/ ./internal/plugin/`.
- [ ] **Step 5: Commit** `feat(plugins): tab/links returns every link in a tab's scrollback`.

### Task 3: Plugin lists grow per-tab rows, a clickable mark and `list/opened`

**Files:**
- Modify: `internal/protocol/protocol.go` (`ListRow`, `PluginList`, a new `TypeListOpened` beside `TypeListChosen`)
- Modify: `internal/plugin/manifest.go:156-168` (`List.MarkKey`, validated: must be one of the list's `keys`), `internal/plugin/manifest_test.go`
- Modify: `internal/server/lists.go` (`cleanRows` keeps the new fields, cleans `mark` to at most 2 cells and no escape codes, `markStyle` one of the decoration styles; a `listOpened` handler sending the plugin `list/opened`), `internal/server/client.go:265` (dispatch), `internal/server/plugins.go:760` (copy `MarkKey` into `protocol.PluginList`), `internal/server/lists_test.go` or `plugins_test.go`
- Modify: `internal/app/pluginlist.go`, `internal/app/droplist.go`, `internal/app/pluginlist_test.go`
- Modify: `docs/plugins.md` (Lists section, `list/set` row fields, notifications table, manifest `[[lists]]`)

**Interfaces:**
- Produces: `protocol.ListRow` new fields `Tab string json:"tab,omitempty"` (row shows only when the list is opened on that tab; the tab a floating space belongs to counts as that tab), `Mark string json:"mark,omitempty"`, `MarkStyle string json:"markStyle,omitempty"`.
- Produces: `protocol.PluginList.MarkKey string json:"markKey,omitempty"`; manifest `mark_key`.
- Produces: `protocol.TypeListOpened = "list-opened"`: a window sends `{List, Tab}` when it drops a plugin list; the server sends the owning plugin `list/opened {list, tab, window}` with `tab` through `s.lookTab` as `list/chosen` does.
- Produces (app): in `pluginListBox`, when any visible row has a `Mark`, every row reserves a 3-cell column at its right edge (space plus the mark padded to 2 cells) drawn in `decorationColour(MarkStyle)` (text colour when empty). In `pluginListClick`, a click on a row inside that column, when the list has a `MarkKey`, calls `choosePluginRow(i, MarkKey, stay)` with that key's `Stay` instead of Enter; the highlight moves to the row as it does now. `dropClick` gains no list-specific code: pass the mark column's x range through a small optional parameter or wrap it in `pluginListClick`.

- [ ] **Step 1: Failing tests.**
  - app: `TestPluginListRowsForOtherTabHidden` (rows with `Tab: "t1"` and `Tab: ""`; focused on t2, only the untabbed row shows), `TestPluginListSendsOpened` (toggling the list sends `TypeListOpened` with the focused tab), `TestPluginListMarkClickSendsMarkKey` (click in the mark column sends `ListKey: "p"` and the list stays open since `p` has `stay`), `TestPluginListRowClickStillEnter` (click on the text sends `"enter"`), `TestPluginListMarkDrawn` (box contains the mark glyph at the row's right edge; no column reserved when no row has a mark, so existing goldens don't move).
  - manifest: `mark_key` not among `keys` is an error.
  - server: `list/set` keeps `tab`, `mark`, `markStyle`; a 3-cell mark is cut; an unknown `markStyle` is refused with `-32602` like `style`; `TypeListOpened` reaches the plugin as `list/opened`.
- [ ] **Step 2: Run** `go test ./internal/app/ ./internal/server/ ./internal/plugin/ -run 'PluginList|ListSet|ListOpened|MarkKey'` → FAIL.
- [ ] **Step 3: Implement** as in Interfaces. In `visibleRows`, a row with `Tab` shows only when it equals the focused tab's id (resolve a floating space's id to its owning tab the way the app already does for `list/chosen`; find that mapping, don't invent one).
- [ ] **Step 4: Run** the tests → PASS; `go test ./internal/...` for the three packages; update any golden only if it changed for a reason in this task.
- [ ] **Step 5: Docs** in `docs/plugins.md`, then commit `feat(plugins): lists get per-tab rows, a clickable mark and list/opened`.

### Task 4: The links built-in: list, pins and opening web links

**Files:**
- Create: `internal/builtin/links/links.go` (registration, `//go:embed inout-plugin.toml`), `inout-plugin.toml`, `rpc.go` (copy of `internal/builtin/notes/rpc.go`, adjusted package name; a plugin carries its own client), `serve.go` (Main, handle), `rows.go` (merge and sort), `pins.go` (store), `open.go`, `serve_test.go` (fake host modelled on `internal/builtin/notes/serve_test.go:44-367`, trimmed to what links needs), `rows_test.go`, `pins_test.go`
- Modify: `cmd/inout/main.go:19` (blank import), `internal/plugin` registry tests if they count built-ins

**Interfaces:**
- Consumes: `tab/links` (Task 2), `list/set` with `tab`/`mark`/`markStyle`, `list/opened`, `list/chosen` (Task 3), `linkscan.Short`.
- Manifest: id `links`, name `Links`, api 1, activation `["startup"]`, permissions `["tabs.read", "tabs.read-screen"]`; `[[commands]] id="links.show" title="Links" list="links.list"`; `[[keys]] key="prefix l" command="links.show" group="View"`; `[[lists]] id="links.list" title="Links" empty="No links in this tab yet." keys=[{key="p", label="pin", stay=true}] mark_key="p"`; `[[spaces]] id="links.file" title="File" icon="↗" command=["file"]` (used in Task 6; declare now). Events from `initialize`: `window/focus`, `tab/closed`, `tab/opened`, `tab/changed`.
- Produces: `type entry struct { Text string; Kind linkscan.Kind; Line int; Seen time.Time; Pinned time.Time }` (zero `Pinned` = not pinned); row id is `Text` plus `#` plus Line when Line > 0.
- Produces: `func order(es []entry) []entry`: pinned first by `Pinned` newest first, then the rest by `Seen` newest first, then cut to 500.
- Produces: `type pinStore` in `pins.go`, file `<dataDir>/pins.json`: `{"<key>": [{"text","kind","line","pinned"(unix s)}]}`; key is `session:<id>` when the tab record has a Claude session, else `tab:<id>`; `toggle(key string, e entry, now time.Time) (pinned bool)`, `pins(key string) []entry`, `forgetTab(id string)` (drops only `tab:` keys); atomic write (temp file then rename) after each change.
- Behaviour:
  - On `list/opened` and on `window/focus`, `refresh(tab)`: call `tab/links`, then (Task 5) the transcript, merge with that tab's in-memory `Seen` map: a link already known keeps its `Seen`; a new scrollback link gets `now - (count-1-index) ms` so scrollback order holds. Pins for the tab's key are added even when not found this time.
  - Rows: `text` `linkscan.Short`, `detail` the kind (`"pull request"`, `"artifact"`, `"web"`, `"file"`), `when` `Seen` unix seconds, `tab` the tab id, `mark` `"📌"`, `markStyle` `""` when pinned and `"muted"` when not, `style` `"accent"` when pinned.
  - The plugin keeps rows for the tabs it refreshed most recently, the latest tab's first, and sends one `list/set` of at most 500 rows in all.
  - `list/chosen` key `p`: toggle the pin, re-send rows (list stays open). Key `enter` on a web/PR/artifact link: `openURL(url)` runs `open` on darwin, `xdg-open` elsewhere, http(s) only; the command runner is a field on the plugin so tests swap it. Enter on a file goes to Task 6 (until then, do nothing).
  - `tab/closed`: drop that tab's rows and `Seen` map, `pins.forgetTab(id)`.

- [ ] **Step 1: Failing tests.**
  - `TestOrderPinnedFirstThenNewest`, `TestOrderCapsAt500` (rows_test.go).
  - `TestPinToggleAndPersist`, `TestForgetTabKeepsSessionPins` (pins_test.go, temp dir).
  - serve_test.go with the fake host answering `tab/links` from a per-tab fixture: `TestListOpenedSetsRows` (rows for t1 newest first, each with `tab: "t1"`, mark and detail), `TestRowsAreTabScoped` (refresh t1 then t2; every row carries its own tab), `TestPKeyPinsToTop` (`list/chosen` key `p` on the oldest link → next `list/set` has it first, `style` accent, `markStyle` ""), `TestEnterOpensWebLink` (runner gets `["open" or "xdg-open", url]`), `TestPinSurvivesRestartAndScrollOut` (pin, restart Main with the same data dir and a `tab/links` fixture no longer holding the link → still listed, pinned), `TestPrefixLKeyDeclared` (manifest parses, key `prefix l`).
- [ ] **Step 2: Run** `go test ./internal/builtin/links/` → FAIL.
- [ ] **Step 3: Implement** per Interfaces; register in `cmd/inout/main.go`.
- [ ] **Step 4: Run** `go test ./internal/builtin/links/ ./internal/plugin/ ./cmd/...` → PASS; `make build test lint`.
- [ ] **Step 5: Commit** `feat(links): the links built-in lists a tab's links, pins and opens them`.

### Task 5: Links from Claude's transcript

**Files:**
- Create: `internal/builtin/links/transcript.go`, `transcript_test.go`, `testdata/transcript.jsonl` (a short hand-written sample)
- Modify: `internal/builtin/links/serve.go` (`refresh` merges transcript links)

**Interfaces:**
- Consumes: the tab record's Claude session id (`session` on the tab record from `tabs/list` / `tab/changed`; see `internal/builtin/notes/serve.go:325` for the tab struct), `linkscan.Find`, `linkscan.FindURLs`.
- Produces: `type transcripts struct { root string; ... }` with `root` defaulting to `~/.claude/projects` (tests pass a temp dir), and `func (t *transcripts) links(session string) []entry`: finds `<root>/*/<session>.jsonl` (glob as `internal/builtin/notes/records.go:309-321`), reads from the offset it stopped at last time (per path; restart from 0 if the file shrank), decoding each JSONL line: `type` `assistant` or `user`, `timestamp` (RFC 3339) and `message.content` (a string, or blocks of `text`, `tool_use` with `input`, `tool_result` with `content` as string or blocks). `text` blocks and string content: `linkscan.Find` (files too); `tool_use` input values and `tool_result` content: `linkscan.FindURLs` only (d231). Each hit's `Seen` is its line's timestamp, the latest when seen twice. Accumulated per path; a partial last line (no newline yet) is left for next time.
- Behaviour in `refresh`: transcript entries merge with scrollback ones by row id; the later `Seen` wins.

- [ ] **Step 1: Failing tests.** `TestTranscriptLinks` (sample: an assistant text with a PR URL and `internal/x.go:3`; a tool_result with a grep line `internal/y.go:1:foo` and `https://example.com/a`; a user text with an artifact link → PR, file x.go, example.com, artifact; no y.go), `TestTranscriptReadsOnlyNewBytes` (count bytes read through an injected reader or by checking offset; append a line, second call returns the new link and reads only the appended bytes), `TestTranscriptPartialLine`, `TestTranscriptShrunkRestarts`, `TestRefreshMergesTranscript` in serve_test (tab with a session; rows include transcript links, ordered by timestamp).
- [ ] **Step 2: Run** `go test ./internal/builtin/links/ -run Transcript` → FAIL.
- [ ] **Step 3: Implement.**
- [ ] **Step 4: Run** → PASS; `go test ./internal/builtin/links/`.
- [ ] **Step 5: Commit** `feat(links): read links from Claude's transcript in a Claude tab`.

### Task 6: Files: only ones that exist, opened in the floating space

**Files:**
- Create: `internal/builtin/run/run.go` (moved from notes: `Editor() []string`, `Exec(argv []string) error`, `WaitForKey(r io.Reader)`), `run_test.go` if notes had tests for them (move them)
- Modify: `internal/builtin/notes/edit.go` (use `run`), `internal/builtin/links/serve.go`, `open.go`, `links.go` (`Programs: {"file": fileProgram}`), `serve_test.go`, `open_test.go`

**Interfaces:**
- Produces: file filter in `refresh`: a `File` entry is kept only if `os.Stat` finds it, resolving `~/` against the home dir, a relative path against the tab's folder (`dir`/`cwd` on the tab record), and an absolute one as is; its `Text` is then shown relative to the tab's folder when inside it, else absolute with `~` for home. The resolved absolute path is kept on the entry (`Abs string`) for opening. Pinned files that no longer exist stay listed (pins are A's choice).
- Produces: Enter on a file: write `<dataDir>/open/<tab>.json` `{"path": abs, "line": n}`, then `space/close {tab, space:"links.file"}` (ignore errors) and `space/open {tab, space:"links.file"}`.
- Produces: `fileProgram(args, stdin, stdout, stderr) int`: reads `$INOUT_PLUGIN_DATA/open/$INOUT_SPACE_OWNER.json`, `cd $INOUT_SPACE_DIR` when set, then `run.Exec(append(run.Editor(), "+N", path))` (the `+N` only when line > 0); on error prints one line and waits for a key, as notes' `editProgram` does.

- [ ] **Step 1: Failing tests.** `TestFilesMustExist` (temp folder as the tab's dir holding `a/b.go`; `tab/links` fixture returns `a/b.go` and `a/missing.go` → only `a/b.go`), `TestFileShownRelative`, `TestEnterOnFileOpensSpace` (fake host sees `space/open` with `links.file` and the open file holds the absolute path and line), `TestFileProgramArgs` (with `Exec` swapped through a package var: argv ends `+42 /tmp/.../b.go`), notes' existing tests still pass.
- [ ] **Step 2: Run** `go test ./internal/builtin/...` → FAIL on the new tests.
- [ ] **Step 3: Implement**; move the helpers without changing notes' behaviour.
- [ ] **Step 4: Run** `go test ./internal/builtin/...` → PASS; `make build test lint`.
- [ ] **Step 5: Commit** `feat(links): file links open in the floating space's editor`.

### Task 7: Docs, README and roadmap

**Files:**
- Modify: `docs/plugins.md` (Built-in plugins: add `links`), `README.md` (a short Links section near the notes/pins/tab history sections: prefix then `l`, Enter, `p`, the pin click, what counts as a link), `docs/roadmap.md` (stage 3 links bullet: mark done on 15 December with spec and plan paths; reword "This replaces the links in Claude's session summary, which stops collecting them" to say Claude's record keeps tickets and pull requests, d230), and the prefix key help if `README` lists prefix keys.

- [ ] **Step 1:** Edit the three docs in A's plain voice (UK English, no em-dashes).
- [ ] **Step 2:** `make build test lint` → PASS (readme.go may embed README; check `go test ./...` covers it).
- [ ] **Step 3: Commit** `docs(links): the links plugin in the README, plugin docs and roadmap`.
