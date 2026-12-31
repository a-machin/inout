# Words that don't show

This outlines what InOut does with characters that a screen doesn't show and an agent still reads. Without it, a post or a plugin's answer could tell a session something the user never sees.

The rule itself is `internal/unseen`. The README has the short version, under "Words that don't show".

## Two principles

- **The user's own words are never changed.** Not what they type or paste, their posts, their cards until someone edits them, a line from their notes, a question they type in a plugin's box, a standing project's prompt, or `inout tab new --claude` in their own shell.
- **A path, a command or a plugin's data is never altered quietly.** Where something hidden is in one, InOut refuses it, or leaves it as it is and says so beside it.

What's stored is never changed either. Text is cleaned on its way out.

## What happens where

| What | With something hidden in it |
|---|---|
| Others' words on the screen, or given to a session: posts, cards, waits, prompts, hooks | Taken out, with a note of how many characters |
| Text a session sends to another tab | Refused. To a plain shell, keys such as ctrl+c still go |
| A prompt or a plugin's message that starts with `/` or `!` | Refused |
| A command a session or a plugin opens a tab with | Refused, and so is any key or terminal code in one, even a colour |
| A role, or a standing project's prompt, that an agent writes | Refused |
| A path field in an answer from InOut's own tools | Left as it is, with a warning beside the answer |
| The names or allowed values a plugin's tool takes | The tool is listed as turned off |
| Words inside a terminal code | Taken out and counted. A code with no words in it, for a colour or the cursor, goes without a note |
| Spaces of an unusual width | Made plain, and counted. No-break and full-width ones stay when they start a line, follow one of the same kind or stand alone, as in a tree of folders or a Chinese paragraph |

A refusal names the first thing to take out and where it is, as whoever wrote it can't see it either.

JSON is cleaned one string at a time, as what the string says and not how it's written, so it stays valid.

## Where the principles give way

1. **Terminal codes and control characters still come out of the user's own posts, cards and note lines when InOut types them into a session.** One could press a key there, such as Enter. Nothing else in them changes.
2. **A plugin's answer, and a path in the middle of a prompt's prose, are cleaned, with a note.** InOut can't tell which part is a path or data there, and leaving it would let hidden words reach the session.

InOut's main agent agreed to both on 31 December 2026.

## What it doesn't stop

- Characters that a language or an emoji needs are kept, so they leave a little room for a signal. The rule limits how many there can be, and doesn't bring it to none.
- The marks that set the direction of Hebrew and Arabic are taken out, with the note, though some people do write with them.
- Some text that's only for the screen, such as a plugin's badge or a program's title, loses its terminal codes on the server before anything counts them, so there's no note.
- A terminal code sent to a shell in two halves, one message each, looks like keys in both.
- The one-line summary of a post in a list has words in a terminal code taken out with no note. Reading the post itself gives it.
- InOut knows what the user typed in a plugin's box from `input/show`. It can't know what they typed on a page the plugin draws itself, so that's cleaned like the plugin's other words.
- The form for a set of goes takes characters that don't show out of the name, the job and the ways without a word, the user's own too. It did before this.
- An agent that writes in the forum's or the board's file by hand could give the user's name as the author.
- A card the user added and someone has edited since counts as anyone's, as the board doesn't keep who edited it.
