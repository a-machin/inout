# A plugin types into a tab only after A says yes

A short design. It replaces the rule from decision d69, where a plugin with `tabs.type` could type into a tab it opened itself, at any time, without asking.

## Why

From A: a plugin typing into a tab should always come with a prompt that takes A to the tab and asks "it wants to type XYZ here, okay?". Since A always confirms, a plugin can then type into any tab, not only ones it opened.

## What changes

- `tab/send` without `call`, with `tabs.type`, no longer types straight away. It takes the window A last used to the tab and shows a popup there. It returns `{"popup": id}` straight away, and the answer comes later as `popup/answered`, as with `popup/show`. The choice is `y` once the text has been typed, `n` if A said no, or `""` for Esc or the tab closing.
- The tab can be any tab in the bar, not only the plugin's own.
- The popup's title is "The <name> plugin wants to type here". A built-in passes `as` instead (notes passes "Asks") and gets "Asks wants to type here", so nothing says it's a plugin. A third-party plugin can't pass `as`, and `popup/show` refuses a title with "wants to type" in it, so neither can pass for InOut's own. The typing popup's edge is in the needs-you colour with "InOut asks first" on its bottom edge, which a plugin's popup can't have.
- The body is the exact text, never cut. Each line break shows as ⏎ at the end of its line, other control characters as visible marks (ESC as ␛, tab as ⇥), and characters that hide or turn text around as �. When the window is too small to show all of it, `y` does nothing and its row says to make the window bigger.
- The choices are `n  Don't type it`, then `y  Type it` ("Type it, then press Enter" when Enter follows, so that can't be cut off). The highlighted row starts on No, so a stray Enter says no. Keys are ignored for the popup's first 400 ms, as for InOut's other popups.
- One at a time: while a plugin has a typing popup waiting, another `tab/send` from it is refused with `-32003`. Text over 2,000 characters is refused with `-32602`. With no InOut window open it's refused with `-32003`. A popup nobody answers is answered `""` after 10 minutes, so the plugin can ask again.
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
