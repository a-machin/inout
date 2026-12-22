package settings

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// topKeys returns the top-level keys of a JSON object in file order.
func topKeys(t *testing.T, data []byte) []string {
	t.Helper()
	dec := json.NewDecoder(strings.NewReader(string(data)))
	if _, err := dec.Token(); err != nil {
		t.Fatal(err)
	}
	var keys []string
	for dec.More() {
		k, err := dec.Token()
		if err != nil {
			t.Fatal(err)
		}
		keys = append(keys, k.(string))
		var skip json.RawMessage
		if err := dec.Decode(&skip); err != nil {
			t.Fatal(err)
		}
	}
	return keys
}

func TestSetKeepsOrderAndUnknownKeys(t *testing.T) {
	p := write(t, `{"zeta":1,"vim":true,"keyPopup":{"corner":"top-left","delayMs":300},"future":{"a":[1,2]}}`)
	if err := Set(p, "vim", false); err != nil {
		t.Fatal(err)
	}
	if err := Set(p, "keyPopup.delayMs", 0); err != nil {
		t.Fatal(err)
	}
	data, _ := os.ReadFile(p)
	if got := strings.Join(topKeys(t, data), ","); got != "zeta,vim,keyPopup,future" {
		t.Fatalf("key order %s", got)
	}
	var m map[string]json.RawMessage
	if err := json.Unmarshal(data, &m); err != nil {
		t.Fatal(err)
	}
	if string(m["vim"]) != "false" {
		t.Fatalf("vim %s", m["vim"])
	}
	var kp map[string]any
	if err := json.Unmarshal(m["keyPopup"], &kp); err != nil {
		t.Fatal(err)
	}
	if kp["corner"] != "top-left" || kp["delayMs"] != float64(0) {
		t.Fatalf("keyPopup %v", kp)
	}
	var fut bytes.Buffer
	if err := json.Compact(&fut, m["future"]); err != nil || fut.String() != `{"a":[1,2]}` {
		t.Fatalf("future %s", m["future"])
	}
	if !strings.HasPrefix(string(data), "{\n  \"zeta\": 1,") || !strings.HasSuffix(string(data), "}\n") {
		t.Fatalf("format:\n%s", data)
	}
}

func TestSetAddsMissingKey(t *testing.T) {
	p := write(t, `{"vim":true}`)
	if err := Set(p, "scrollback", 2000); err != nil {
		t.Fatal(err)
	}
	data, _ := os.ReadFile(p)
	if got := strings.Join(topKeys(t, data), ","); got != "vim,scrollback" {
		t.Fatalf("keys %s", got)
	}
}

// tabBarWidth is a setting of a layout that has gone. A file that names it
// still loads, and saving another setting leaves it in the file.
func TestSettingsOfTheOldLayoutAreKept(t *testing.T) {
	p := write(t, `{"tabBarWidth": 40, "topBar": false, "vim": true}`)
	if _, err := Load(p); err != nil {
		t.Fatal(err)
	}
	if err := Set(p, "vim", false); err != nil {
		t.Fatal(err)
	}
	if s, err := Load(p); err != nil || s.Vim || s.TopBar {
		t.Fatalf("vim %v, top bar %v, %v", s.Vim, s.TopBar, err)
	}
	data, _ := os.ReadFile(p)
	if want := "{\n  \"tabBarWidth\": 40,\n  \"topBar\": false,\n  \"vim\": false\n}\n"; string(data) != want {
		t.Fatalf("file:\n%s", data)
	}
}

func TestSetCreatesFile(t *testing.T) {
	p := filepath.Join(t.TempDir(), "sub", "settings.json")
	if err := Set(p, "scrollback", 2000); err != nil {
		t.Fatal(err)
	}
	data, _ := os.ReadFile(p)
	if string(data) != "{\n  \"scrollback\": 2000\n}\n" {
		t.Fatalf("file:\n%s", data)
	}
	if _, err := os.Stat(p + ".tmp"); err == nil {
		t.Fatal("temp file left behind")
	}
}

func TestSetRefusesBrokenFile(t *testing.T) {
	body := `{"vim": tru`
	p := write(t, body)
	err := Set(p, "vim", false)
	if !errors.Is(err, ErrUnreadable) {
		t.Fatalf("err %v", err)
	}
	data, _ := os.ReadFile(p)
	if string(data) != body {
		t.Fatalf("file changed: %s", data)
	}
}

func TestSetRefusesNonObjectParent(t *testing.T) {
	body := `{"keyPopup":"top-left"}`
	p := write(t, body)
	if err := Set(p, "keyPopup.corner", "top-right"); err == nil {
		t.Fatal("want an error")
	}
	data, _ := os.ReadFile(p)
	if string(data) != body {
		t.Fatalf("file changed: %s", data)
	}
}

func TestSetKeepsFileMode(t *testing.T) {
	p := write(t, `{}`)
	if err := os.Chmod(p, 0o640); err != nil {
		t.Fatal(err)
	}
	if err := Set(p, "vim", false); err != nil {
		t.Fatal(err)
	}
	st, _ := os.Stat(p)
	if st.Mode().Perm() != 0o640 {
		t.Fatalf("mode %v", st.Mode())
	}
}

func TestSetKeepsSymlink(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, "dotfiles", "settings.json")
	if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(target, []byte(`{"vim":true}`), 0o644); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(dir, "settings.json")
	if err := os.Symlink(target, link); err != nil {
		t.Fatal(err)
	}
	if err := Set(link, "vim", false); err != nil {
		t.Fatal(err)
	}
	st, err := os.Lstat(link)
	if err != nil || st.Mode()&os.ModeSymlink == 0 {
		t.Fatalf("link was replaced: %v %v", st, err)
	}
	data, _ := os.ReadFile(target)
	if !strings.Contains(string(data), `"vim": false`) {
		t.Fatalf("target not changed: %s", data)
	}
}

func TestSetDoesNotEscapeHTML(t *testing.T) {
	p := write(t, `{}`)
	if err := Set(p, "shell", "<x>&y"); err != nil {
		t.Fatal(err)
	}
	data, _ := os.ReadFile(p)
	if !strings.Contains(string(data), `"<x>&y"`) {
		t.Fatalf("escaped: %s", data)
	}
}

func TestSetRefusesTextAfterObject(t *testing.T) {
	body := `{"a":1} x`
	p := write(t, body)
	if err := Set(p, "a", 2); !errors.Is(err, ErrUnreadable) {
		t.Fatalf("err %v", err)
	}
	data, _ := os.ReadFile(p)
	if string(data) != body {
		t.Fatalf("file changed: %s", data)
	}
}

// Set writes through a temporary file of its own: something already at
// settings.json.tmp doesn't stop it, and nothing is left beside the file.
func TestSetUsesItsOwnTemporaryFile(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "settings.json")
	if err := os.WriteFile(path, []byte(`{"vim": true}`+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(path+".tmp", 0o755); err != nil {
		t.Fatal(err)
	}
	if err := Set(path, "vim", false); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(path); !strings.Contains(string(b), `"vim": false`) {
		t.Fatalf("file %s", b)
	}
	names, _ := filepath.Glob(filepath.Join(dir, ".settings-*"))
	if len(names) != 0 {
		t.Fatalf("left behind %v", names)
	}
}

// A plugin's setting is two levels down, plugins.<id>.<key>: it goes in
// place, and the plugin's other settings, other plugins and the other keys
// stay as they were.
func TestSetPluginSetting(t *testing.T) {
	p := write(t, `{"vim":true,"plugins":{"notes":{"record":false,"askHours":4},"other":{"x":[1]}},"zeta":1}`)
	if err := Set(p, "plugins.notes.askHours", 6); err != nil {
		t.Fatal(err)
	}
	if err := Set(p, "plugins.fresh.on", true); err != nil {
		t.Fatal(err)
	}
	data, _ := os.ReadFile(p)
	if got := strings.Join(topKeys(t, data), ","); got != "vim,plugins,zeta" {
		t.Fatalf("key order %s", got)
	}
	var m struct {
		Plugins map[string]json.RawMessage `json:"plugins"`
	}
	if err := json.Unmarshal(data, &m); err != nil {
		t.Fatal(err)
	}
	compact := func(raw json.RawMessage) string {
		var b bytes.Buffer
		if err := json.Compact(&b, raw); err != nil {
			t.Fatal(err)
		}
		return b.String()
	}
	if got := compact(m.Plugins["notes"]); got != `{"record":false,"askHours":6}` {
		t.Errorf("notes %s", got)
	}
	if got := compact(m.Plugins["other"]); got != `{"x":[1]}` {
		t.Errorf("other %s", got)
	}
	if got := compact(m.Plugins["fresh"]); got != `{"on":true}` {
		t.Errorf("fresh %s", got)
	}
	// A file with no plugins object yet gets one.
	q := write(t, `{"vim":true}`)
	if err := Set(q, "plugins.notes.askHours", 6); err != nil {
		t.Fatal(err)
	}
	data, _ = os.ReadFile(q)
	if err := json.Unmarshal(data, &m); err != nil || compact(m.Plugins["notes"]) != `{"askHours":6}` {
		t.Errorf("new plugins object %s", data)
	}
}

func TestTopBarShowsUnlessTurnedOff(t *testing.T) {
	if s, err := Load(filepath.Join(t.TempDir(), "none.json")); err != nil || !s.TopBar {
		t.Fatalf("top bar %v, %v", s.TopBar, err)
	}
}
