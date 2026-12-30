# Agents' builds and tests beside typing

Claudes build and test all day on the machine the person types on. This was meant to make typing quicker by putting that work behind it. The measurements didn't support that, so only a limit on test runs is built.

## What was running

Over seven days of transcripts: about 3,200 heavy commands, 80% of them Go (1,947 `go test`, 360 `scripts/test`, 233 builds, 170 vet), then PHP tests and make. One `go test` in ten ran under `nice`. Four or more heavy commands ran at once for about five hours of the week.

## What was measured

BenchmarkTyping with two loud tabs showing, 60 keys a sample, on an 11-core Mac with other tests running. A build is `go build` and `go vet` of this repo with an empty cache.

| Beside | Priority | p50 / p95, ms | Build took | Load |
|---|---|---|---|---|
| nothing | | 18.9 / 29.8, 21.0 / 38.8, 18.8 / 26.8 | | 32-65 |
| one build | normal | 18.4 / 27.6 | 180 s | 73-114 |
| one build | `nice` 10 | 19.3 / 33.0 | 175 s | 71-110 |
| one build | `nice` 20 | 16.5 / 23.4 | 132 s | 39-68 |
| one build | background (`taskpolicy -b`) | 21.8 / 29.8 | 694 s | 38-55 |
| three builds | normal | 20.0 / 32.3, 21.4 / 32.4 | | 39-53 |
| three builds | `nice` 20 | 19.6 / 27.7, 19.1 / 29.5 | | 39-64 |

- Priority makes at most a millisecond or two of difference, which is within the spread of the samples with no build.
- Background priority makes a build about four times slower.
- These are few samples, in a small test window. They say nothing about swapping, or about a whole InOut with 90 tabs.

## What is built

`scripts/test` limits the runs that didn't queue before, those of other packages or narrowed with `-run`:

- Three at once, beside one full run and one internal/server run. Two while memory is short (macOS says "warning", or Linux has under a tenth left), and one while it is nearly out.
- They go in the order they asked. If the one at the front has waited five minutes there it goes as one more, and only one goes beyond the slots at a time. A run says what is ahead of it, and when memory is why there are fewer.
- Every run waits up to five minutes while memory is nearly out ("critical", or under a twentieth).
- The system frees a lock when its holder dies, so a run that is killed doesn't block the next.

It was two at once, one while memory was short, in no order, and any run went anyway after ten minutes. On 24 December that left about 20 waiting, half of all runs waited over 12 minutes, and then up to ten went at once.

Three comes from typing in a throwaway beside 2, 3 and 4 runs on 30 December, load 27 to 55. The median key was 16 to 17 ms beside each, but at four the slowest 5% took over 45 ms in two rounds of four, which no round at two did. Two while memory is short is a choice, not a measured figure: a run takes 1.0 to 1.4 GB at its most.

## What isn't

- **Lowering builds from outside.** The server found the builds and tests its Claudes run and lowered them, without touching the commands. It worked, and is on the branch perf-heavy-lowering. A look cost 1.3 ms with 64 Claudes, once a second, for no gain that could be measured.
- **A program in front of each command** (`CLAUDE_CODE_SHELL_PREFIX`, or a `go` found first on PATH). It could make other repos' builds queue too, but the first also wraps hooks and MCP servers, and the second needs one for each tool.
