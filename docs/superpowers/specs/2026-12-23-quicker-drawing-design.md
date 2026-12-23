# Quicker drawing

This document outlines how a drawing of the window stops costing more with every tab. It follows perf-window, which spaced drawings out and works out who is waiting once per drawing.

## What a drawing does today

Counted with 10, 50 and 100 tabs over ten projects (allocations, which don't depend on how busy the Mac is):

| | 10 tabs | 50 | 100 |
|---|---|---|---|
| One drawing | 10,261 | 12,261 | 14,170 |
| Working out what the pointer is on | 2,545 | 2,687 | 2,827 |

About two thirds is columns 1 and 2, which a session printing doesn't change. Column 2's rows are built several times a drawing, each cleaning every tab's name with a regular expression. A quarter is one replacer made again for every row drawn (`onBackground`). A quarter is turning the canvas back into text, all 60 rows of it, when one has changed.

## Approaches

1. **Keep what's drawn, at two levels (my pick).** The canvas redraws only the window rows whose text differs. The columns' text is kept while only screens, spinner turns and pointer moves have come.
2. Give every block a list of what it's drawn from and compare that. More drawings could be saved, but each new field somebody forgets to list is stale text on screen.
3. Leave the drawing alone and draw less often. It's already 30 a second, and less would show.

## The parts

**The canvas (`canvas.go`).** Every window row is a list of pieces: which layer's row, where, how wide. A row whose pieces are what they were last time keeps its cells and its text. Nothing has to say what changed, so nothing can be forgotten. A style left open at the end of a layer's row goes on into its next one, as before.

**What one look keeps (`answers.go`).** Column 2's rows, column 1's, Everything's and where each block goes are worked out once per drawing or pointer move, as who is waiting already is.

**The kept columns (`kept.go`).** A drawing uses the last one's columns and top bar, and what one look worked out, when all of these hold:

- every message since was one of three: rows of a tab's screen, a turn of the spinner, or the pointer moving with nothing held;
- the clock is in the same second, as ages count in seconds (the same millisecond while a notification is stamped later than now, as it can go from unread to read part way through a second);
- the window's own state that those messages could still move (focus, float, mode, size, project and so on) is the same, compared as one value.

Any other message, including a kind added later, draws the columns afresh. No column slides or is dragged over while kept. The spinner's mark goes in last, so a turn of it redraws only the rows that have it.

It's on in the real program (`NewPaced`), as drawing less often is. A bare Model in a test draws afresh each time.

**Cleaned text (`text.go`).** Text with nothing to clean is given back as it is, with no copy. That's nearly all of it, and needs no store of strings already seen, so no limit on one either.

## How we know it's right

- The canvas gives what lipgloss's gives, over thousands of random stacks of layers. Three cases differ and are left: more than 12 layers of mixed heights, where lipgloss's order for equal ones isn't fixed and ours is; a row that starts with a combining mark; and 8-bit or APC escape codes.
- Two windows get the same long run of random messages, one keeping and one drawing afresh with nothing remembered even within a drawing. Every drawing has to be the same, byte for byte.
- Counts: column 2's rows built once a drawing, none for a screen or a spinner turn, and allocations the same at 10 and 100 tabs.

## Not in scope

Bubble Tea takes the whole window's text apart again after each drawing (`cursedRenderer.flush`). That is outside this package. If the target isn't met, this is the first place to look.
