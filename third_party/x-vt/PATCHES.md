# Local patches to github.com/charmbracelet/x/vt

This is a copy of `github.com/charmbracelet/x/vt` at
`v0.1.2-0.20261201154430-9873cb51a918` (the newest commit on main when it was
copied, 3 December 2026), used through a `replace` in InOut's go.mod. It
differs from upstream in the places below.

## Wide characters wrap whole at the end of a row

File: `utf8.go`, `handleGrapheme`, straight after the pending-wrap block.

```go
// InOut patch: a wide character that doesn't fit in what is left of the
// row wraps whole to the next row, as xterm does, instead of being
// replaced by blanks at the row's end. See PATCHES.md.
if awm && width > 1 && x > 0 && x+width > e.scr.Width() {
	e.index()
	_, y = e.scr.CursorPosition()
	x = 0
}
```

Why: upstream writes a two-cell character at the last column anyway.
`uv.Line.Set` sees it doesn't fit and writes a blank instead, so the
character is lost. Printing 39 `x` then `😀` in 40 columns gave a row of
39 `x` and no emoji anywhere. With the patch, the last column is left as it
was and the emoji starts the next row, which is what xterm and most
terminals do. Autowrap off keeps upstream's behaviour, and so does a
character wider than the whole screen (`x > 0` stops it wrapping forever).
The wrap uses the screen's width, not left and right margins set with
DECSLRM, the same as upstream's own pending wrap does.

Covered by `TestWideCharacterWrapsWhole` in `internal/term`. Upstream's own
tests still pass with the patch (`go test ./...` in this directory).

Drop this copy and the `replace` once upstream wraps wide characters itself:
run that test against the new upstream version first.

## The scrollback counts the lines it drops

File: `scrollback.go`: a `dropped` field, `Dropped()`, and the three places
lines leave the buffer (the ring overwriting its oldest line, `SetMaxLines`
and `Clear`) adding to it.

Why: the app asks for history rows by index. Once the buffer is full, every
new line moves every index down by one, so an index the app held a moment
ago now names a different line. `Dropped() + index` is a line's number from
the first line ever pushed, which stays the same, so the server can hand
out line numbers that don't shift.

Covered by `TestScrollbackDropped` in this directory.

## A UTF-8 character inside a title doesn't end it

Files: `strutf8.go` (new), and in `emulator.go` the `str` field, `Write`
calling `e.advance` instead of `e.parser.Advance`, and the OSC and DCS
handlers calling `restoreNines` first.

Why: the parser in `github.com/charmbracelet/x/ansi` treats a 0x9C byte in
an OSC or DCS string as ST (the 8-bit string terminator), even when it is
the middle byte of a UTF-8 character. Claude Code sets its title to things
like "✳ Greeting reply", and "✳" is E2 9C B3, so the title ended after E2
and " Greeting reply" was printed on the screen at the cursor, which sits
in Claude Code's prompt. Claude Code doesn't know that text is there and
draws a space by moving the cursor past it, so typing over it left a
letter of the title wherever a space was typed ("okay,EI've gotait").

The patch follows UTF-8 characters while the parser is in an OSC or DCS
string, gives the parser a 0x9C that is inside one as 0x9D (which it keeps
in the string), and puts 0x9C back in the string before it is handled. A
0x9C that isn't inside a character still ends the string. SOS, PM and APC
strings are left alone: the parser doesn't take UTF-8 in them at all.

Covered by `TestStringKeepsUTF8WithByte9C` in this directory.

Drop this patch once the parser stops ending strings on a 0x9C inside a
UTF-8 character: run that test against the new upstream version first.

## The scrollback packs its lines

Files: `packed.go` (new), and in `scrollback.go` the `lines` field, `Push`,
`SetMaxLines`, `Line`, `Lines`, `CellAt`, and the new `AppendLine`.

Why: a `uv.Cell` is 112 bytes, so a line of 100 columns took 12 KB and one
tab's 11,000 lines up to 130 MB. InOut's server holds every tab's history,
and was using 2.8 GB. A packed line keeps each cell's text and width in a
few bytes, and the style and link once for each run of cells that share
them: 155 to 310 bytes for the same line. A line whose style changes every
few cells (a picture in half blocks) keeps its colours directly, at 16 bytes
a run: sharing a style used once took more than the cell had.

Lines read back are copies now, not the buffer's own memory. A caller
reading many uses `AppendLine` with one line it reuses.

Covered by `scrollback_packed_test.go`, and by the existing scrollback and
fast path tests, in this directory.

## The buffer for string sequences grows as it's needed

Files: `strbuffer.go` (new), and in `emulator.go` the `strRoom` field,
`NewEmulator` calling `newParser` and `Write` calling `dropStrRoom`, and in
`strutf8.go` `advance` calling `growStrRoom`.

Why: upstream gives every emulator a 4 MB buffer for what an OSC, DCS, SOS,
PM or APC sequence holds, and InOut's server has an emulator for each tab.
Most of it is never touched, so it takes little real memory itself, but Go
counts it as in use and lets the heap reach twice that before it collects.
90 tabs with full histories peaked at 1,182 MB while working and about 890 MB
without it. The buffer now starts at 1 KB and doubles as a string fills it.

The limit is the same: a string is read whole up to 4 MB, and a longer one is
handled with its first 4 MB. After one over 64 KB the buffer goes back to 1 KB.

Covered by `strbuffer_test.go` in this directory. Its test of the limit also
passes on upstream's fixed buffer.

## Text can wrap before the screen's edge

Files: `wrap.go` (new), and in `emulator.go` the `wrap` field, and in
`utf8.go` `printASCIICells` and `handleGrapheme` asking `wrapWidth` instead of
the screen for where a row ends, and in `csi_cursor.go` `nextTab`,
`moveCursor`, `setCursor` and `setCursorPosition` calling `stopAtWrap`.

Why: InOut rebuilds a tab's screen after a restart by writing the program's
output again. A shell that drew its prompt while its window was narrow goes up
as many rows as it took there to draw it again. Written at today's width it
took fewer, so that went up over the last of the output. Resizing the screen
to each width in turn would put that right, but a resize cuts the ends of
lines and the lowest rows, which the restart otherwise brings back. So the
screen keeps its size, and only where text wraps and the cursor stops changes.

Covered by `wrap_test.go` in this directory, and by `widths_test.go` in
`internal/term`.

## A shorter screen keeps its newest rows

Files: `shorter.go` (new), and `Resize` in `emulator.go` calling `makeRoom`.

Why: upstream cuts the rows past the new height, wherever the cursor is. With
`seq 300` in 40 rows, a pane made 18 rows ended at 279, with the prompt after
it, and 280 to 300 were nowhere, not even in the history. Now the top rows go
into the scrollback until the last used one fits, and the cursor moves up with
its row, as other terminals do. Making the screen taller again leaves the new
rows blank rather than bringing any back from the scrollback.

The alternate screen is cut as before: a full-screen program draws all of it
again. The main screen under it keeps its rows.

Covered by `shorter_test.go` in this directory.

## A narrower screen keeps the ends of its rows

Files: `narrower.go` (new), `Resize` in `emulator.go` calling `resizeKeeping`
for the main screen, and in `screen.go` the `cut` field and what moves or
forgets it: `Reset`, `SetCell`, `markUsed`, `Resize`, `ClearWithScrollback`,
`FillArea`, `insertLines`, `deleteLines`, `rotateLines` and `blankLine`.

Why: upstream cuts each row at the new width for good, so a pane split in two
and made wide again had lost the end of every long line on it. Now what's cut
is kept beside its row, moves with it and goes into the scrollback with it, and
a wider screen shows it again.

A row's is forgotten as soon as anything is written on the row or any of it is
cleared: a program that draws again in place would otherwise get the end of its
old text back after its new. The alternate screen keeps none. Long lines aren't
wrapped again at the new width, as some terminals do.

`RestoreCursor` puts the cursor on the screen when the one saved was on a
taller or wider one. Below the screen, it had a resize move rows into the
scrollback, and the first character written was lost.

The scrollback now notes for each line whether it filled its screen
(`Scrollback.Full`). A line longer than today's screen used to look like one
that ran on into the next, and copying joined the two.

Covered by `narrower_test.go` in this directory.

## A wide character over half of another leaves no stray half

`Screen.SetCell` blanks a wide character when the second half of a new one lands
on its first half, keeping its background. The buffer does this only for the
cell the new one starts at, so the old one's second half was left with no
character, and the rest of the row was drawn a column too far left.

A narrower screen can cut one in half too, and its second half is kept beside
the row. `forget` in `narrower.go` blanks the first half when it drops that, as
it still counted as two columns and took the character beside it with it.

Covered by `wide_test.go` in this directory.

## Only the screen on show has its cells

Files: `hidden.go` (new), and what calls it: `NewEmulator` and `Resize` in
`emulator.go`, `setAltScreenMode` in `csi_mode.go` and `fullReset` in `esc.go`.
`screen.go` has the `hidden` field. To take it out, delete `hidden.go` and
`hidden_test.go`, and put those four back to calling `NewScreen`, `Resize` and
`Reset` for both screens.

Why: upstream keeps the main and the alternate screen in full, about 1.35 MB
each at 200x60. With 90 tabs open, the hidden ones were 136 MB of the 336 MB
InOut's server had in use. Now there is one lot of cells, which goes to the
other screen on a switch. The main screen's rows are packed as the
scrollback's are while the alternate one is on show. Nothing is kept of a
hidden alternate screen, as it's always cleared before it's shown.

A switch there and back takes about 0.09 ms at 200x60, where it took 0.03.
Resizing under a full-screen program takes 0.4 ms, where it took 0.09, as the
main screen is unpacked for it. Writing takes as long as before.

Covered by `hidden_test.go` in this directory.

## A tab stop past the edge is left out

Files: `cc.go`, `horizontalTabSet`, and the handler for `CSI g` in
`handlers.go`.

Why: when the alternate screen is made narrower, the main one's cursor stays
where it was, which can be past the new edge. Setting a tab stop there (`ESC
H`) or clearing one (`CSI g`) after `CSI ? 1047 l` stopped the whole program with an index out of range.

Covered by `TestTabStopPastTheEdge` in `hidden_test.go`.

## What a key would send can be asked

File: `key.go`, `KeySequence` (new).

Why: InOut has to know whether a key enters a shell's line, which depends on
the modes the shell has set, before it sends it.

Covered by `TestWhichKeysEnterALine` in `internal/term`.
