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
// README's Keys section, by the "### " heading each is under, or for the
// prefix menu's groups "Prefix: " and the "#### " one. A cell's `1`-`9`
// stands for the nine digits.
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
		if name, ok := strings.CutPrefix(line, "#### "); ok {
			top, _, _ := strings.Cut(group, ": ")
			group = top + ": " + name
			continue
		}
		if !strings.HasPrefix(line, "|") {
			continue
		}
		// A | in a table's cell is written \|.
		first := strings.ReplaceAll(strings.Split(strings.ReplaceAll(line, `\|`, "\x00"), "|")[1], "\x00", "|")
		if strings.Contains(first, "`1`-`9`") {
			for d := '1'; d <= '9'; d++ {
				out[group] = append(out[group], string(d))
			}
			continue
		}
		for _, m := range code.FindAllStringSubmatch(first, -1) {
			out[group] = append(out[group], m[1])
		}
	}
	return out
}

// TestReadmeKeysMatchKeymap holds the README's Keys section to the keys the
// app has by default: every direct key and every key in a list block has a
// row outside the Prefix tables, and every key after the prefix has one in
// them (the prefix itself is in the text over them). A key is a whole token of its own, so `ctrl+shift+n` doesn't stand
// for `ctrl+shift+n/p` or `n` for `next`. The README calls super cmd.
func TestReadmeKeysMatchKeymap(t *testing.T) {
	km := keys.Resolve(testSettings(t))
	tables := readmeKeyTables(t)
	var prefixed, other []string
	for group, ks := range tables {
		if strings.HasPrefix(group, "Prefix: ") {
			prefixed = append(prefixed, ks...)
		} else {
			other = append(other, ks...)
		}
	}
	if len(prefixed) == 0 || len(other) == 0 {
		t.Fatalf("the README's Keys section has no ### groups of tables (found %d groups)", len(tables))
	}
	if !strings.Contains(inout.Readme, "`"+km.Prefix()+"` again sends the prefix itself to the tab") {
		t.Errorf("the README doesn't say what %s twice does", km.Prefix())
	}
	prefixed = append(prefixed, km.Prefix())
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

// The README's tables of keys after the prefix are the prefix menu's groups,
// in its order, each with the menu's keys in its order, the built-in plugins'
// included. Its Plugins table has the decisions plugin's, which isn't built in.
func TestReadmePrefixTablesMatchTheMenu(t *testing.T) {
	tables := readmeKeyTables(t)
	at := 0
	for _, g := range menuWindow(t, 200, 50, "", builtinsOn(t)).m.keymap.Menu() {
		var want []string
		for _, it := range g.Items {
			want = append(want, it.Keys...)
		}
		if got := tables["Prefix: "+string(g.Title)]; !slices.Equal(got, want) {
			t.Errorf("%s:\n the README has %q\n the menu has   %q", g.Title, got, want)
		}
		i := strings.Index(inout.Readme[at:], "\n#### "+string(g.Title)+"\n")
		if i < 0 {
			t.Fatalf("the README has no %s table after the group before it in the menu", g.Title)
		}
		at += i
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
