# Notes and Asks Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Each tab's notes, Claude's record of each session and Asks, as one built-in plugin (`notes`) that looks and behaves exactly like InOut's own features, plus the plugin API additions that make that possible for any plugin.

**Architecture:** Part 1 extends the plugin API (manifest, server methods, protocol, app drawing) so a plugin can have space tabs in a tab's floating space, dropped lists and a text box drawn by InOut, a copy-mode key, settings-page rows, keys in InOut's own groups, a label slot, and a few tab methods. Part 2 builds the `notes` built-in on that API: a main process (`inout builtin notes`), two space-tab programs (`inout builtin notes edit`, `inout builtin notes record`), and packages for the notes files, the small Claude's run, Asks, and the record view.

**Tech Stack:** Go, Bubble Tea v2 (`charm.land/bubbletea/v2`), lipgloss v2, the existing plugin host (`internal/plugin`), JSON-RPC over stdio, the `claude` CLI (`claude -p`).

**Spec:** `docs/superpowers/specs/2026-12-05-notes-and-asks-design.md`. Read it, and `docs/plugins.md`, before any task.

## Global Constraints

- Never touch A's live InOut. Every test sets `INOUT_CONFIG_DIR` and `INOUT_STATE_DIR` to temp folders and blanks `INOUT_SOCKET` and `INOUT_TAB_ID` (the existing test helpers do this; use them). Never run an installed `inout`, `make install` or `inout restart`. Never write under `~/.config/inout`, `~/.local/share/inout`, `~/.config/nvim` or `~/.claude`. Never run the real `claude`: the notes plugin reads the program from the `plugins.notes.claude` setting (default `"claude"`), and tests point it at a fake script.
- `~/.local/share/nvim/floatterm-asks.json` is only ever read, and in tests a copy in a temp folder is used (its path is the `plugins.notes.floattermAsks` setting, default that path).
- `make build test lint` passes at the end of every task. `TestInfoIsQuick` and `TestReplayOnConnect` in `internal/holder` are known to be flaky: rerun alone if one fails.
- Every commit message ends with a blank line and `Co-Authored-By: Claude Opus 5.5 <noreply@anthropic.com>`.
- Everything the person sees (rows, titles, strip text, toasts, footers, about sentences) is plain UK English and never names a plugin. Palette titles: "Notes for this tab", "Claude's record for this tab", "Notes picker", "Add a line to this tab's notes", "Refresh Claude's record", "Ask a question", "Asks", "Keep this Ask".
- The API stays at level 1: additions only. `internal/plugin/apilevel_test.go` checks `docs/plugins.md`'s Level 1 table against what the server serves and sends, so each task that adds a method, notification, slot, context or permission updates `docs/plugins.md` in the same commit.
- "Feels built in" (the spec's table) is checked by every task review and the final review. A visible difference from InOut's own lists, text field, keys, toasts or settings rows is a failing review, not a nit.
- Keys (d71): `ctrl+shift+e` and `prefix e` notes; `ctrl+shift+o` and `prefix C` Claude's record (d73: main took prefix o for the project picker); `prefix O` picker; `prefix E` add a line; `Y` in copy mode adds the selection; `prefix a` ask; `prefix A` Asks list; `bar p` keeps an Ask. Groups: notes keys `View`, record and Asks keys `Claude`.
- The floatterm prompts and schemas (dossier and Ask) are copied word for word from `~/.config/nvim/lua/floatterm/claude_notes.lua` (`INSTRUCTIONS` near line 50, `SCHEMA` near 68, `ASK_INSTRUCTIONS` near 110, `ASK_SCHEMA` after it) and the Ask system prompt from `asks.lua` `M.prompt_for`, with `floatterm-goto`/`floatterm-offer-tab` lines replaced as Task 14 says. Read only.

## Review Focus

1. A line or block added to the notes while nvim has the file open: the file is only ever appended to with one `O_APPEND` write, never rewritten, so nvim's autoread picks it up and nothing A typed and saved is lost (test in Task 10).
2. A transcript that is huge, has a half-written last line, or has no real prompt in its last 4 MB (test in Task 11).
3. `claude` missing, failing, printing junk or hanging: the record is left exactly as it was and nothing shows on screen; a hang is killed at the time limit (test in Task 12).
4. The tab closing, or its note being moved, while a run is going: nothing is written anywhere (test in Task 12).
5. InOut's server restarting: the plugin starts again and puts back every label and `✎` from the files, Asks keep their closing clocks from `asks.json`, and a space tab's float comes back as a float (tests in Tasks 2 and 14).

---

## Part 1: the plugin API

### Task 1: Manifest and catalogue additions

**Files:**
- Modify: `internal/plugin/manifest.go`, `internal/plugin/catalogue.go`, `internal/plugin/permissions.go`, `internal/plugin/builtin.go`
- Modify: `internal/protocol/protocol.go` (`PluginsInfo` and friends)
- Modify: `internal/server/plugins.go` (`pluginsMessage`)
- Modify: `internal/cli` (`builtin` dispatch), `docs/plugins.md` (manifest table, contexts, slots, permissions, built-ins)
- Test: `internal/plugin/manifest_test.go`, `internal/plugin/catalogue_test.go`, `internal/plugin/builtin_test.go`, `internal/server/plugins_test.go`

**Interfaces:**
- Produces, in `internal/plugin`:
  - `type Space struct{ ID, Title, Icon string; Command []string }` (toml `spaces`)
  - `type List struct{ ID, Title, Empty string; Keys []ListKey }`, `type ListKey struct{ Key, Label string; Stay bool }` (toml `lists`)
  - `type Selection struct{ Key, Command string }` (toml `selections`)
  - `type Setting struct{ Key, Title, About, Type string; Choices []string; Min, Max int; Default any }` (toml `settings`; `Type` one of `bool`, `choice`, `number`, `text`)
  - `Command` gains `Space string` (toml `space`) and `List string` (toml `list`); `Key` gains `Group string` (toml `group`)
  - `Manifest` gains `Spaces []Space`, `Lists []List`, `Selections []Selection`, `Settings []Setting`
  - `Plugin` (catalogue) gains `Spaces []Space`, `Lists []List`, `Selections []Selection`
  - `Builtin` gains `Programs map[string]func(args []string, stdin io.Reader, stdout, stderr io.Writer) int`. `inout builtin <id> <program> [args]` runs `Programs[program]`; with no program it runs `Main` as now.
  - In a built-in's manifest, a space's or panel's `command` is the words after `inout builtin <id>`: `BuiltinManifest` rewrites `["record"]` to `[<inout binary>, "builtin", <id>, "record"]`.
  - Permission `tabs.type`. Context `tab.mine`. Slot `tab.label` (room 8).
- Produces, in `internal/protocol`: `PluginsInfo` gains `Spaces []PluginSpace{ID, Title, Icon}`, `Lists []PluginList{ID, Title, Empty string; Keys []PluginListKey{Key, Label string; Stay bool}}`, `Selections []PluginSelection{Key, Command}`, `Settings []PluginSetting{Plugin, Key, Title, About, Type string; Choices []string; Min, Max int; Default any}`; `PluginCommand` gains `Space`, `List`, `Builtin bool`; `PluginKey` gains `Group`.

Validation rules (each a refusal naming the field, like the existing ones):
- Space, list ids: the plugin's id or `<id>.<name>`, unique among its spaces, lists and panels. A space's `icon` is one character wide; `title` at most 20 characters; `command` not empty.
- `commands.space`/`commands.list` must name the plugin's own space/list; a command has at most one of `panel`, `space`, `list`.
- `keys.group` is empty or one of `Tabs`, `Claude`, `View`.
- A key may now be `bar ` plus one key: a single printable character that the tab bar doesn't use (`x r f c q K J H L h l j k g G` and digits are taken; check `internal/app/keypress.go` `tabBarKey` and `keys.Nav`). `ctrl+...` after `bar ` is refused.
- `selections.key`: one printable character copy mode doesn't use (`q v V o y p / [ ] n N i` and the `keys.Nav` moves are taken), naming one of its own commands. A command named by a selection isn't listed in the palette.
- `settings.key`: `[a-zA-Z][a-zA-Z0-9]*`, unique; `choice` needs at least two `choices`; `number` needs `min < max`; `default` matches the type.
- `[[spaces]]` and `[[lists]]` need no permission. `[[selections]]` needs none. `tab.label` needs `tabs.decorate`.

- [ ] **Step 1: Write the failing tests**

`TestManifestSpacesListsSelectionsSettings` parses a manifest with one of each and checks every field; `TestManifestRefuses` gains table rows: a space with a two-wide icon, a command with both `panel` and `space`, `keys.group = "Other"`, `bar x`, `bar ctrl+a`, a selection key `y`, a `choice` setting with one choice, a `number` setting with `min = 5, max = 5`. `TestBuiltinProgramCommand` registers a test built-in whose space command is `["record"]` and checks `BuiltinManifest` gives `[bin, "builtin", id, "record"]`. `TestBuiltinRunsProgram` runs `cli.Builtin([]string{"echo", "say", "hi"}, ...)` against a test built-in with `Programs["say"]` and checks its output. `TestPluginsMessageCarriesSpacesListsSettings` in `internal/server/plugins_test.go` checks the windows' plugins message lists them and the key's `Group`.

- [ ] **Step 2: Run them and see them fail**

Run: `go test ./internal/plugin/ ./internal/server/ ./internal/cli/ -run 'Manifest|Builtin|PluginsMessage'`
Expected: FAIL (unknown fields, missing types).

- [ ] **Step 3: Implement** the types, validation, catalogue copying, `pluginsMessage` fields, `Builtin.Programs` and the CLI dispatch, and the `docs/plugins.md` manifest rows.
- [ ] **Step 4: Run** `go test ./internal/plugin/ ./internal/server/ ./internal/cli/` and `make lint`. Expected: PASS.
- [ ] **Step 5: Commit** `feat(plugins): spaces, lists, selections, settings and key groups in the manifest`.

### Task 2: Space tabs

**Files:**
- Modify: `internal/store` (`TabRecord.Space string`, `json:"space,omitempty"`), `internal/server/tabs.go` or a new `internal/server/spaces.go`, `internal/server/client.go` (the `new` message), `internal/server/plugins.go` (methods), `internal/protocol/protocol.go` (`Message.Space`, `TabInfo.Space`), `internal/app/float.go` and `internal/app/plugins.go`, `docs/plugins.md`
- Test: `internal/server/spaces_test.go`, `internal/app/float_test.go` (or a new `spaces_test.go`)

**Interfaces:**
- Consumes: Task 1's `Space`, `PluginCommand.Space`.
- Produces:
  - `func (ts *Tabs) OpenSpace(owner, plugin string, sp plugin.Space, env []string) (*Tab, error)`: owner's float with `Space == "<plugin>/<space id>"`, started if there's none (one per owner per space, like `OpenPin`), `FloatOf: owner`, `Kind: "command"`, `Name: sp.Title`, `Renamed: true`, `Argv: sp.Command`, run in the plugin's folder with the panel environment (theme colours, `INOUT_PLUGIN_*`, `INOUT_TAB_ID`, `INOUT_SOCKET`) plus `INOUT_SPACE_OWNER=<owner>` and `INOUT_SPACE_ID=<space id>`.
  - `protocol.Message.Space` on `new` (with `FloatOf`): the window asks for that space tab; `TabInfo.Space` tells windows a float is one.
  - Methods `space/open {tab, space}` (opens it for the bar tab `tab`, and shows the floating space on it in the window the person last typed in, if that window is on `tab`) and `space/close {tab, space}` (closes that float). No permission (its own).
  - App: running a command with `Space` set is local: if the floating space shows that owner's space tab of this space, hide the space; otherwise show the space and ask for the space tab (`new` with `FloatOf`, `Space`), showing it when it comes (like `newSpaceTab` with a pin). In the space's row, a space tab shows its plugin's `Icon` then its title, exactly as `⌗` and `📌` are drawn.
  - Context `float` keeps its meaning.

- [ ] **Step 1: Failing tests.** `TestOpenSpaceStartsOnce` (two calls give one float with `Space` set, `FloatOf` owner, argv and `INOUT_SPACE_OWNER` in its env), `TestSpaceSurvivesRestart` (save, new `Tabs` from the same state dir: the float comes back with `Space` kept), `TestSpaceClosesWithOwner`, `TestSpaceOpenMethod` and `TestSpaceCloseMethod` through the plugin method table. In the app: `TestSpaceCommandOpensAndHides` (a `PluginCommand{Space: "x.notes"}` sends `new` with `Space` and shows the space; with that space tab showing, the same command hides it), `TestSpaceRowShowsIcon` (golden-style check that the row reads `✎ Notes`).
- [ ] **Step 2: Run** `go test ./internal/server/ ./internal/app/ -run 'Space'`. Expected: FAIL.
- [ ] **Step 3: Implement**, following `OpenPin` and `newSpaceTab`.
- [ ] **Step 4: Run** `go test ./internal/server/ ./internal/app/ ./internal/store/`. Expected: PASS.
- [ ] **Step 5: Commit** `feat(plugins): a plugin's own tabs in a tab's floating space`.

### Task 3: Dropped lists from plugins

**Files:**
- Create: `internal/server/lists.go`, `internal/app/pluginlist.go`
- Modify: `internal/protocol/protocol.go`, `internal/server/plugins.go`, `internal/plugin/permissions.go` (`OwnNotifications` gains `list/chosen`), `internal/app/model.go` (a `modePluginList` mode), `internal/app/droplist.go` only if a helper must widen, `docs/plugins.md`
- Test: `internal/server/lists_test.go`, `internal/app/pluginlist_test.go`

**Interfaces:**
- Consumes: Task 1's `List`, `PluginCommand.List`.
- Produces:
  - Method `list/set {list, rows}`: each row `{id, text, detail, when (unix ms, 0 for none), style, project}`. At most 500 rows, text cut to one line and 200 characters with escape codes taken out (reuse `pluginText`), `style` as decorations. The server keeps the latest rows per list and sends them to every window as `protocol.Message{Type: "list-rows", List: <id>, Rows: []protocol.ListRow}`, and to a window that connects. Cleared when the plugin stops or is removed.
  - Method `list/close {list}`: closes it in every window showing it.
  - Notification `list/chosen {list, row, key, tab, window}` (`key` is `"enter"` for Enter or a click). A window sends `protocol.Message{Type: "list-chosen", List, Row, Key, Tab}`.
  - App: a `PluginCommand.List` command opens the list locally from the rows it has (no round trip), mode `modePluginList`, drawn with `dropBox` exactly like the tab history: title ` <Title> `, rows `when` (drawn with `m.noteWhen`) then text then muted detail, the `Empty` text with no rows, footer ` enter open   <key> <label> ...   j/k move   esc close ` (short form ` enter open   esc close `). Rows with a `project` show only when it equals the focused tab's project. Moves, clicks, Esc, the prefix then the command's own key all through `dropKey`/`dropClick`. Enter, or a list key, sends `list-chosen` and closes the list unless the key has `Stay`. Rows updated while the list shows keep the selection on the same row id.

- [ ] **Step 1: Failing tests.** Server: `TestListSetSendsRows` (rows reach a connected window, are cut and cleaned), `TestListRowsToNewWindow`, `TestListChosenReachesPlugin`, `TestListClearedWhenPluginStops`, `TestListSetRefusesUnknownList` (`-32002`). App: `TestPluginListOpensWithoutServer` (opening sends nothing to the server), `TestPluginListMovesLikeTabHistory` (vim `j`, `5j`, `G`, `gg`, arrows), `TestPluginListEnterSendsChosenAndCloses`, `TestPluginListStayKeyKeepsOpen`, `TestPluginListProjectFilter`, `TestPluginListKeepsSelectionOnUpdate`, `TestPluginListPrefixKeyCloses`, and a golden test comparing its box to the tab history's for the same rows (same edges, colours, footer layout).
- [ ] **Step 2: Run** `go test ./internal/server/ ./internal/app/ -run 'List'`. Expected: FAIL.
- [ ] **Step 3: Implement.**
- [ ] **Step 4: Run** the packages' tests. Expected: PASS.
- [ ] **Step 5: Commit** `feat(plugins): lists dropped from the top centre, drawn by InOut`.

### Task 4: The text field from plugins

**Files:**
- Create: `internal/server/inputs.go`, `internal/app/plugininput.go`
- Modify: `internal/protocol/protocol.go`, `internal/server/plugins.go`, `internal/plugin/permissions.go`, `internal/app/model.go` (`modePluginInput`), `docs/plugins.md`
- Test: `internal/server/inputs_test.go`, `internal/app/plugininput_test.go`

**Interfaces:**
- Produces:
  - Method `input/show {tab, title, text}` → `{input}` (an id). Needs `ui.popup`. Title one line, 80 characters; text one line, 2,000. Shown in the window the person last typed in, if it's on `tab`, else when a window goes to `tab`. One per plugin per tab: another replaces it and the first is answered cancelled.
  - Notification `input/answered {input, text, cancelled, tab}`.
  - Protocol: `Message{Type: "input", ID, Tab, Title, Text}` to windows, `Message{Type: "input-answer", ID, Text, Cancelled}` back, `Message{Type: "input-close", ID}` when answered elsewhere.
  - App: a box dropped from the top centre (`dropBox`, title ` <title> `), one row holding the app's `Input` (rename's field, vim modes and all), footer ` enter ok   esc cancel `. Enter with blank text counts as cancelled.

- [ ] **Step 1: Failing tests.** `TestInputShowAnswered`, `TestInputReplacedAnswersCancelled`, `TestInputWaitsForWindowOnTab` (server); `TestPluginInputVimEditing` (`esc`, `dw`, `i` edit as in rename), `TestPluginInputEnterSends`, `TestPluginInputEscCancels`, `TestPluginInputBlankIsCancelled` (app).
- [ ] **Step 2: Run** and see them fail.
- [ ] **Step 3: Implement.**
- [ ] **Step 4: Run.** Expected: PASS.
- [ ] **Step 5: Commit** `feat(plugins): InOut's text field for a plugin's question`.

### Task 5: Keys in InOut's groups, tab bar keys, copy-mode selections, `tab.mine`

**Files:**
- Modify: `internal/keys/keys.go` (`PluginKey` gains `Group`; popup and strip place a key in its group), `internal/app/plugins.go`, `internal/app/keypress.go` (`tabBarKey`), `internal/app/copymode.go`, `internal/app/help.go` if help lists plugin keys apart, `internal/server/client.go` (`command` message gains `Text`, `Source`), `internal/server/plugins.go` (`command/run` params), `docs/plugins.md`
- Test: `internal/keys/keys_test.go`, `internal/app/plugins_test.go`, `internal/app/copymode_test.go`

**Interfaces:**
- Produces:
  - A key with `Group` shows in that group of the key popup and the strip, after InOut's own entries in it, never in "Plugins".
  - `bar <k>` keys: in the tab bar mode, `<k>` on the highlighted tab sends `command` with `Tab` = the highlighted tab, when the command's contexts hold for that tab.
  - `tab.mine` holds when the focused (bar mode: highlighted) tab's `OpenedBy` plugin is the command's plugin. `TabInfo` gains `OpenedBy string` (the plugin id, "" otherwise) so the window can tell.
  - Copy mode: with a selection, a selection's key sends `command` with `Text` (the selection, wrapped lines joined as `y` does) and `Source` (the tab's running command, else its name), then leaves copy mode and says nothing itself. Without a selection it does nothing.
  - `command/run` gains `text` and `source` when set.

- [ ] **Step 1: Failing tests.** `TestPluginKeyInGroup` (popup groups list the key under "View"), `TestStripPluginKeyInGroup`, `TestBarKeyRunsOnHighlighted`, `TestBarKeyWhenMine`, `TestSelectionKeySendsText` (wrapped lines joined), `TestSelectionKeyWithoutSelection`.
- [ ] **Step 2–4:** run, implement, run.
- [ ] **Step 5: Commit** `feat(plugins): keys in InOut's own groups, in the tab bar and in copy mode`.

### Task 6: Plugin settings on the settings page

**Files:**
- Modify: `internal/app/settingspage.go`, `internal/settings` (writing `plugins.<id>.<key>` in place, as `Set` writes a dotted key), `internal/server/plugins.go` (on `settings-changed`, send `settings/changed {settings}` to each running plugin whose `plugins.<id>` changed), `internal/plugin/permissions.go` (`settings/changed` in `OwnNotifications`), `docs/plugins.md` (settings now apply without a restart)
- Test: `internal/app/settingspage_test.go`, `internal/server/plugins_test.go`, `internal/settings/write_test.go`

**Interfaces:**
- Produces: the page lists the plugins' `Settings` rows after "Edit program", before "Keys", drawn and edited exactly like InOut's rows of the same kind (`bool` → `rowBool` with on/off words from `choices` if given, else "on"/"off"; `choice` → `rowChoice`; `number` → `rowNumber` with step 1; `text` → `rowText`), its `about` plus " Applies now.". A value not set shows the `default`. Saving writes `plugins.<id>.<key>`. The "Plugins' settings" row's about becomes "Each plugin's own settings, for plugins that don't list them here." and keeps its count.

- [ ] **Step 1: Failing tests.** `TestSettingsPageShowsPluginRows`, `TestSettingsPagePluginRowSaves` (file has `plugins.notes.askHours: 6`, other keys kept), `TestPluginToldSettingsChanged`.
- [ ] **Step 2–4:** run, implement, run.
- [ ] **Step 5: Commit** `feat(plugins): plugins' settings on the settings page, applying straight away`.

### Task 7: Tab methods, the label slot, Claude events from floats, built-in look

**Files:**
- Modify: `internal/server/plugins.go`, `internal/server/decorations.go`, `internal/server/notes.go`, `internal/server/notify.go` (toast title), `internal/plugin/host.go` (crash wording for built-ins), `internal/plugin/permissions.go`, `internal/app/tabbar.go` and `internal/app/rail.go` (draw `tab.label`), `docs/plugins.md`
- Test: `internal/server/plugins_test.go`, `internal/server/decorations_test.go`, `internal/app/tabbar_test.go`, `internal/plugin/host_test.go`

**Interfaces:**
- Produces:
  - `tab/open` gains `claude {appendSystemPrompt string, addDirs []string, model string}` for kind `claude`: the tab runs `claude --append-system-prompt <s> --add-dir <d>... --model <m> -- <prompt>`. `addDirs` must be absolute; `model` letters, digits, `-`, `.`.
  - `tab/goto {tab}` (`tabs.write`): the window the person last typed in goes to that bar tab, as `inout goto` does.
  - `tab/notes {tab}` → `{path}` (`tabs.read`): `s.notesPath(tab)`.
  - `tab/update` gains `note` (a note id `YYYYMMDD-xxxx`, or `""` to forget it). Giving a note another tab has takes it off that tab.
  - `tab/send` without `call`: allowed with `tabs.type` when the tab's `OpenedBy.Plugin` is the caller; otherwise as now (`-32003`).
  - Tab record gains `note`, `look` and `mine` (`pluginRecord(r, number, list, plugin string)`).
  - Claude events (`claude/*`, `claude/state`) gain `float` (the float's id) when the Claude runs in the tab's float.
  - Slot `tab.label`: up to 8 columns at the right end of the tab's first row, before the badges; one per tab, the latest write wins; styles as decorations. In the rail it isn't shown.
  - A built-in's toast about a tab is titled as InOut's own toasts about that tab are (emoji and name), and a built-in stopped after crashes is reported as "<Name> stopped working after 3 crashes" with no doctor hint.

- [ ] **Step 1: Failing tests.** `TestTabOpenClaudeArgs` (argv exactly as above), `TestTabOpenClaudeRefusesRelativeDir`, `TestTabGoto`, `TestTabNotesMakesFile`, `TestTabUpdateNoteMovesIt`, `TestTabSendOwnTabWithTypePermission`, `TestTabSendOtherTabRefused`, `TestPluginRecordNoteLookMine`, `TestClaudeEventFromFloatHasFloat`, `TestLabelSlotOnePerTab`, `TestTabBarDrawsLabelBeforeBadges`, `TestBuiltinToastTitledLikeInOut`, `TestBuiltinCrashWording`.
- [ ] **Step 2–4:** run, implement, run.
- [ ] **Step 5: Commit** `feat(plugins): tab methods, the label slot and the built-in look`.

## Part 2: the `notes` built-in

Layout, all under `internal/builtin/notes/`:

| Path | What |
| --- | --- |
| `notes.go` | Registers the built-in (`init`), embeds `inout-plugin.toml`, `Main` and `Programs` (`edit`, `record`) |
| `inout-plugin.toml` | The manifest (Task 9) |
| `rpc.go` | A small JSON-RPC client over stdin/stdout: requests with ids and answers, notifications to a handler, never blocking the read loop (tally's `serve.go` pattern) |
| `serve.go` | The main process: events, commands, lists, inputs, timers |
| `notesfile/` | Reading and appending the notes files, listing notes |
| `record/` | The small Claude's run: transcript, redaction, prompts, run, write, schedule |
| `asks/` | Asks: store, floatterm import, system prompt, closing |
| `view/` | The ✳ Claude tab's Bubble Tea program |

`cmd/inout` imports the package for its `init` (blank import).

### Task 8: The record package's pure parts: transcript and redaction

**Files:**
- Create: `internal/builtin/notes/record/transcript.go`, `redact.go`, `prompts.go`, `schema.go`, `dossier.go`
- Test: `internal/builtin/notes/record/transcript_test.go`, `redact_test.go`, `dossier_test.go`, `testdata/*.jsonl`

**Interfaces:**
- Produces:
  - `func ReadTurn(transcript string) (turn string, ok bool, err error)`: last 4 MB (`TailBytes = 4 << 20`), partial first line dropped, whole file if no prompt found; walks back to the latest real prompt as the spec says; formats as the floatterm (`Branch:`, `User:` cut to 2,000, `Claude:`, `$ cmd` cut 400 with `-> ok: <last 200>` or `-> failed: <last 400>`, `Edited`/`Wrote <path>`, `Tool <Name>: <json cut 200>` and `-> <result cut 200>`, quiet tools `Read Grep Glob LS TodoWrite ToolSearch` left out unless failed, sidechains skipped); over `MaxTurn = 20000` keeps the head and the tail with `(earlier part of the turn left out)`. `ok` is false with no prompt.
  - `func Redact(s string) string`: the floatterm's rules (`claude_notes.lua` lines 1417-1558), URLs kept with secret query values redacted.
  - `const DossierInstructions, AskInstructions string` (verbatim), `var DossierSchema, AskSchema json.RawMessage` (verbatim).
  - `type Dossier struct{ Title, Summary, Now string; Hashtags []string; Tasks []Task; Links []Link; Decisions, Details []string; ForYou string \`json:"for_you"\`; Mark string }`, `Task{Name, State, Detail}`, `Link{Title, URL, Note}`; `type AskCard struct{ Title, Question, Answer string; FollowUps []string \`json:"follow_ups"\`; Now, ForYou, Mark string }`.
  - `func (d *Dossier) Normalise()`, `func (c *AskCard) Normalise()` (the floatterm's `normalise`), `func (d Dossier) Text() string` (the `.claude.md` text, floatterm format), `func (c AskCard) Text() string`, `func (d Dossier) Progress() (percent, done, total int)` (done 1, in progress 0.5, rounded down).

- [ ] **Step 1: Failing tests** with transcripts in `testdata/`: `TestReadTurnLatestPrompt` (skips meta, sidechain, peer, task-notification, tool-result and interruption entries), `TestReadTurnFormats` (exact expected text for a small turn with a Bash ok, a Bash failure, an Edit, a quiet Read and a failed Grep), `TestReadTurnPartialLastLine`, `TestReadTurnNoPrompt`, `TestReadTurnCutsLong`, `TestReadTurnTailOfBigFile` (a 5 MB file); `TestRedact` table: PEM key, `Authorization: Bearer abc12345`, `password=hunter2`, `--api-key xyz`, `AKIA` key, `ghp_` token, a JWT, a long random string, `https://x.test/a?token=s3cret&page=2` → `token=[redacted]&page=2`, plain prose untouched; `TestNormalise` (hashtags `#a b` → `a-b`, unknown state → `pending`, non-http link dropped, missing title from summary, missing now from in-progress task); `TestDossierText` exact; `TestProgress`.
- [ ] **Step 2–4:** run (`go test ./internal/builtin/notes/record/`), implement, run.
- [ ] **Step 5: Commit** `feat(notes): read a Claude turn and redact it, as the floatterm did`.

### Task 9: The built-in's skeleton and the ✎ Notes tab

**Files:**
- Create: `internal/builtin/notes/notes.go`, `inout-plugin.toml`, `rpc.go`, `serve.go`, `edit.go`
- Modify: `cmd/inout/main.go` (blank import)
- Test: `internal/builtin/notes/notes_test.go`, `edit_test.go`, `internal/server/notes_e2e_test.go` (new, modelled on `decisions_e2e_test.go`)

**Interfaces:**
- Consumes: Tasks 1–7.
- Produces:
  - The manifest: `id = "notes"`, `name = "Notes"`, `activation = ["startup"]`, permissions `tabs.read`, `tabs.read-screen`, `tabs.write`, `tabs.type`, `tabs.decorate`, `claude.events`, `ui.notify`, `ui.popup`; decorations `tab.badge`, `tab.label`, `strip`; spaces `notes.notes` (title `Notes`, icon `✎`, command `["edit"]`) and `notes.record` (title `Claude`, icon `✳`, command `["record"]`); lists `notes.picker` (title `Notes`, empty "No notes in this project yet. Prefix then E adds a line.", key `d` "delete" stay) and `notes.asks` (title `Asks`, empty "No Asks yet. Prefix then a asks a question.", keys `p` "keep" stay, `x` "close" stay); the commands and keys in Global Constraints; settings `record` (bool, "Claude's record", default true, about "A small Claude writes a record of each Claude tab's session after each turn."), `model` (choice haiku/sonnet, "Claude's record model", default haiku), `askHours` (number 1–48, "Asks close after (hours)", default 4); selection `Y` → `notes.selection`.
  - `type client` in `rpc.go`: `func (c *client) call(method string, params, result any) error`, `func (c *client) notify(method string, params any)`, notifications to `func (p *plugin) handle(method string, params json.RawMessage)` on its own goroutine queue.
  - `edit` program: reads `INOUT_SOCKET` and `INOUT_TAB_ID`, asks `notes-path` (as `cli.NotesPath` does), reads the `edit` setting (`settings.Load(paths.Settings())`), and `syscall.Exec`s `edit... <path>`; an empty `edit` falls back to `$EDITOR`, then `vi`. On failure prints one line and waits for a key, so the float doesn't flash and vanish.

- [ ] **Step 1: Failing tests.** `TestManifestParses` (the embedded manifest passes `BuiltinManifest`), `TestEditProgramArgv` (with exec swapped for a recorder: argv is the edit setting plus the path from a fake socket), `TestNotesE2EOpenNotesSpace` (a real server in temp dirs with the built-in registered: a window runs `notes.open`; a float with `Space == "notes/notes.notes"` appears running `inout builtin notes edit`, and with `edit` set to a fake script it opened the tab's notes file).
- [ ] **Step 2–4:** run, implement, run.
- [ ] **Step 5: Commit** `feat(notes): the notes built-in and its Notes tab`.

### Task 10: Notes files, adding to them, and the picker

**Files:**
- Create: `internal/builtin/notes/notesfile/notesfile.go`
- Modify: `internal/builtin/notes/serve.go`
- Test: `internal/builtin/notes/notesfile/notesfile_test.go`, `internal/builtin/notes/serve_test.go`

**Interfaces:**
- Produces:
  - `func AddLine(path, text string, now time.Time) error`: appends `- 15:04 <text>\n`, after a blank line unless the file is empty, ends in a blank line, or its last line is a `- HH:MM ` note. One `O_APPEND` write.
  - `func AddBlock(path, source, text string, now time.Time) error`: appends `\n### 15:04 · <source>\n` + a fence of max(3, longest backtick run + 1) backticks + `\n<text>\n` + fence + `\n`, blank line before unless already there. One `O_APPEND` write.
  - `func HasContent(path string) bool`: more than one non-blank line, or one that isn't a `# ` heading.
  - `type Note struct{ ID, Title string; Changed time.Time; ClaudeTitle, Summary string; Tags []string }`; `func List(dir string) ([]Note, error)`: every `<id>.md` (not `.claude.md`) with content or a Claude record, newest first.
  - `func Delete(dir, id string) error`: the four files.
  - `func ClaudeJSON(notePath string) string`, `ClaudeMD`, `Folds` (sibling paths).
  - serve: `notes.line` → `input/show` "Note for <tab name>" → `AddLine`; `notes.selection` → `AddBlock` with `source`, strip "Added to notes for <tab name>" for 3 s (strip slot then cleared); the picker's rows (`list/set notes.picker`, one row per note per project with `project` set, `detail` Claude's title and `● <tab>` when a tab has it), refreshed on start, on `tab/changed`, after any add, delete or record write; Enter (`list/chosen`) → `tab/update note`, refused with strip text "Close the Notes tab first (prefix x)" while the tab has a `notes.notes` float; `d` → `popup/show` "Delete the notes <title>?" choices `y` "Delete them", `n` "Keep them" → `Delete`, refused the same way when open; `✎` badge (`tab.badge`, style `muted`) on each tab whose note `HasContent`, refreshed with the picker.

- [ ] **Step 1: Failing tests.** `TestAddLineJoinsList`, `TestAddLineBlankLineBefore`, `TestAddBlockFence` (text with four backticks gets a five-backtick fence), `TestAddKeepsConcurrentEdit` (write extra lines to the file between two adds: both kept, nothing rewritten), `TestHasContent`, `TestListNewestFirst`, `TestDelete`; serve with a fake host: `TestPickerRows`, `TestPickerAttachRefusedWhileOpen`, `TestSelectionAddsBlock`, `TestBadgeWhenContent`.
- [ ] **Step 2–4:** run, implement, run.
- [ ] **Step 5: Commit** `feat(notes): add lines and selections to notes, and the notes picker`.

### Task 11: Running the small Claude

**Files:**
- Create: `internal/builtin/notes/record/run.go`, `schedule.go`
- Test: `internal/builtin/notes/record/run_test.go`, `schedule_test.go`, `testdata/fakeclaude.sh`

**Interfaces:**
- Consumes: Task 8.
- Produces:
  - `type Kind int` (`KindDossier`, `KindAsk`); `type Job struct{ Kind Kind; Tab, NotePath, Transcript, Cwd, Model, Claude string }`.
  - `func Run(ctx context.Context, j Job) (any, error)`: `ReadTurn`, `Redact` everything, stdin `"Current dossier:\n" + (<.claude.md> or "(empty)") + "\n\nLatest turn:\n" + turn` (`"Current card:\n"` for an Ask), argv exactly the spec's (`-p "Update the dossier from the turn below."` or `"Update the answer card from the turn below."`), cwd `j.Cwd`, env with `INOUT_TAB_ID`, `INOUT_SOCKET`, `FLOATTERM_TAB_ID` set empty, limit `Timeout` (a var, 2 minutes). Parses `structured_output`, else `result` with a ``` fence stripped; non-zero exit, `is_error` or a non-string `result` is an error. Returns `*Dossier` or `*AskCard`, normalised.
  - `func Write(notePath string, v any) error`: `.claude.json` (the data plus `\n`) and `.claude.md` (`Text()`), each through `.<name>.<pid>.tmp` and a rename.
  - `type Scheduler struct` with `func NewScheduler(settle time.Duration, run func(Job) error) *Scheduler`, `func (s *Scheduler) Stop(j Job)` (after `settle`, one run per tab at a time, a Stop during a run gives exactly one more on the latest job), `func (s *Scheduler) Forget(tab string)`, and a `MayWrite func(Job) bool` check before `Write` (tab still open, same note).

- [ ] **Step 1: Failing tests** with `fakeclaude.sh` (prints a canned JSON reply chosen by an env var; records its argv, stdin and env to a file): `TestRunArgvAndStdin` (exact argv, stdin has redacted text, env blanks), `TestRunStructuredOutput`, `TestRunFallsBackToResult`, `TestRunErrors` (exit 1; `is_error`; junk), `TestRunTimeout` (fake sleeps; `Timeout` set to 200 ms; error, and no files written), `TestWriteAtomic`, `TestSchedulerSettles`, `TestSchedulerOneMoreRun` (three Stops during a run → exactly one more run), `TestSchedulerNoWriteAfterClose`, `TestSchedulerNoWriteAfterNoteMoved`.
- [ ] **Step 2–4:** run, implement, run.
- [ ] **Step 5: Commit** `feat(notes): the small Claude's run and its schedule`.

### Task 12: Claude's record in the plugin: runs, labels, the flag, refresh

**Files:**
- Modify: `internal/builtin/notes/serve.go`
- Test: `internal/builtin/notes/serve_test.go`, `internal/server/notes_e2e_test.go`

**Interfaces:**
- Consumes: Tasks 7, 10, 11.
- Produces: on `claude/stop` without `float`, for a tab with a Claude and a transcript, when the `record` setting is on: `tab/notes` (gives it a note), then the scheduler with `KindDossier` (or `KindAsk` for an Ask, Task 14), model from settings, `claude` from the `claude` setting. After a write: `tab/decorate tab.label` with `done` (style `done`), `review` (`accent`), `blocked` (`needs-you`), `parked` (`muted`), cleared for `none`; the purple flag (`tab/flag`) with `for_you` (cleaned, 200 characters) when it isn't empty, the tab's `look` is empty, and it differs from the last `for_you` flagged for the tab; picker rows and badges refreshed. `notes.refresh` runs one now (strip "Refreshing Claude's record…", cleared when done). On start: labels put back from each open tab's `.claude.json`. A failed run is logged (`log`), nothing else.

- [ ] **Step 1: Failing tests.** `TestStopRunsRecord`, `TestStopFromFloatIgnored`, `TestRecordOffSkips`, `TestLabelFromMark` (each mark to its text and style), `TestFlagWhenForYou`, `TestNoFlagWhenAlreadyFlagged`, `TestNoFlagSameLineTwice`, `TestLabelsBackAfterRestart`, `TestFailedRunShowsNothing`; e2e `TestNotesE2ERecordAfterStop` (fake claude; a `claude/stop` hook for a tab writes `.claude.json` beside its note and the window sees the label).
- [ ] **Step 2–4:** run, implement, run.
- [ ] **Step 5: Commit** `feat(notes): Claude's record after each turn, with the tab's label and the flag`.

### Task 13: The ✳ Claude tab

**Files:**
- Create: `internal/builtin/notes/view/view.go`, `dossier.go`, `card.go`, `workstreams.go`
- Modify: `internal/builtin/notes/notes.go` (`Programs["record"]`)
- Test: `internal/builtin/notes/view/view_test.go`, `testdata/*.golden`

**Interfaces:**
- Consumes: Task 8's types; theme from `INOUT_COLOUR_*` (as panels get them); `keys.NewNav` for moves (vim on from the `vim` setting).
- Produces: `func Run(env func(string) string) int` (the `record` program). It finds the note through `notes-path` on `INOUT_SOCKET`, reads `.claude.json` (or shows the `.claude.md` as plain text, or "Claude's record appears after its next turn"), checks every 1.5 s for a change, and draws as the spec says: ticket key badge (`^[A-Z][A-Z0-9]*-[0-9]+`) and title; "part of <parent>"; state and now with a progress bar in eighths, `NN%` and `done/total` (red with a blocked task, needs-you colour while it needs you, accent with a task in progress, done colour otherwise); hashtags; Links, Workstreams, Plan (more than 6 tasks: done ones fold into `✓ N done`), Decisions and Details (folded unless opened; fold state in `.claude.folds.json`, `{}` when none open). Keys: `j`/`k` and every `keys.Nav` move scroll; Tab/Shift+Tab move between targets; Enter opens a link (http/https only, `open` on macOS, `xdg-open` on Linux, through a swappable `openURL`) or goes to a workstream's tab (the `goto` socket call); `d` and `t` fold; `y` copies the record's text (OSC 52 and the clipboard package). A footer like InOut's (`tab move   enter open   d decisions   t details   y copy`), showing the URL when a link is selected. Workstreams: tabs whose `parent` is this tab (socket `list`), each with its state glyph (`●`, `◌`, `✓`, `✳ new`), name, now or needs-you text and a 6-cell bar from its own record, and an overall bar ("N of M with a plan"). For an Ask it draws the card (question, answer, follow-ups as targets, "closes in 2h 10m" or "kept") and Enter on a follow-up sends `{"tab":…, "text":…}` to the main process's socket `<data>/ask.sock`.

- [ ] **Step 1: Failing tests** as golden files at 80 columns: `TestDossierView` (a full record), `TestDossierFoldsManyTasks`, `TestDossierEmpty`, `TestWorkstreams`, `TestAskCard`; key tests: `TestTabCyclesTargets`, `TestEnterOpensLink` (`openURL` recorder; `javascript:` refused), `TestFoldSaved`, `TestFollowUpSent` (fake socket).
- [ ] **Step 2–4:** run, implement, run (`go test ./internal/builtin/notes/view/ -update` only to write goldens the first time, then check them by eye against the spec).
- [ ] **Step 5: Commit** `feat(notes): the Claude tab, drawing the record in InOut's colours`.

### Task 14: Asks

**Files:**
- Create: `internal/builtin/notes/asks/store.go`, `prompt.go`, `closing.go`
- Modify: `internal/builtin/notes/serve.go`
- Test: `internal/builtin/notes/asks/*_test.go`, `internal/builtin/notes/serve_test.go`, `internal/server/notes_e2e_test.go`

**Interfaces:**
- Produces:
  - `type Ask struct{ Tab, Session, Question, Cwd string; AskedAt, AnsweredAt, RepliedAt, SeenAt int64; Kept, Open bool }` (unix seconds); `type Store struct` with `func Open(path string) (*Store, error)` (`<data>/asks.json`, written through a temp file and rename), `Add`, `Update(tab string, f func(*Ask))`, `ByTab`, `Open()`/`Earlier()` lists, at most 500 kept (newest).
  - `func Import(st *Store, floatterm string) error`: once (marked by `imported` in the store): each `{session_id, title, cwd, asked_at}` becomes an earlier Ask. Missing or bad file: nothing, no error.
  - `func Prompt(question string, from *Tab, tabs []Tab, projectsDir, decisionsDir string) string`: the floatterm's `prompt_for` text with "A's floating terminal in nvim" → "InOut, A's terminal app", the tab list as InOut tabs (`<number> | id: <id> | name: … | folder: … | title: … | summary: … | transcript: …`, Asks shown as `A1`, `A2`), the offer-tab paragraph removed, and the go-to paragraph using InOut's `goto_tab` tool with the tab's id.
  - `func TimeLeft(a Ask, done bool, hours int, now time.Time) (time.Duration, bool)`; `func FormatLeft(time.Duration) string` (`under a minute`, `45m`, `1h 10m`, rounding up).
  - serve: `notes.ask` → `input/show` "Ask a question" → `tab/open` (kind `claude`, `cwd` the tab's folder, `name` the first 30 characters of the question, `prompt` the question, `claude.appendSystemPrompt` from `Prompt`, `addDirs` `~/.claude/projects` and `~/.claude/decisions` when it exists, `group` "Asks") → `tab/update position 1` → `tab/goto`; stored. `claude/stop` on an Ask: `RepliedAt`, `AnsweredAt` now, `KindAsk` run. The strip on an Ask shows its card's answer. `tab.badge` `●` (accent) while `RepliedAt > SeenAt`; `window/focus` onto it sets `SeenAt`. A 30 s ticker closes Asks whose time is up (`tab/close`), never the tab a window is on, one working or needing you, or kept. `notes.keep` (`bar p`, `when = "tab.mine"`) toggles `Kept` (letting go restarts the clock). The Asks list (`notes.asks`) rows: open Asks (text the question, detail the answer, `●` first when unread, "closes in …" or "kept"), then earlier ones (`when` = asked at); Enter → `tab/goto` an open one, or reopen an earlier one (`tab/open` kind `claude`, `resume` its session, group "Asks", position 1, `tab/goto`, stored as open again); `p` keep, `x` close an open one. Follow-ups from the card's socket: `tab/send` with `enter: true`, only when the Ask's state is `done`, else strip "Claude hasn't finished answering this Ask yet".

- [ ] **Step 1: Failing tests.** `TestStoreRoundTrip`, `TestStoreKeeps500`, `TestImportOnce` (from a temp copy; second call adds nothing; the source file's bytes unchanged), `TestImportMissingFile`, `TestPromptListsTabs`, `TestTimeLeft` (kept, not done, exactly at the limit), `TestFormatLeft`; serve: `TestAskOpensClaudeTab` (exact `tab/open` params), `TestAskUnreadBadge`, `TestAskClosesAfterHours`, `TestAskNotClosedWhileShown`, `TestKeepToggles`, `TestAsksListRows`, `TestReopenEarlierAsk`, `TestFollowUpOnlyWhenDone`, `TestAsksSurviveRestart` (store on disk; a new plugin process keeps the clocks); e2e `TestNotesE2EAsk` (fake claude; the input answer opens a Claude tab first in the bar in group Asks).
- [ ] **Step 2–4:** run, implement, run.
- [ ] **Step 5: Commit** `feat(notes): Asks, with their answer cards, follow-ups and closing`.

### Task 15: Docs

**Files:**
- Modify: `docs/plugins.md` (Built-in plugins: notes ships; remove "None ships yet"), `docs/roadmap.md` (stage 4 marked done with the date and what's not here), `README.md` (notes, Claude's record and Asks, with their keys)
- Test: the README golden test in `internal/app` if it checks help's length (`TestHelp*`), `go test ./...`

- [ ] **Step 1:** Write the docs in A's voice (see the spec's register: plain, direct, UK English, no em-dashes).
- [ ] **Step 2: Run** `make build test lint`. Expected: PASS.
- [ ] **Step 3: Commit** `docs: notes and Asks in the README, roadmap and plugin docs`.
