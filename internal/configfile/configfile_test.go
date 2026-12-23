package configfile

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"
	"time"
)

// folder is a Folder of shipped files and the person's own, each given as
// id to JSON.
func folder(t *testing.T, shipped, own map[string]string) Folder {
	t.Helper()
	fsys := fstest.MapFS{}
	for id, text := range shipped {
		fsys[id+".json"] = &fstest.MapFile{Data: []byte(text)}
	}
	dir := filepath.Join(t.TempDir(), "things")
	for id, text := range own {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, id+".json"), []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return Folder{Own: dir, Shipped: fsys, Known: []string{"name", "colours.a", "colours.b", "list", "env"}}
}

func same(t *testing.T, got json.RawMessage, want string) {
	t.Helper()
	if string(got) != want {
		t.Errorf("got  %s\nwant %s", got, want)
	}
}

func TestReadMergesWhatItExtends(t *testing.T) {
	f := folder(t,
		map[string]string{"base": `{"name":"Base","colours":{"a":"1","b":"2"},"list":[1,2],"env":{"X":"1"}}`},
		map[string]string{"mine": `{"extends":"base","colours":{"b":"3"},"list":[9],"env":{"Y":"2"}}`})
	got, err := f.Read("mine")
	if err != nil {
		t.Fatal(err)
	}
	same(t, got.JSON, `{"name":"mine","colours":{"a":"1","b":"3"},"list":[9],"env":{"X":"1","Y":"2"}}`)
	if got.ID != "mine" || got.Name != "mine" || !got.Own || len(got.Warnings) != 0 {
		t.Errorf("%+v", got)
	}
	if len(got.Layers) != 2 || got.Layers[0].Own || !got.Layers[1].Own || !strings.HasSuffix(got.Layers[1].Path, "mine.json") {
		t.Errorf("layers %+v", got.Layers)
	}
}

func TestOwnFileExtendsTheShippedOneOfItsName(t *testing.T) {
	f := folder(t, map[string]string{"nord": `{"name":"Nord","colours":{"a":"1","b":"2"}}`},
		map[string]string{"nord": `{"extends":"nord","colours":{"a":"9"}}`})
	got, err := f.Read("nord")
	if err != nil {
		t.Fatal(err)
	}
	same(t, got.JSON, `{"name":"Nord","colours":{"a":"9","b":"2"}}`)
	shipped, err := f.ReadShipped("nord")
	if err != nil || shipped.Own {
		t.Fatalf("%+v %v", shipped, err)
	}
	same(t, shipped.JSON, `{"name":"Nord","colours":{"a":"1","b":"2"}}`)
}

// A shipped file starts from shipped files only, so a person's file can't
// break it.
func TestShippedNeverExtendsAnOwnFile(t *testing.T) {
	f := folder(t, map[string]string{"base": `{"list":[1]}`, "more": `{"extends":"base"}`},
		map[string]string{"base": `{"list":[2]}`})
	got, err := f.Read("more")
	if err != nil {
		t.Fatal(err)
	}
	same(t, got.JSON, `{"list":[1],"name":"more"}`)
}

func TestLoopIsRefused(t *testing.T) {
	f := folder(t, nil, map[string]string{
		"a": "{\n  \"extends\": \"b\"\n}", "b": "{\n\n  \"extends\": \"a\"\n}", "self": `{"extends":"self"}`})
	_, err := f.Read("a")
	var p *Problem
	if !errors.As(err, &p) || p.Line != 3 || filepath.Base(p.Path) != "b.json" || !strings.Contains(p.Text, "a, b, a") {
		t.Errorf("%v", err)
	}
	if _, err := f.Read("self"); !errors.As(err, &p) || !strings.Contains(p.Text, "no shipped") {
		t.Errorf("itself with nothing shipped: %v", err)
	}
}

func TestMistakesSayWhere(t *testing.T) {
	for _, c := range []struct {
		name, text   string
		line, column int
		says         string
	}{
		{"a missing comma", "{\n  \"name\": \"x\"\n  \"list\": []\n}", 3, 3, "after"},
		{"cut short", "{\n  \"name\": \"x\",\n", 2, 0, "ends"},
		{"empty", "", 1, 0, "empty"},
		{"not an object", "\n[1]", 2, 1, "object"},
		{"more after it", "{}\n{}", 2, 1, "after"},
		{"extends a number", "{\n \"extends\": 4}", 2, 13, "extends"},
		{"extends nothing there", "{\n \"extends\": \"gone\"}", 2, 13, "gone"},
		{"a bad name", "{\"name\": 4}", 1, 10, "name"},
	} {
		f := folder(t, nil, map[string]string{"x": c.text})
		_, err := f.Read("x")
		var p *Problem
		if !errors.As(err, &p) {
			t.Errorf("%s: %v", c.name, err)
			continue
		}
		if p.Line != c.line || (c.column > 0 && p.Column != c.column) || !strings.Contains(p.Text, c.says) {
			t.Errorf("%s: line %d column %d %q", c.name, p.Line, p.Column, p.Text)
		}
		if !strings.HasPrefix(p.Error(), "x.json line ") {
			t.Errorf("%s: %q", c.name, p.Error())
		}
	}
}

func TestUnknownKeysAreKeptAndWarnedAbout(t *testing.T) {
	f := folder(t, nil, map[string]string{"x": "{\n\"colour\": 1,\n\"colours\": {\n \"c\": \"2\"},\n\"env\": {\"any\": {\"thing\": 1}},\n\"list\": [], \"list\": [1]}"})
	got, err := f.Read("x")
	if err != nil {
		t.Fatal(err)
	}
	same(t, got.JSON, `{"colour":1,"colours":{"c":"2"},"env":{"any":{"thing":1}},"list":[1],"name":"x"}`)
	var keys []string
	for _, w := range got.Warnings {
		keys = append(keys, w.Key)
	}
	if strings.Join(keys, " ") != "colour colours.c list" || got.Warnings[1].Line != 4 {
		t.Errorf("%+v", got.Warnings)
	}
}

// Problem points at the file and line a merged value came from.
func TestProblemPointsAtWhereAValueCameFrom(t *testing.T) {
	f := folder(t, map[string]string{"base": "{\n\"colours\": {\"a\": \"1\",\n\"b\": \"2\"}}"},
		map[string]string{"x": "{\"extends\": \"base\",\n \"colours\": {\"a\": \"3\"}}"})
	got, err := f.Read("x")
	if err != nil {
		t.Fatal(err)
	}
	if p := got.Problem("colours.a", "no"); filepath.Base(p.Path) != "x.json" || p.Line != 2 || p.Column != 19 {
		t.Errorf("a: %+v", p)
	}
	if p := got.Problem("colours.b", "no"); p.Path != "base.json" || p.Line != 3 {
		t.Errorf("b: %+v", p)
	}
	if p := got.Problem("colours.z", "no"); filepath.Base(p.Path) != "x.json" || p.Line != 0 || p.Error() != "x.json: no" {
		t.Errorf("not there: %+v %q", p, p.Error())
	}
}

func TestIdsStayInTheFolder(t *testing.T) {
	f := folder(t, map[string]string{"base": `{}`}, map[string]string{"x": `{}`})
	if err := os.WriteFile(filepath.Join(filepath.Dir(f.Own), "out.json"), []byte(`{}`), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"../out", "", ".", "a/b", `a\b`, ".x", "nothing", "a\nb"} {
		if _, err := f.Read(id); !errors.Is(err, ErrMissing) {
			t.Errorf("%q: %v", id, err)
		}
		if id != "nothing" && f.Write(id, []byte(`{}`)) == nil {
			t.Errorf("wrote %q", id)
		}
	}
}

func TestListNamesEveryFile(t *testing.T) {
	f := folder(t, map[string]string{"nord": `{"name":"Nord"}`, "dark": `{"name":"Dark"}`},
		map[string]string{"nord": `{"extends":"nord"}`, "bad": `{`, "abc": `{"name":"Mine"}`})
	if err := os.WriteFile(filepath.Join(f.Own, "notes.txt"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	got := f.List()
	var said []string
	for _, e := range got {
		s := e.ID + "=" + e.Name
		if e.Own {
			s += " own"
		}
		if e.Shipped {
			s += " shipped"
		}
		if e.Err != nil {
			s += " broken"
		}
		said = append(said, s)
	}
	if want := "dark=Dark shipped, nord=Nord own shipped, abc=Mine own, bad=bad own broken"; strings.Join(said, ", ") != want {
		t.Errorf("got  %s\nwant %s", strings.Join(said, ", "), want)
	}
	if n := len((Folder{Shipped: f.Shipped}).List()); n != 2 {
		t.Errorf("%d with no folder of the person's", n)
	}
}

func TestParseIsReadBeforeItIsSaved(t *testing.T) {
	f := folder(t, map[string]string{"base": `{"list":[1]}`}, map[string]string{"x": `{"list":[5]}`})
	got, err := f.Parse("x", []byte(`{"extends":"base"}`))
	if err != nil {
		t.Fatal(err)
	}
	same(t, got.JSON, `{"list":[1],"name":"x"}`)
	if err := f.Write("x", []byte(`{"extends":`)); err == nil {
		t.Error("wrote what doesn't parse")
	}
	if err := f.Write("x", []byte(`{"extends":"base"}`)); err != nil {
		t.Fatal(err)
	}
	got, err = f.Read("x")
	if err != nil {
		t.Fatal(err)
	}
	same(t, got.JSON, `{"list":[1],"name":"x"}`)
	left, _ := os.ReadDir(f.Own)
	if len(left) != 1 {
		t.Errorf("left behind: %v", left)
	}
}

// A file written for a newer InOut keeps the keys this one doesn't know, both
// merged and when it's saved.
func TestUnknownKeysAreSaved(t *testing.T) {
	f := folder(t, map[string]string{"base": `{"later":{"a":1}}`}, nil)
	text := "{\n  \"extends\": \"base\",\n  \"later\": {\"b\": [2]}\n}\n"
	if err := f.Write("x", []byte(text)); err != nil {
		t.Fatal(err)
	}
	if data, _ := os.ReadFile(filepath.Join(f.Own, "x.json")); string(data) != text {
		t.Errorf("saved %q", data)
	}
	got, err := f.Read("x")
	if err != nil {
		t.Fatal(err)
	}
	same(t, got.JSON, `{"later":{"a":1,"b":[2]},"name":"x"}`)
	if len(got.Warnings) != 1 || got.Warnings[0].Key != "later" {
		t.Errorf("%+v", got.Warnings)
	}
}

// A dotfiles setup keeps the file as a link, and Write keeps the link.
func TestWriteKeepsALink(t *testing.T) {
	f := folder(t, nil, map[string]string{"x": `{}`})
	real := filepath.Join(t.TempDir(), "real.json")
	if err := os.WriteFile(real, []byte(`{}`), 0o600); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(f.Own, "x.json")
	if err := errors.Join(os.Remove(link), os.Symlink(real, link)); err != nil {
		t.Fatal(err)
	}
	if err := f.Write("x", []byte(`{"list":[1]}`)); err != nil {
		t.Fatal(err)
	}
	if data, _ := os.ReadFile(real); string(data) != `{"list":[1]}` {
		t.Errorf("the linked file has %s", data)
	}
}

// A link to a file that isn't there yet makes that file.
func TestWriteFollowsALinkToNothing(t *testing.T) {
	f := folder(t, nil, map[string]string{"y": `{}`})
	real := filepath.Join(t.TempDir(), "dotfiles", "real.json")
	link := filepath.Join(f.Own, "x.json")
	if err := os.Symlink(real, link); err != nil {
		t.Fatal(err)
	}
	if err := f.Write("x", []byte(`{}`)); err != nil {
		t.Fatal(err)
	}
	if data, err := os.ReadFile(real); string(data) != `{}` {
		t.Errorf("%q %v", data, err)
	}
	if to, err := os.Readlink(link); to != real {
		t.Errorf("the link is to %q %v", to, err)
	}
}

func TestTooBigOrTooDeepIsRefused(t *testing.T) {
	f := folder(t, nil, map[string]string{"x": `{}`})
	big := `{"list":["` + strings.Repeat("a", maxSize) + `"]}`
	deep := strings.Repeat(`{"env":`, 200) + "1" + strings.Repeat("}", 200)
	for _, text := range []string{big, deep} {
		if err := f.Write("x", []byte(text)); err == nil {
			t.Errorf("wrote %.20s", text)
		}
	}
	// Many keys are read in good time.
	var b strings.Builder
	for i := range 60000 {
		fmt.Fprintf(&b, "\"k%d\":1,\n", i)
	}
	start := time.Now()
	if _, err := f.Parse("x", []byte(`{"env":{`+b.String()+`"end":1}}`)); err != nil {
		t.Fatal(err)
	}
	if took := time.Since(start); took > 5*time.Second {
		t.Errorf("60,000 keys took %v", took)
	}
}

func TestKeysWithDots(t *testing.T) {
	f := folder(t, nil, nil)
	got, err := f.Parse("x", []byte("{\"colours.a\":1,\n\"env\":{\n\"C.D\":1}}"))
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Warnings) != 1 || got.Warnings[0].Key != "colours.a" {
		t.Errorf("%+v", got.Warnings)
	}
	if p := got.Problem("env.C.D", ""); p.Line != 3 {
		t.Errorf("%+v", p)
	}
}

func TestProblemIsInTheFileThePersonCanChange(t *testing.T) {
	f := folder(t, map[string]string{"base": `{"name":"Base","env":{"X":1},"colours":{"a":"1"}}`}, nil)
	got, err := f.Parse("x", []byte("{\"extends\":\"base\",\n\"env\":{\"Y\":1},\n\"colours\":5}"))
	if err != nil {
		t.Fatal(err)
	}
	for key, line := range map[string]int{"env": 2, "colours.a": 3, "name": 0} {
		if p := got.Problem(key, ""); p.Line != line || filepath.Base(p.Path) != "x.json" {
			t.Errorf("%s: %+v", key, p)
		}
	}
}

// A Mac's disk finds Nord.json when asked for nord.json.
func TestCaseIsPartOfTheID(t *testing.T) {
	f := folder(t, map[string]string{"nord": `{"name":"Nord"}`}, map[string]string{"Nord": `{"name":"Mine"}`})
	if got, err := f.Read("nord"); err != nil || got.Own || got.Name != "Nord" {
		t.Errorf("%+v %v", got, err)
	}
	if l := f.List(); len(l) != 2 || l[0].Name != "Nord" || l[1].Name != "Mine" {
		t.Errorf("%+v", l)
	}
}

func TestOwnThatIsNotAFolder(t *testing.T) {
	f := folder(t, map[string]string{"nord": `{}`}, nil)
	if err := os.WriteFile(f.Own, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := f.Read("nord"); err != nil {
		t.Error(err)
	}
}

func TestAByteOrderMarkIsLeftOut(t *testing.T) {
	got, err := folder(t, nil, nil).Parse("x", []byte("\ufeff{}"))
	if err != nil || !json.Valid(got.Layers[0].JSON) {
		t.Errorf("%v %+v", err, got.Layers)
	}
}

func FuzzParse(f *testing.F) {
	f.Add([]byte(`{"extends":"base","colours":{"a":1}}`))
	f.Add([]byte("{\"a\":{\"a\":{}}}"))
	f.Fuzz(func(t *testing.T, data []byte) {
		dir := Folder{Shipped: fstest.MapFS{"base.json": {Data: []byte(`{"colours":{"a":{"b":1}}}`)}}}
		if got, err := dir.Parse("x", data); err == nil && !json.Valid(got.JSON) {
			t.Errorf("%q gave %q", data, got.JSON)
		}
	})
}
