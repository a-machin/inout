# A project as a plain folder

`inout project export` writes a project to a folder that can be read without InOut. Making a project from one is separate work, with a design of its own.

## What's in it

The pages (`brief.md`, `forum.md`, `board.md`, `decisions.md`, `sessions/`) are for people. `data/` is the same again as JSON, for programs, so nothing has to be worked out from the pages. `data/project.json` starts `{"inoutProject": 1}`, and that number goes up when a program written for the last shape would get a folder wrong.

`internal/projectfolder` has all of it: `Gather` puts a project together in memory, and `Write` writes it beside where it's going and renames it, so there's never part of one.

## Passwords

Every text goes through `setupfile.WithoutSecrets` as it's gathered, and then every string in the whole project does once more, whatever field it's in, so a new field can't be missed. It's `record.Redact`, what `inout config save` looks for in options and variables, and each list or object given to a name that saving a setup would refuse. `Redact` is for reading what sessions said, so it leaves `credentials: swordfish`: nothing there but the name says it's a password. Here what's given to credentials, a passphrase or a private key goes whatever it is, to the end of its line. A test compares the two over many names and shapes. The output says where each was, never what it was, as an agent may be reading. It can miss one, and it says so.

A post that corrects another can quote only the password, without the words that gave it away. So the quote is kept only when it's in the other post as that's written out.

It takes ordinary words out too: 97 different lines in 42,422 over four real projects, about 1 in 440, nearly all of them writing about tokens. That was with the check as it was then. It has since got wider in `record.Redact` and hasn't been counted again. A line that `secretArg` would refuse and `Redact` leaves, as with `key=value`, goes whole. Loosening it would weaken it for everything else that uses it.

## What it reads

Only ordinary files. A link in the project's folder isn't followed, as what it goes to may not be the project's, and a pipe isn't waited for. The project's folder itself can be a link. A link a session made is kept when it's a web address. Why something was left out never has a path in it.

## Decisions and sessions

The decisions pane keeps decisions by repo and session, not by InOut project. A decision is a project's when its session is, by InOut's own records or the plugin's list of sessions. It goes by its tab only when nothing knows its session, as a tab can move to another project. Each conversation and each tab is one project's, by the newest record of it with open tabs first, so two projects' folders never have the same one. Any other from the same repo is counted, and the output says how many.

A session's page is made from what InOut has: its account, plan, notes, closing answers and branch. No conversation is copied. Claude Code's docs say the format is internal and changes between versions.

## Token use

Token use: none unasked. No model is called, and no session is started, woken or sent anything.
