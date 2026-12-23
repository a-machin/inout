package main

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"slices"
	"strings"
	"text/tabwriter"
)

// result is one figure: the middle of n goes and the one 19 in 20 are
// within, which for fewer than 20 goes is the slowest. A figure measured once
// has only P50.
type result struct {
	Tabs  int     `json:"tabs"`
	State string  `json:"state"`
	What  string  `json:"what"`
	Unit  string  `json:"unit"`
	N     int     `json:"n"`
	P50   float64 `json:"p50"`
	P95   float64 `json:"p95,omitempty"`
}

func newResult(tabs int, state, what, unit string, took []float64) result {
	r := result{Tabs: tabs, State: state, What: what, Unit: unit, N: len(took)}
	if len(took) == 0 {
		return r
	}
	took = slices.Sorted(slices.Values(took))
	r.P50 = (took[len(took)/2] + took[(len(took)-1)/2]) / 2
	if len(took) > 1 {
		r.P95 = took[min(len(took)-1, len(took)*95/100)]
	}
	return r
}

// report is a run, as its JSON file has it.
type report struct {
	Build   string   `json:"build"`
	At      string   `json:"at"`
	Before  machine  `json:"before"`
	After   machine  `json:"after"`
	Took    float64  `json:"tookSeconds"`
	PeakMB  float64  `json:"peakMB"` // the most of its readings of all it started
	Notes   []string `json:"notes,omitempty"`
	Failed  string   `json:"failed,omitempty"`
	Results []result `json:"results"`
}

func number(v float64) string {
	switch {
	case v >= 100:
		return fmt.Sprintf("%.0f", v)
	case v >= 1 || v == 0:
		return fmt.Sprintf("%.1f", v)
	}
	return fmt.Sprintf("%.2f", v)
}

func (r result) String() string {
	if r.P95 > 0 {
		return number(r.P50) + " / " + number(r.P95)
	}
	return number(r.P50)
}

// noCount takes "101 holders" to "holders", so a figure has one name
// whatever the number of tabs.
func noCount(what string) string {
	if n, rest, ok := strings.Cut(what, " "); ok && strings.Trim(n, "0123456789") == "" {
		return rest
	}
	return what
}

// table prints the figures, a column for each number of tabs.
func (r report) table(out io.Writer) {
	fmt.Fprintf(out, "Build %s, %s\nBefore: %v. After: %v.\nIt took %.0f s and up to %.0f MB.\n\n"+
		"Two figures are p50 / p95 (middle / slowest for fewer than 20 goes). Memory is each process's own,\n"+
		"compressed and swapped pages included. A real Claude also has inout mcp and inout deliveries, which\n"+
		"aren't here. Drawings are those sent to the terminal: the window may work out more than it sends.\n"+
		"Each state follows the one above it in the same InOut, so memory can be left from earlier ones.\n", r.Build, r.At, r.Before, r.After, r.Took, r.PeakMB)
	for _, n := range r.Notes {
		fmt.Fprintf(out, "NOTE: %s\n", n)
	}
	if r.Failed != "" {
		fmt.Fprintf(out, "IT STOPPED PART WAY: %s\n", r.Failed)
	}
	var tabs []int
	type line struct{ state, what, unit string }
	var lines []line
	cells := map[line]map[int]string{}
	for _, x := range r.Results {
		if !slices.Contains(tabs, x.Tabs) {
			tabs = append(tabs, x.Tabs)
		}
		l := line{x.State, noCount(x.What), x.Unit}
		if cells[l] == nil {
			cells[l] = map[int]string{}
			lines = append(lines, l)
		}
		cells[l][x.Tabs] = x.String()
	}
	// A state's figures together, though some are taken later than others.
	var states []string
	for _, l := range lines {
		if !slices.Contains(states, l.state) {
			states = append(states, l.state)
		}
	}
	slices.SortStableFunc(lines, func(a, b line) int { return slices.Index(states, a.state) - slices.Index(states, b.state) })
	tw := tabwriter.NewWriter(out, 0, 0, 2, ' ', 0)
	state := ""
	for _, l := range lines {
		if l.state != state {
			state = l.state
			fmt.Fprintf(tw, "\n%s\t", strings.ToUpper(state))
			for _, n := range tabs {
				fmt.Fprintf(tw, "%d tabs\t", n)
			}
			fmt.Fprintln(tw)
		}
		fmt.Fprintf(tw, "%s\t", strings.TrimSuffix(l.what+", "+l.unit, ", "))
		for _, n := range tabs {
			fmt.Fprintf(tw, "%s\t", cells[l][n])
		}
		fmt.Fprintln(tw)
	}
	tw.Flush()
}

func readReport(file string) (report, error) {
	var r report
	b, err := os.ReadFile(file)
	if err == nil {
		err = json.Unmarshal(b, &r)
	}
	if err != nil {
		err = fmt.Errorf("%s: %w", file, err)
	}
	return r, err
}

// compare prints two runs side by side.
func compare(out io.Writer, a, b report) {
	fmt.Fprintf(out, "Before: build %s, %s, %v\nAfter:  build %s, %s, %v\np50 / p95, and the change in p50.\n\n", a.Build, a.At, a.Before, b.Build, b.At, b.Before)
	for _, r := range []report{a, b} {
		for _, n := range r.Notes {
			fmt.Fprintf(out, "NOTE, %s: %s\n", r.Build, n)
		}
		if r.Failed != "" {
			fmt.Fprintf(out, "STOPPED PART WAY, %s: %s\n", r.Build, r.Failed)
		}
	}
	type key struct {
		tabs              int
		state, what, unit string
	}
	was := map[key]result{}
	for _, x := range a.Results {
		was[key{x.Tabs, x.State, noCount(x.What), x.Unit}] = x
	}
	tw := tabwriter.NewWriter(out, 0, 0, 2, ' ', 0)
	fmt.Fprintln(tw, "TABS\t\tBEFORE\tAFTER\tCHANGE\t")
	for _, x := range b.Results {
		k := key{x.Tabs, x.State, noCount(x.What), x.Unit}
		old, ok := was[k]
		if !ok {
			fmt.Fprintf(tw, "%d\t%s: %s, %s\t\t%s\tonly after\t\n", k.tabs, k.state, k.what, k.unit, x)
			continue
		}
		delete(was, k)
		change := "-"
		if old.P50 > 0 {
			change = fmt.Sprintf("%+.0f%%", (x.P50/old.P50-1)*100)
		}
		fmt.Fprintf(tw, "%d\t%s: %s, %s\t%s\t%s\t%s\t\n", k.tabs, k.state, k.what, k.unit, old, x, change)
	}
	for _, x := range a.Results {
		if _, left := was[key{x.Tabs, x.State, noCount(x.What), x.Unit}]; left {
			fmt.Fprintf(tw, "%d\t%s: %s, %s\t%s\t\tonly before\t\n", x.Tabs, x.State, noCount(x.What), x.Unit, x)
		}
	}
	tw.Flush()
}
