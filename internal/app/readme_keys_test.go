package app

import (
	"regexp"
	"slices"
	"strings"
	"testing"

	uv "github.com/charmbracelet/ultraviolet"

	inout "github.com/AaronMachin/inout"
	"github.com/AaronMachin/inout/internal/keys"
)

// readmeKeyTables is the keys in the first column of the tables of the
// README's Keys section, by the "### " heading each is under. A cell's
// `1`-`9` stands for the nine digits.
func readmeKeyTables(t *testing.T) map[string][]string {
	t.Helper()
	code := regexp.MustCompile("`([^`]+)`")
	var section, group string
	out := map[string][]string{}
	for _, line := range strings.Split(inout.Readme, "\n") {
		if name, ok := strings.CutPrefix(line, "## "); ok {
			section, group = name, ""
			continue
		}
		if section != "Keys" {
			continue
		}
		if name, ok := strings.CutPrefix(line, "### "); ok {
			group = name
			continue
		}
		if !strings.HasPrefix(line, "|") {
			continue
		}
		first := strings.Split(line, "|")[1]
		if strings.Contains(first, "`1`-`9`") {
			for d := '1'; d <= '9'; d++ {
				out[group] = append(out[group], string(d))
			}
		}
		for _, m := range code.FindAllStringSubmatch(first, -1) {
			out[group] = append(out[group], m[1])
		}
	}
	return out
}

// TestReadmeKeysMatchKeymap holds the README's Keys section to the keys the
// app has by default: every direct key and every key in a list block has a
// row outside the Prefix table, and every key after the prefix has one in
// it. A key is a whole token of its own, so `ctrl+shift+n` doesn't stand
// for `ctrl+shift+n/p` or `n` for `next`. The README calls super cmd.
func TestReadmeKeysMatchKeymap(t *testing.T) {
	km := keys.Resolve(testSettings(t))
	tables := readmeKeyTables(t)
	var prefixed, other []string
	for group, ks := range tables {
		if group == "Prefix" {
			prefixed = append(prefixed, ks...)
		} else {
			other = append(other, ks...)
		}
	}
	if len(prefixed) == 0 || len(other) == 0 {
		t.Fatalf("the README's Keys section has no ### groups of tables (found %d groups)", len(tables))
	}
	var list []string
	for _, a := range []keys.Action{keys.ListOpen, keys.ListFold, keys.ListBack, keys.Search, keys.NewProject, keys.MoveTab,
		keys.Archive, keys.Restore, keys.CloseTab, keys.RenameTab, keys.Record, keys.NextLink, keys.PrevLink,
		keys.MoveTabLater, keys.MoveTabEarlier} {
		list = append(list, km.ListKeys(a)...)
	}
	if len(list) == 0 {
		t.Fatal("no list keys to check")
	}
	for _, c := range []struct {
		kind string
		want []string
		in   []string
	}{
		{"direct", km.DirectKeys(), other},
		{"list", list, other},
		{"prefix", km.PrefixKeys(), prefixed},
	} {
		for _, k := range c.want {
			if !slices.ContainsFunc(c.in, func(in string) bool { return keys.CanonKey(in) == k }) {
				t.Errorf("the README's Keys section has no row for the %s key %q", c.kind, k)
			}
		}
	}
}

// What the README has people give iTerm2 to send for each cmd key, after the
// ESC it sends first, is that key and does what the README says.
func TestReadmeITerm2SequencesAreTheirKeys(t *testing.T) {
	km := keys.Resolve(testSettings(t))
	rows := regexp.MustCompile("(?m)^\\| `(cmd\\+[^`]+)` \\| `(\\[[0-9;]+u)` \\|").FindAllStringSubmatch(inout.Readme, -1)
	got := map[keys.Action]bool{}
	for _, row := range rows {
		raw := "\x1b" + row[2]
		var dec uv.EventDecoder
		n, ev := dec.Decode([]byte(raw))
		press, ok := ev.(uv.KeyPressEvent)
		if n != len(raw) || !ok || press.String() != keys.CanonKey(row[1]) {
			t.Errorf("%s: %q is %v, not that key", row[1], raw, ev)
			continue
		}
		a, _ := km.Direct(press.String())
		got[a] = true
	}
	for _, a := range []keys.Action{keys.Palette, keys.NextPlace, keys.PrevPlace} {
		if !got[a] {
			t.Errorf("the README has no iTerm2 text for %s", a)
		}
	}
}

// The palette's cmd+k is never on its own in the README's text.
func TestReadmeShowsCmdKBesideCtrlAltP(t *testing.T) {
	if !strings.Contains(inout.Readme, "The palette (`ctrl+alt+p` or `cmd+k`, or the prefix then `:` or `/`)") {
		t.Error("the README's section on the palette doesn't have both its direct keys")
	}
}
