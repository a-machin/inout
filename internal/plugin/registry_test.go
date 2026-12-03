package plugin

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

const specPluginsJSON = `{
  "tally":     {"source": "/Users/x/inout/plugins/tally", "granted": ["tabs.read", "tabs.decorate"], "enabled": true},
  "decisions": {"source": "git@host:a/b.git", "tag": "v0.1.0", "granted": ["tabs.read"], "enabled": true}
}`

func writeTemp(t *testing.T, name, body string) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestRegistryKeepsOrder(t *testing.T) {
	r, err := LoadRegistry(writeTemp(t, "plugins.json", specPluginsJSON))
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"tally", "decisions"}; !reflect.DeepEqual(r.IDs, want) {
		t.Fatalf("ids %v", r.IDs)
	}
	if r.Plugins["decisions"].Tag != "v0.1.0" || !r.Plugins["tally"].Enabled {
		t.Errorf("fields: %#v", r.Plugins)
	}
	r.Put("aaa", Installed{Source: "/s", Enabled: true})
	if want := []string{"tally", "decisions", "aaa"}; !reflect.DeepEqual(r.IDs, want) {
		t.Errorf("append: %v", r.IDs)
	}
	r.Put("tally", Installed{Source: "/t", Granted: []string{"x"}})
	if r.IDs[0] != "tally" || len(r.IDs) != 3 || r.Plugins["tally"].Source != "/t" {
		t.Errorf("replace: %v %#v", r.IDs, r.Plugins["tally"])
	}

	// save, load, save is stable and keeps the order.
	dir := t.TempDir()
	a, b := filepath.Join(dir, "a.json"), filepath.Join(dir, "b.json")
	if err := SaveRegistry(a, r); err != nil {
		t.Fatal(err)
	}
	r2, err := LoadRegistry(a)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(r2.IDs, r.IDs) {
		t.Errorf("order after load: %v", r2.IDs)
	}
	if err := SaveRegistry(b, r2); err != nil {
		t.Fatal(err)
	}
	first, _ := os.ReadFile(a)
	second, _ := os.ReadFile(b)
	if string(first) != string(second) {
		t.Errorf("not stable:\n%s\n%s", first, second)
	}
	if r2.Plugins["aaa"].Granted == nil {
		t.Errorf("granted should load as empty list: %#v", r2.Plugins["aaa"])
	}
}

func TestRegistryRemove(t *testing.T) {
	r, _ := LoadRegistry(writeTemp(t, "plugins.json", specPluginsJSON))
	r.Remove("tally")
	r.Remove("nope")
	if !reflect.DeepEqual(r.IDs, []string{"decisions"}) || len(r.Plugins) != 1 {
		t.Errorf("%v %v", r.IDs, r.Plugins)
	}
}

func TestRegistryMissingIsEmpty(t *testing.T) {
	r, err := LoadRegistry(filepath.Join(t.TempDir(), "none.json"))
	if err != nil || len(r.IDs) != 0 || r.Plugins == nil {
		t.Errorf("%v %#v", err, r)
	}
	r.Put("a", Installed{Source: "/a"}) // must not panic on a loaded-empty registry
	var zero Registry
	zero.Put("b", Installed{Source: "/b"})
	if len(zero.IDs) != 1 {
		t.Errorf("zero value Put: %v", zero.IDs)
	}
}

func TestRegistryBrokenIsError(t *testing.T) {
	if _, err := LoadRegistry(writeTemp(t, "plugins.json", `{"a": `)); err == nil {
		t.Error("want error")
	}
}

func TestLockRoundTrip(t *testing.T) {
	p := writeTemp(t, "plugins.lock", `{
  "decisions": {"url": "git@host:a/b.git", "tag": "v0.1.0", "commit": "abc123"}
}`)
	l, err := LoadLock(p)
	if err != nil {
		t.Fatal(err)
	}
	want := Locked{URL: "git@host:a/b.git", Tag: "v0.1.0", Commit: "abc123"}
	if l["decisions"] != want {
		t.Fatalf("%#v", l)
	}
	l["alpha"] = Locked{URL: "u", Tag: "t", Commit: "c"}
	out := filepath.Join(t.TempDir(), "out.lock")
	if err := SaveLock(out, l); err != nil {
		t.Fatal(err)
	}
	data, _ := os.ReadFile(out)
	if i, j := indexOf(data, `"alpha"`), indexOf(data, `"decisions"`); i < 0 || i > j {
		t.Errorf("keys not sorted:\n%s", data)
	}
	back, err := LoadLock(out)
	if err != nil || !reflect.DeepEqual(back, l) {
		t.Errorf("%v %#v", err, back)
	}
	none, err := LoadLock(filepath.Join(t.TempDir(), "none"))
	if err != nil || none == nil || len(none) != 0 {
		t.Errorf("missing lock: %v %#v", err, none)
	}
}

func indexOf(b []byte, s string) int {
	for i := 0; i+len(s) <= len(b); i++ {
		if string(b[i:i+len(s)]) == s {
			return i
		}
	}
	return -1
}
