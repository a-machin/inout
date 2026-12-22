# How far a Claude Code start-up limits skills, plugins and MCP servers

This is the spike from Task 0 of the projects and harness plan. It records what a session started by InOut can actually be limited to, so `internal/roles` (Task 5) knows which flags to build. Run on 4 December 2026 against Claude Code 2.1.336 on A's Mac, with A's normal plugins and claude.ai connectors.

## How it was run

The plan said to use interactive `/context`. That's hard to drive from inside another session, so every run was `claude -p` with `--output-format stream-json --verbose`. The first line of that output is an `init` event listing what the session actually loaded: `tools`, `mcp_servers`, `skills`, `slash_commands`, `plugins` and `agents`. That's Claude Code's own record, not the model's opinion, so the findings below come from it. Each run also asked the model to list, verbatim, its skills, tools, MCP servers and the lines of its system prompt starting "You are"; that self-report is only used for the system prompt, which `init` doesn't show.

Everything ran from a scratch folder with `--max-budget-usd 0.50` (accepted; the most any run cost was about 2 cents). Runs with an agent took the model from the agent (`haiku`); the rest passed `--model haiku`. The files used:

- `agents.json`: `{"scout":{"description":"Reads and searches code. No changes.","prompt":"You are a scout.","tools":["Read","Grep","Glob"],"model":"haiku"}}`
- `agents-skills.json`: the same plus `"skills":["superpowers:brainstorming","workstream-planning:planning-workstreams"]`
- `agents-skilltool.json`: tools `["Read","Skill"]`; `agents-skilltool-skills.json`: that plus the same `skills` field
- `agents-mcp.json`: tools `["Read","mcp__claude_ai_Slack","mcp__inout"]`
- `settings-one-plugin.json`: `enabledPlugins` with every enabled plugin from `~/.claude/settings.json` set to `false` except `workstream-planning@claude-skills`
- `settings-one-plugin-all.json`: that plus `false` for the ids only `claude plugin list --json` shows: `superpowers@synced`, `cowork-plugin-management@synced` and the seven `cc-plugin-*@builtin`
- `mcp-one.json`: one stdio server, `spike-echo` (`/bin/cat`, so it fails to connect, which is fine for seeing whether it's the only one listed)

`A=(--agents "$(cat agents.json)" --agent scout)` below.

## What each run loaded

| Run | Command (after `claude -p "<ask>" --output-format stream-json --verbose --max-budget-usd 0.50`) | Built-in tools | MCP tools | MCP servers | Skills | Plugins |
|---|---|---|---|---|---|---|
| 1 baseline | `--model haiku` | 31 | 81 (Atlassian, Claude Data, Claude Docs, Meetings, Slack, decisions, inout) | 41 (36 claude.ai, postman, idea, forest, inout, decisions) | 104 | 17 |
| 2 agent | `"${A[@]}"` | 3: Read, Grep, Glob | 0 | 41, all still connected | 104 | 17 |
| 2c agent naming MCP servers | `--agents "$(cat agents-mcp.json)" --agent scout` | 1: Read | 30 (all of Slack, all of inout) | 41 | 104 | 17 |
| 3 agent + plugins off | `"${A[@]}" --settings settings-one-plugin.json` | 3 | 0 | 39 (postman and decisions gone) | 58 | 9: workstream-planning, plus `superpowers@synced`, `cowork-plugin-management@synced` and six `cc-plugin-*@builtin` |
| 3b plugins off, no agent | `--model haiku --settings settings-one-plugin.json` | 30 | 73 (no decisions) | 39 | 58 | 9, as run 3 |
| 3c agent with Skill + all plugin ids off | `--agents "$(cat agents-skilltool.json)" --agent scout --settings settings-one-plugin-all.json` | 2: Read, Skill | 0 | 39 | 40 | 2: workstream-planning, `cc-plugin-sec-default@builtin` |
| 4 agent + no slash commands | `"${A[@]}" --disable-slash-commands` | 3 | 0 | 41 | 0 | 17 |
| 4b no slash commands, no agent | `--model haiku --disable-slash-commands` | 30 (no Skill) | 81 | 41 | 0 (0 slash commands too) | 17 |
| 5 agent `skills` field | `--agents "$(cat agents-skills.json)" --agent scout` | 3 | 0 | 41 | 104 | 17 |
| 5b `skills` field + Skill tool | `--agents "$(cat agents-skilltool-skills.json)" --agent scout` | 2: Read, Skill | 0 | 41 | 104 | 17 |
| 5c Skill tool, no `skills` field | `--agents "$(cat agents-skilltool.json)" --agent scout` | 2 | 0 | 41 | 104 | 17 |
| 6 agent + strict MCP | `"${A[@]}" --mcp-config mcp-one.json --strict-mcp-config` | 3 | 0 | 2: spike-echo, decisions | 104 | 17 |
| 6b strict MCP, no agent | `--model haiku --mcp-config mcp-one.json --strict-mcp-config` | 28 | 8 (decisions only) | 2: spike-echo, decisions | 104 | 17 |

The 40 skills left in run 3c are skills that don't come from a plugin: A's own in `~/.claude/skills` (find-skills, floatterm, sail-tinker and others), the ones built into Claude Code (dataviz, update-config, loop, schedule, claude-api and so on) and the 14 `anthropic-skills:*` from claude.ai.

## What that shows

**`--agent` limits tools, and its `tools` list covers MCP tools too.** With `tools: Read, Grep, Glob` the session had exactly those three and no MCP tools at all, though all 41 servers still connected (run 2). Naming a server as `mcp__claude_ai_Slack` or `mcp__inout` in `tools` gives every tool on that server (run 2c). So the agent's `tools` list is the only thing needed to choose MCP servers, claude.ai connectors included.

**Without `Skill` in `tools`, the session has no skills.** Runs 2 and 5 have no Skill tool and the model reported "none" for skills. With `Skill` in the list, the whole skill list is back (5c). This is the one clean "no skills" switch that leaves A's slash commands working.

**The agent's `skills` field does nothing for the main session.** Runs 5 and 5b loaded the same 104 skills as run 2c, and the model said the two named skills' text wasn't in its context (only the one-line listing). That's self-report, but the `init` list is unchanged either way.

**The agent prompt replaces Claude Code's default instructions.** The baseline prompt has "You are an agent working with the user toward their goals..." and sections "# Harness", "# Memory", "# Context management" and "# Session-specific guidance". Under `--agent scout` those are gone and "You are a scout." is there instead. What stays: the "You are a Claude agent, built on Anthropic's Claude Agent SDK." first line, the company's organisation instructions, A's `~/.claude/CLAUDE.md` (checked: it still says to call the user A), the environment block and the MCP server instructions. (Self-report, consistent across five runs.)

**`enabledPlugins` in `--settings` turns plugins off, skills, MCP servers and all, but needs every id.** Run 3 dropped postman, decisions and their skills. But turning off `superpowers@claude-plugins-official` made the `superpowers@synced` copy from claude.ai load in its place, so superpowers stayed. Run 3c also turned off the `@synced` and `@builtin` ids and got down to the one plugin, except `cc-plugin-sec-default@builtin`, which stayed on (I'd guess it's forced by the organisation). `claude plugin list --json` lists all of these ids, including the synced and built-in ones that `~/.claude/settings.json` doesn't. Plugin names and skill prefixes don't always match the id: `skills-for-real-engineers@anthropic-plugin-directory` gives `mattpocock-skills:*` skills.

**`--disable-slash-commands` removes every skill and every slash command.** Zero of each, and the Skill tool goes (runs 4, 4b). It would also stop A typing `/context` or `/compact` in that tab, so it's a blunt tool.

**`--strict-mcp-config` drops claude.ai connectors and InOut's own server.** Only `spike-echo` and `decisions` were left (6, 6b). `inout` is a user-scope server (`inout mcp`), so a strict role loses it unless `--mcp-config` names it again. Claude.ai connectors can't be put in an `--mcp-config` file, so a strict role can't have Slack or Atlassian at all. `decisions` survived because it isn't an MCP config entry: the decisions plugin registers its tools itself, so only `enabledPlugins` or the agent's `tools` list removes it.

## Resume

| Run | Command | What loaded |
|---|---|---|
| 7a | `claude -p "<ask>" --resume <run 2's id>` (no flags) | Model still haiku. Agent gone: 31 built-in tools, 81 MCP tools. Stderr said: "This session was running agent 'scout', which is no longer available (no agent by that name in ...). Continuing with the default tools and system prompt - the agent's tool restrictions no longer apply. To restore it, re-create the agent, or resume with an explicit --agent <name>." |
| 7b | `--resume <run 3's id> "${A[@]}"` (agent flags again, `--settings` left off) | Agent back: Read, Grep, Glob, "You are a scout." in the prompt. Plugins back to 17: `--settings` wasn't kept. |
| 7c | `--resume <run 6's id>` (no flags) | All 41 MCP servers and 81 MCP tools back: `--strict-mcp-config` and `--mcp-config` weren't kept. |

So the model comes back on resume, nothing else InOut passes does. Claude Code remembers the agent's name, which is why the warning appears: an agent defined only by `--agents` JSON isn't there to find on resume. InOut has to pass every flag again on every `--resume`, as the spec already says.

## Where the model's self-report was wrong

Run 7a is the clear case. `init` shows the full default tool set and the stderr warning says the default system prompt is back, yet the model listed Grep and Glob (not in the default set at all) and quoted "You are a scout." as a line of its system prompt. It was copying its own answer from the earlier turn in the transcript. Smaller ones: in the baseline it listed 84 skills against `init`'s 104. The 23 missing (`grill-me`, `doctor`, `verify`, a dozen `mattpocock-skills:*` and others) look like skills only A can call, not the model, and it added three `init` doesn't list as skills (`init`, `keybindings-help`, `security-review`), and it mislabelled the postman server as "a plugin, not a connected server". Nothing about tools, MCP servers or plugins in this document rests on self-report, only the system-prompt findings do.

## Conclusion for `internal/roles`

The command `Role.Argv(resume)` should build:

```
claude
  --agents '{"<name>":{"description":…,"prompt":<body>,"model":…,
             "tools":[<tools>…, "mcp__<server>" for each inout.mcp entry, "Skill" unless the role has no skills],
             "disallowedTools":[…]}}'
  --agent <name>
  --settings '{"enabledPlugins":{"<id>":false for every id from `claude plugin list --json` not in inout.plugins}}'
  [--resume <id>]
```

- `inout.mcp` stays, but becomes `mcp__<server>` entries in the agent's `tools`, not `--mcp-config` plus `--strict-mcp-config`. Strict mode would take away claude.ai connectors and InOut's own server, which the writer role needs. Every server still connects at start-up; it just can't be called.
- `inout.plugins` stays, as the list of plugin ids left on. It limits plugin skills, plugin MCP servers and plugin hooks. It can't limit A's own skills, Claude Code's built-in skills or claude.ai's `anthropic-skills`, so the tab popup should say "plugins: workstream-planning (and A's own skills)" rather than implying a full skill list. InOut needs to read the ids from `claude plugin list --json` when it starts a session, so the synced and built-in copies get turned off too.
- A role with no skills at all leaves `Skill` out of `tools`. No `--disable-slash-commands`: it stops A's own slash commands in the tab.
- The agent's `skills` field isn't worth carrying.
- Every flag above goes again on `--resume`, including when restoring or reloading a tab.

## Open questions

- A role that wants every built-in tool (builder, say) has to list them all to also limit MCP servers, since there's no "everything but" for MCP here. I didn't test whether `disallowedTools: mcp__claude_ai_Slack` removes a whole server; worth checking in Task 5.
- `cc-plugin-sec-default@builtin` wouldn't turn off. Fine for us, but it means "only these plugins" is never quite true.
- Does `--settings` with `enabledPlugins` change anything A sees in other tabs? It shouldn't (it's per process, and `~/.claude/settings.json` was untouched), but I didn't run two tabs side by side.
