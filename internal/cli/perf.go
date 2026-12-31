package cli

import (
	"cmp"
	"encoding/json"
	"fmt"
	"io"
	"maps"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/AaronMachin/inout/internal/paths"
	"github.com/AaronMachin/inout/internal/perflog"
)

var perfFlags = []flagDoc{
	{"--for", "<duration>", "How long a stretch to look at, such as 20m or 3h: with a time, half of it on each side"},
	{"--days", "<n>", "Look at the last n days, up to the 7 that are kept"},
	{"--json", "", "Print everything as JSON, each slow moment and its cause included"},
}

var perfUsage = usage{
	what:     "Says when InOut was slow and what it's put down to: InOut itself, the computer being busy, memory, the program in the tab, or a terminal that stopped reading. With no time it looks at the last hour. A time later than now is yesterday's. It reads InOut's own log, which has times, counts and sizes and nothing you typed or saw.",
	forms:    []string{"inout perf [<time>] " + synopsis(perfFlags)},
	flags:    perfFlags,
	examples: []string{"inout perf", "inout perf 15:00", "inout perf 3pm --for 1h", `inout perf "2026-12-23 15:00"`, "inout perf --days 3 --json"},
}

// perfAround is how long a stretch a time given stands for.
const perfAround = 30 * time.Minute

// Perf is `inout perf`. It needs no server.
func Perf(args []string, stdout, stderr io.Writer) int {
	return perf(args, stdout, stderr, paths.Perf(), time.Now())
}

func perf(args []string, stdout, stderr io.Writer, dir string, now time.Time) int {
	if hasHelp(args) {
		return showHelp(stdout, perfUsage)
	}
	no := func(why string) int { return refuse(stderr, "perf", why, perfUsage) }
	var when []string
	var long time.Duration
	days, asJSON := 0, false
	for i := 0; i < len(args); i++ {
		name, value, joined := strings.Cut(args[i], "=")
		if !strings.HasPrefix(name, "-") {
			when = append(when, args[i])
			continue
		}
		f, ok := findFlag(perfFlags, name)
		if !ok || f.value == "" && joined {
			return no("don't know " + args[i])
		}
		if f.value != "" && !joined {
			if i++; i == len(args) {
				return no(name + " needs " + f.value)
			}
			value = args[i]
		}
		var err error
		switch name {
		case "--json":
			asJSON = true
		case "--for":
			if long, err = time.ParseDuration(value); err != nil || long <= 0 {
				return no("--for takes a length of time, such as 20m, not " + value)
			}
		case "--days":
			if days, err = strconv.Atoi(value); err != nil || days < 1 {
				return no("--days takes a number of days, not " + value)
			}
		}
	}
	from, to := now.Add(-time.Hour), now
	switch {
	case days > 0 && (long > 0 || len(when) > 0):
		return no("--days goes back from now, so it takes no time and no --for")
	case days > 0:
		from = now.AddDate(0, 0, -days)
	case len(when) > 0:
		at, ok := parseWhen(strings.Join(when, " "), now)
		if !ok {
			return no("can't tell what time " + strings.Join(when, " ") + " is")
		}
		if long == 0 {
			long = perfAround
		}
		from, to = at.Add(-long/2), at.Add(long/2)
	case long > 0:
		from = now.Add(-long)
	}
	list, err := perflog.Load(dir, from.Add(-perflog.Around), to.Add(perflog.Around))
	if err != nil {
		return failer("perf", stderr)("the log can't be read: " + err.Error())
	}
	r := perflog.NewReport(list, from, to)
	if asJSON {
		enc := json.NewEncoder(stdout)
		enc.SetIndent("", "  ")
		enc.Encode(r)
		return 0
	}
	printPerf(stdout, r, now)
	return 0
}

// parseWhen is the time s names: the last one before now, when it has no day.
func parseWhen(s string, now time.Time) (time.Time, bool) {
	s = strings.ToLower(strings.TrimSpace(s))
	day := now
	yesterday := false
	if rest, ok := strings.CutPrefix(s, "yesterday "); ok {
		s, day, yesterday = rest, now.AddDate(0, 0, -1), true
	}
	for _, form := range []string{"15:04", "3pm", "3:04pm", "3.04pm"} {
		if t, err := time.Parse(form, strings.ReplaceAll(s, " ", "")); err == nil {
			at := time.Date(day.Year(), day.Month(), day.Day(), t.Hour(), t.Minute(), 0, 0, now.Location())
			if at.After(now) && !yesterday {
				at = at.AddDate(0, 0, -1)
			}
			return at, true
		}
	}
	for _, form := range []string{"2006-01-02 15:04", "2006-01-02t15:04"} {
		if t, err := time.ParseInLocation(form, s, now.Location()); err == nil {
			return t, true
		}
	}
	return time.Time{}, false
}

// printPerf is r in plain words, and then its figures.
func printPerf(w io.Writer, r perflog.Report, now time.Time) {
	at := func(t time.Time) string { return t.In(now.Location()).Format("15:04") }
	onDay := func(t time.Time) string {
		if t = t.In(now.Location()); t.Format(time.DateOnly) == now.Format(time.DateOnly) {
			return "today"
		}
		return t.In(now.Location()).Format("Monday 2 January")
	}
	fmt.Fprintf(w, "From %s %s to %s %s\n\n", onDay(r.From), at(r.From), onDay(r.To), at(r.To))
	day := onDay(r.From)
	for _, e := range r.Episodes {
		if d := onDay(e.From); d != day {
			day = d
			fmt.Fprintf(w, "%s\n", strings.ToUpper(day[:1])+day[1:])
		}
		span := at(e.From)
		if end := at(e.To); end != span {
			span += " to " + end
		}
		fmt.Fprintf(w, "%s: %s\n", span, e.Says)
	}
	switch {
	case len(r.Episodes) > 0:
	case r.Window:
		fmt.Fprintln(w, "Nothing was slow. If it felt slow, it was something InOut can't see: the terminal drawing what it was given, or keys on their way to InOut.")
	default:
		// An hour's line is only written once the hour is over.
		fmt.Fprintln(w, "Nothing slow was noted. Quiet stretches are only written down once an hour, so there may be no figures for this one yet, or no window was open.")
	}
	if n := len(r.Nothing); n > 0 {
		longest := slices.MaxFunc(r.Nothing, func(a, b perflog.Moment) int { return cmp.Compare(a.Answer, b.Answer) })
		times := "at least once" // only the first few of a minute are written
		if n > 1 {
			times = fmt.Sprintf("at least %d times", n)
		}
		fmt.Fprintf(w, "\nCounted apart: %s the program showed nothing new for a second or more after a click or scrolling, the longest %.1f s at %s. Nothing of InOut's was slow then, and programs ignore many of those.\n", times, longest.Answer/1000, at(longest.At))
	}
	if r.Worst != nil {
		fmt.Fprintf(w, "\nThe computer at its worst, at %s: a load of %.0f on %d cores, %.0f MB a second going in and out of swap, %.1f GB in it, memory pressure %s.\n", at(r.WorstAt), r.Worst.Load, r.Worst.Cores, r.Worst.In+r.Worst.Out, r.Worst.SwapUsed/1000, r.Worst.Pressure)
	}
	if !r.FiguresFrom.IsZero() {
		fmt.Fprintf(w, "\nThe figures cover %s to %s, as they're added up by the hour.\n", at(r.FiguresFrom), at(r.FiguresTo))
	}
	printTimes(w, "Without swapping", r.Calm, r.SecsCalm)
	printTimes(w, "While swapping", r.Swapping, r.SecsSwap)
	if total, most, bytes := sentMost(r.Sent[perflog.Server]); total.N > 0 {
		fmt.Fprintf(w, "\nThe server sent windows %d messages, %.1f MB, most of it %q (%.1f MB).\n", total.N, float64(total.Bytes)/1e6, most, float64(bytes)/1e6)
	}
	if n := momentsIn(r); n > 0 {
		fmt.Fprintf(w, "\nThe slow moments, slowest first (%d)\n", n)
		fmt.Fprintf(w, "  %-5s  %-6s  %-40s  %8s  %9s  %6s  %8s  %s\n", "at", "in", "what", "took", "processor", "load", "swapping", "put down to")
		for _, m := range slowest(r, 12) {
			what := m.What
			if m.Name != "" {
				what += " " + m.Name
			}
			cpu, load, swap := "-", "-", "-"
			if m.Measured {
				cpu = fmt.Sprintf("%.0f ms", m.CPU)
			}
			if m.Mac != nil {
				load, swap = fmt.Sprintf("%.0f", m.Mac.Load), fmt.Sprintf("%.0f MB/s", m.Mac.In+m.Mac.Out)
			}
			fmt.Fprintf(w, "  %-5s  %-6s  %-40s  %5.0f ms  %9s  %6s  %8s  %s\n", at(m.At), m.From, short(what, 40), m.Ms, cpu, load, swap, m.Cause)
		}
	}
}

// printTimes is how long what the user feels, and each drawing, took in secs.
func printTimes(w io.Writer, title string, times map[string]perflog.Times, secs float64) {
	head := false
	for _, k := range []string{"key", "several", "switch", "click", "wheel", "paste", "draw", "open"} {
		t := times[k]
		if t.N == 0 {
			continue
		}
		if !head {
			fmt.Fprintf(w, "\n%s (%s of the window's time)\n", title, (time.Duration(secs) * time.Second).String())
			head = true
		}
		fmt.Fprintf(w, "  %-7s %6d, half within %.0f ms, 19 in 20 within %.0f ms, longest %.0f ms\n", k, t.N, t.Half(), t.Under(0.95), t.Max)
	}
}

// sentMost is all of sent together, and the type with the most bytes.
func sentMost(sent map[string]perflog.Count) (total perflog.Count, most string, bytes int64) {
	for _, k := range slices.Sorted(maps.Keys(sent)) {
		c := sent[k]
		total.N, total.Bytes = total.N+c.N, total.Bytes+c.Bytes
		if c.Bytes > bytes {
			most, bytes = k, c.Bytes
		}
	}
	return total, most, bytes
}

func momentsIn(r perflog.Report) int {
	n := 0
	for _, e := range r.Episodes {
		n += len(e.Moments)
	}
	return n
}

// slowest is up to n of r's slow moments: longest first.
func slowest(r perflog.Report, n int) []perflog.Moment {
	var all []perflog.Moment
	for _, e := range r.Episodes {
		all = append(all, e.Moments...)
	}
	slices.SortStableFunc(all, func(a, b perflog.Moment) int { return cmp.Compare(b.Ms, a.Ms) })
	return all[:min(n, len(all))]
}

// short is s cut to n letters.
func short(s string, n int) string {
	if len(s) > n {
		return s[:n-1] + "…"
	}
	return s
}
