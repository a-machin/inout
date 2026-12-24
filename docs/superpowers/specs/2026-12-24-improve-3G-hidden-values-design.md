# Hidden values in the instructions history

This document describes how InOut keeps tokens in settings files out of the instructions repo, the weekly session and `inout improve diff`, and how it avoids writing a blank over a real value.

## Why

The history copies the whole of `.claude/settings.json` and `.config/inout/settings.json`. A token under `env` goes in, stays there after it's changed, and can be read by the weekly session or printed by `diff`.

Blanking creates a risk of its own. A run works on the blanked copy, so accepting a change must not write the blank into the real file.

## Goals

- No hidden value from either settings file reaches the history, a run's folder, the digest or `diff`.
- Accepting a change never writes a blank over a real value, and never loses a real value: the history doesn't have it, so it couldn't be got back.
- A settings file that doesn't parse is left out whole, and `inout improve commit` says so.

Not goals: rewriting history that is already there, changing when the history records, any file other than settings files.

## What a blank looks like

`"API_TOKEN": "<hidden by InOut: env.API_TOKEN>"`

The name is where the value was in the file, so a line that moves takes its own value with it. In a list that isn't enough: two hooks can differ only in a hidden address, and one added above would give each the next one's name. There, and for a name used twice, the blank has a tag as well:

`"url": "<hidden by InOut: hooks.Stop[].hooks[].url 3fa91c07be12>"`

The tag is made from the value and a random key (HMAC-SHA256, cut to 12 characters). The key is in `hide-key` in the instructions repo's folder, in no commit. The same value always gets the same tag, and without the key the tag says nothing about it. A run's first commit says which key it was made with. If the key is lost, InOut makes another, and settings changes in a run from before are blocked, as nothing would say which hook is which. A changed token under `env` leaves no trace in the history; one in a hook shows as a new tag.

Only the value's own characters are replaced, so the lines stay the same lines and git's changes are the same changes.

## What is blanked in Claude's settings

| Setting | Blanked |
|---|---|
| `env`, `headers`, `headersHelper`, at any depth | always |
| `apiKeyHelper`, `awsAuthRefresh`, `awsCredentialExport`, `gcpAuthRefresh`, `otelHeadersHelper`, `proxyAuthHelper` | always |
| everything under `pluginConfigs` | always |
| `url` at any depth, except under `extraKnownMarketplaces`; `input` in a hook | always: a webhook's address is often its password |
| any other text: hook and status line commands, their arguments, permission rules, marketplace addresses | when it looks like it has a secret in it |

Hook commands aren't always blanked because the history exists so that nothing is lost, and hooks are most of the file. The cost is that a secret typed into a hook command in a shape the detector doesn't know still gets in.

InOut's own settings use `PluginSettings.Shows` for what is under `plugins`. Any other text in that file is blanked when it looks like it has a secret in it, except what is under `keys`. A name that isn't an InOut setting is blanked, as it can be a plugin's value in the wrong place (`plugins.tally.token`). A plugin that is taken out has all its values blanked from then on, as nothing says what they can be.

## Approaches

1. **Blank at the copy, put back at the write (picked).** One place reads the real files into the repo (`walk`) and one writes them (`put`). Everything between sees blanks. Old runs and old history need a check on the way out too.
2. Blank wherever the text is shown. The secret would still be in the repo, and every new reader would have to remember.
3. Leave settings files out of the history. Simple and safe, but loses the history of hooks and permissions.

## Putting values back

`put` already reads the real file and refuses if it isn't what was committed. It now blanks what it read before comparing, which also gives it each blank's real value. Then:

1. The new text has to be valid JSON, with exactly the blanks the file has now, no more and no fewer. Otherwise nothing is written and the change is skipped with the reason.
2. Each blank is replaced with the real value read from the disk just now, so a token changed by hand since the run started is the one that stays.
3. The result is blanked again and must give the same text. This stops a value moving from `env` to somewhere it would show.

What is committed is that last blanked text. InOut's own settings are read and written under the lock InOut saves them with, so a token saved in that moment isn't lost. Claude Code has no such lock, so for its file a small gap is left.

## What a run can't do

A run can't add, change or remove a hidden value. It can move or rename one, as the value goes with its blank. A file that breaks this is marked blocked in the diff, and `inout improve ready` tells the session to put it right.

## Old history and old runs

- `Diff` and `Patch` blank both sides before comparing, so a run from before this can't print a value from its settings files. Nothing in such a run can be accepted: its session had the real values, and could have copied one anywhere.
- A run's branch starts from a commit with no parent, holding the blanked files. `git log -p` in the run's folder then shows only the run, not older commits that may have a value in them.
- The digest is searched for the real hidden values (8 characters or more, paths left out) before it's written.

A session that goes looking, by reading `main` in the instructions repo or the real settings files, still can. Its role tells it not to.
