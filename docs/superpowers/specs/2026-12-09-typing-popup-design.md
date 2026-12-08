# A plugin types into a tab only after A says yes

A short design. It replaces the rule from decision d69, where a plugin with `tabs.type` could type into a tab it opened itself, at any time, without asking.

## Why

From A: a plugin typing into a tab should always come with a prompt that takes A to the tab and asks "it wants to type XYZ here, okay?". Since A always confirms, a plugin can then type into any tab, not only ones it opened.

## What changes

- `tab/send` without `call`, with `tabs.type`, no longer types straight away. It takes the window A last used to the tab and shows a popup there. It returns `{"popup": id}` straight away, and the answer comes later as `popup/answered`, as with `popup/show`. The choice is `y` once the text has been typed, `n` if A said no, or `""` for Esc or the tab closing.
- The tab can be any tab in the bar, not only the plugin's own.
- The popup's title is "<name> wants to type here". The name is the plugin's name, or for a built-in the `as` it passes (notes passes "Asks"), so nothing says it's a plugin. A third-party plugin can't pass `as`.
- The body is the exact text. Control characters are shown as visible marks (ESC as ␛, tab as ⇥) and line breaks are kept. If Enter will be pressed after the text, a last line says so.
- The choices are `n  Don't type it`, then `y  Type it`. The highlighted row starts on No, so a stray Enter says no. Keys are ignored for the popup's first 400 ms, as for InOut's other popups.
- One at a time: while a plugin has a typing popup waiting, another `tab/send` from it is refused with `-32003`. Text over 2,000 characters is refused with `-32602`. With no InOut window open it's refused with `-32003`.
- A typing popup doesn't replace a plugin's `popup/show` popup on the same tab: it waits alongside it.
- `tab/send` with `call` (a plugin typing on Claude's behalf, under the rule Claude's own `send_to_tab` follows) is unchanged and doesn't ask (decision d75).

## Approaches

| Approach | Chosen? |
| --- | --- |
| Ask every time a plugin types on its own, any tab (A's idea) | Yes |
| Keep d69: only tabs it opened, no asking | No: a plugin could type without A pressing anything |
| Ask for every plugin typing, tool calls included | No (d75): it holds up Claude sessions and asks where Claude's own typing doesn't |

## Left to the builder

The asks follow-up in notes keeps its checks and sends `as: "Asks"`. `docs/plugins.md`, the permission's wording in `inout plugin` and the tests change with it.
