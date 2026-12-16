# 5U plan: decisions and notifications in the global float

> For agentic workers: use superpowers:subagent-driven-development, with superpowers:test-driven-development in each task.

**Goal:** A reads and answers decisions and notifications as tabs in the global float, from the keyboard, and esc gets them out.

**Spec:** `docs/superpowers/specs/2026-12-15-rd-5U-global-tabs-design.md`. Read it before any task.

**Repos:** P = `/Users/aaronmachin/inout-term-plugin-agent-decisions-rd-global-tab` (branch `rd-global-tab`). I = `/Users/aaronmachin/inout-rd-globaltabs` (branch `rd-globaltabs`).

**Order:** P1 to P4 now, in order. I1 to I4 once 4Q is merged into `redesign` and `redesign` into this branch. I3 doesn't depend on I1 and I2 and can run beside them. E1 last.

**Every task:** failing test first, then code, then the package's tests, then one commit in the repo's style. No em-dashes. Never run against A's InOut or `~/.claude`.

## P1 The tab's owner is the last focused window's session (plugin)

Files: `panelsock.go`, `panes.go`, `pane/snapshot.go`, tests beside them.

- `Hello.Mode` takes `"tab"` and `"tab-board"`, keyed `overlay:tab` and `overlay:board:tab`, so `isOverlay` and `isBoard` hold.
- `Focus(window, tab)` also sets `h.windows` of both keys to tab. A connection that comes later starts from `h.windows[h.focused]`.
- `pane.Overlay` gains `Here string` (`json:"here,omitempty"`): the owner's tab id, set for the two tab keys only.
- Tests: owner follows Focus for a window and not for a popover's key; a late connection gets the current one; unknown owner gives `Here` empty and today's order; a send's hold is owned by the session A is on.

## P2 The answering view as a tab (plugin)

Files: `pane/overlay.go`, `panel_keys.go`, `panel.go`, `board.go`, `client.go`, new `pane/hints.go`, tests.

- `NewOverlay` takes no owner. Width is the tab's; an open decision's text stays at 100 columns or under.
- Out: `dismissing`, `dismissSeq`, `dismissCheck`, `dismissNow`, quitting on ctrl+c, the footers and the keys in the big picture's title.
- `esc`: in a box, `fieldCancel`'s path (box closes, draft kept; the reason box closes with its answer still not sent). Otherwise mark the drawn sessions looked at and call `esc-unused`.
- `callInOut(cfg, op, args)` in `client.go`, which `goto`, `esc-unused` and `tab-hints` share.
- `goto`, `p` and enter on a call no longer hide anything themselves: InOut closes the float when it goes to a tab or opens the panel. (Checked in E1.)
- Parked decisions: `parked map[string]parkedPanel` by folder/id, holding the view, its state, drafts and boxes. `b`, opening another and changing session park one that has any text or images. Sending, not needed, and the decision going drop it. Enter restores it. The list's row says `draft` before its marker.
- Coming into view: `FocusMsg` sets `fresh`. `place()` compares `snap.Overlay.Here` with `m.here`: the same leaves all as it was; another parks the open decision and puts the ring on that session's first row, else the first. It runs on `FocusMsg` and on a `Snapshot` while `fresh`. A key or click clears `fresh`.
- `Hints() []Hint{Key, Label, Press}`, at most 8, labels at most 20 characters, for list, decision, each box.
- Tests: each bullet, plus draft kept through blur, focus and a snapshot; late `Here` after a key doesn't move the ring.

## P3 Three views in one program, with the mouse (plugin)

Files: new `pane/tab.go`, `pane/tab_test.go`, `dashmodel.go`, `dashload.go`, `main.go`; `overlay`, `board` and `dashboard` subcommands go.

- `TabModel{view, waiting, board OverlayModel, dash DashModel}`. Two connections, each message wrapped `viewMsg{view, msg}`; a sub-model's commands are wrapped the same way, `tea.BatchMsg` included.
- First line: `Waiting N   Big picture   Dashboard`, the current one bold. `g` next (not in a box or an open decision). The session changing goes to Waiting.
- Sub-models get the height less one. Focus and blur go to the view showing. The other overlay view hears blur when left and focus when reached.
- The dashboard scans when first shown, then every 2s while it shows and the tab is in view. Its title's "Decisions" becomes "Work", its footer goes, `q` goes, and esc in a record goes back to the list's esc rule: `esc-unused`.
- Mouse: `MouseModeCellMotion`. Click: a name in the first line; a list row opens it; an option picks it; a dashboard row selects it, and a second click on the selected decision opens its record. Wheel: three rows of an open decision or record, one row of a list.
- Hints sent with `tab-hints` when they change and when the tab comes into view. If the call is refused, the hints draw as the last row.
- Tests: routing, `g` round, clicks and wheel at 137x40 and 84x23, lines never wider or more than the size.

## P4 Manifest and docs (plugin)

- The `kind = "tab"` space from the spec; commands `decisions.overlay` ("Decisions: answer"), `decisions.pane`, `decisions.every`; `ctrl+shift+d` and `prefix D` both run `decisions.overlay`, both `group = "Global"`.
- `openBoard`, `openDashboard`, `dismiss` and their `space/*` calls go from serve, with their tests.
- `manifest_test.go`, README.
- Check: `go test ./...`, `go vet ./...`, `gofmt -l .`.

## P5 What the review found (plugin)

1. The tab goes by `space/shown`, not `window/focus`: owner and window from it, a new mark in the snapshot for each showing, placed once per mark. `p` opens the panel's view in that window.
2. Any key or click stops placing, with or without a snapshot yet.
3. A condition kept after esc shows under its option and is sent with it, and only with the option it was typed for.
4. A failed store read sends no snapshot.
5. A click on the tab's own hint row does nothing.
6. A draft stays while its decision is being held, so `u` brings it back.
7. A question for a closed session is refused before the box is cleared.
8. "Waiting N" is the number on the ◆ row.

## I1 The manifest and the server's tab (InOut, needs 4Q)

Files: `internal/plugin/manifest.go`, `internal/store/store.go`, `internal/protocol/protocol.go`, `internal/server/{spaces,client,plugins,calls,restore,tabs,harnesscalls}.go`.

```diff
 type Space struct {
+	Scope string `toml:"scope"` // "global" or "project", for kind "tab"
 }
 type PluginSpace struct {
+	Scope  string `json:"scope,omitempty"`
+	Plugin string `json:"plugin,omitempty"`
 }
+TypeSpaceTab = "space-tab" // window to server: ID, Space, Project. Answer: the same with Tab
```

- `space/shown {space, window, tab}` to the space's own plugin, needing `tabs.read`, each time a window comes to show a tab space, and for those showing as the plugin starts. `tab` is the session under the float.
- `InBar()` and `InFloat()` know a record with `Space` and no `FloatOf`.
- `OpenSpaceTab(project, pluginID, dir, sp, env)`: asks one at a time, finds the one there, refuses an archived project.
- `closeStraySpaces` compares the kind as well.
- `whoami`, `goto`, `tab-hints` and `esc-unused` work from it. Go through every `FloatOf`/`FloatShell` test in `internal/server` (the plan's research lists them) and decide each.
- Tests: one per space and project; survives a server restart; comes back after a reboot; stray rules both ways; not in `list_tabs`, `tab/opened` or column 2; `window/focus` reports the session underneath; closes with its project.

## I2 A plugin's tab in the window (InOut, needs I1)

Files: `internal/app/{floatscope,floatscopeview,spacefloat,openspace,plugins,recordfloat}.go`.

- `permanentTabs[scope]` becomes `m.scopeTabs(scope)`: the table, then each plugin space of that scope. `tabs`, `named` and `page` take the model.
- `toggleSpace`, `openSpaceFromServer` and `RunCommandOver` go to `ToggleScope` or `OpenScope` for a tab space. `spaceFromServer` never opens one.
- The answer and the refusal of `space-tab` reach `scopeArrived` and `scopeRefused`. Its program ending closes the float with a notice. The plugin going while it's open does too.
- The row's count and purple mark. The bottom bar's hints from the tab's `Hints`.
- `TypeEscUnused` closes the float (4Q's, checked here).
- Tests: each way to open; key closes; stepping and numbers with and without a plugin; old popover manifest unchanged; project scope.

## I3 Notifications as a page (InOut, needs 4Q)

Files: `internal/app/{notifications,notelist,noteread}.go`, callers in `keypress.go`, `everything.go`, `toast.go`, `model.go`, `server.go`, `nohints_test.go`.

- `notesPage` implements `FloatPage`. State on the model: the selected entry, the scroll, `shown`.
- `noteKey(r)` names a row by kind, tab, project and time, and a NEEDS YOU row by its tab, so the selection follows it.
- Prefix `N` and the bell row: `ToggleScope(GlobalFloat, "notifications")`.
- Out: `notesOverlay`, its `Rect`, the edge drawing, `notesWheel`.
- Tests: move past headings, ends, paging; new entry above keeps the selection; selected one going selects its neighbour; enter and click go; closed session stays; esc closes and gives the keys back; reads marked only while in view; goldens at 200x50 and 100x30, with rows, empty, and scrolled.

## I4 Words (InOut)

`docs/plugins.md` (kind, scope, env, what closes it, esc, hints), README (notifications, decisions, prefix table: `D` to Global), help, `docs/design-guidelines.md` unchanged.

## E1 Real runs

With the runner, key `5U`, at 200x50 and 100x30, with the new plugin, the one A has today (built from its `main` into the throwaway's plugin folder) and none. Each opened each way, moved in, a row acted on, esc out. Then ten minutes with the keyboard only and then the mouse only. Captures and `evidence/5U/README.md`. A fresh reviewer reads the whole diff against this plan and the guidelines' checklist. `make test`, `make lint`.
