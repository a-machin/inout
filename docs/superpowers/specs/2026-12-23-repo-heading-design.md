# A repo's heading is its own project

Column 1 listed a repo's own project (the one whose main agent is the repo's, `Home` in `protocol.ProjectInfo`) as one more project under the repo. The user wants it to stand apart, as Top level does. The repo's heading already looks different and has the repo's colour, so the heading becomes that project.

```
before                        after
▾ inout              ✦1       ▾ 2 inout        ◌6 ✦5
  2 InOut         ◌6 ✦5         3 InOut redesign  ✦1
  3 InOut redesign   ✦1
```

## What it does

- Moving onto the heading, enter, its number, next and previous, and a click all go to the project, as its row did. It has the first number in its repo.
- A click on the arrow folds the repo, and so does `space` (`za` with vim on). The arrow is three cells wide to click and lights by itself under the pointer. A fold by mouse moves neither the cursor nor the screen. Enter no longer folds a repo.
- Unfolded, its marks are its own project's. Folded, they add up everything inside. In the strip and the rail nothing is folded, so they're always its own.
- A repo with only its own project has `■` in place of the arrow, and nothing to fold.
- A repo with no project of its own keeps its heading, with no number, and moving onto it opens nothing. Enter or a click asks "Main agent for solo? y / n". If its project is archived, the bottom bar says which one it is.
- No repo and Archived have nothing to open, so enter and a click anywhere on them still fold.
- `a` archives the repo's project and says the projects under it stay. A session can be dropped on the heading.

## Names

A repo's project is called what the repo is, everywhere in the window: column 1 and 2, the palette, search, the project picker, the move picker, the Overview, notifications, the board's lanes and the Session block's "typed 14:02" line. So `r` on the heading is refused, saying it's named after the repo's folder. Search and the palette still find it by its stored name, and so does the move picker. Once archived it has its stored name again.

Two repos whose folders have the same name show as much of the path as tells them apart: `work/app` and `play/app`.

## Not doing

The project's stored name doesn't change, and agents' tools and plugins go on using it.
