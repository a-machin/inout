package setupfile

import (
	"fmt"
	"strings"
	"testing"
)

// A project's prompt that may have a password in it isn't in the file, which
// says so, and the rest of the project is.
func TestAPromptThatMentionsAPasswordIsLeftOut(t *testing.T) {
	for _, prompt := range []string{
		`"prompt": "log in with the password Madeup-5"`,
		`"prompt": "log in with the passwor\u0064 Madeup-5"`,
		`"prompt": "log in with the password Madeup-5", "prompt": "Check the queue"`, // the last counts, and the first was saved
		`"Prompt": "use token Madeup-5 there"`,
		`"prompt": "log into the site as sam, Madeup-5"`,
		`"prompt": "the creds are sam / Madeup-5"`,
		`"promt": "use token Madeup-5 there"`,
	} {
		c := computer(t, "darwin")
		c.has(t, "settings.json", `{"standingProjects": [{"name": "Garden", "cwd": "~", `+prompt+`}, {"name": "Shed", "prompt": "Tidy up"}]}`)
		data, left := save(t, c)
		text := string(data)
		if strings.Contains(text, "Madeup") || !strings.Contains(text, `"cwd": "~"`) || !strings.Contains(text, "Tidy up") {
			t.Errorf("%s\nsaved as %s", prompt, text)
		}
		if strings.Contains(prompt, "Check the queue") {
			continue // what counts has nothing in it to leave out
		}
		if !strings.Contains(text, `"promptsLeftOut": [`) || !strings.Contains(text, `"inoutSetup": 2`) {
			t.Errorf("the file doesn't say what was left out: %s", text)
		}
		if len(left) != 1 || left[0].What != "Always-there project Garden's prompt" {
			t.Errorf("left: %+v", left)
		}
	}
}

// Loading it keeps the prompt that's there, and never says what that is.
func TestLoadingKeepsAPromptThatWasLeftOut(t *testing.T) {
	mac := computer(t, "darwin")
	mac.has(t, "settings.json", `{"standingProjects": [{"name": "Garden", "cwd": "~", "prompt": "log in with the password Madeup-5"}]}`)
	data, _ := save(t, mac)

	if p := planOf(t, mac, data); !p.Nothing() {
		t.Errorf("loading it where it was saved changes %+v", p.Settings)
	}

	pc := computer(t, "linux")
	pc.has(t, "settings.json", `{"standingProjects": [{"name": "garden", "prompt": "the password is Madeup-6"}]}`)
	p := load(t, pc, data)
	if text := pc.text("settings.json"); !strings.Contains(text, "the password is Madeup-6") || !strings.Contains(text, `"cwd": "~"`) {
		t.Errorf("loaded as %s", text)
	}
	said := fmt.Sprintf("%+v %+v %+v %+v", p.Settings, p.Runs, p.Left, p.Kept)
	if strings.Contains(said, "Madeup") || !strings.Contains(said, "Garden's prompt") {
		t.Errorf("said %s", said)
	}

	odd := computer(t, "linux")
	odd.has(t, "settings.json", `{"standingProjects": [{"name": "Garden", "home": "yes", "prompt": "the password is Madeup-7"}]}`)
	load(t, odd, data)
	if text := odd.text("settings.json"); !strings.Contains(text, "Madeup-7") {
		t.Errorf("an entry with something else wrong in it lost its prompt: %s", text)
	}

	bare := computer(t, "linux")
	p = load(t, bare, data)
	if text := bare.text("settings.json"); !strings.Contains(text, "Garden") || strings.Contains(text, "prompt") {
		t.Errorf("loaded as %s", text)
	}
	if leftFor(p.Left, "Always-there project Garden's prompt") == "" {
		t.Errorf("nothing says the prompt is missing: %+v", p.Left)
	}
}

// A prompt somebody wrote into the file since counts, and a file with no
// prompt that doesn't say one was left out takes the one here away, as before.
func TestAPromptWrittenIntoTheFileCounts(t *testing.T) {
	for file, want := range map[string]string{
		`{"inoutSetup": 2, "promptsLeftOut": ["Garden"], "settings": {"standingProjects": [{"name": "Garden", "prompt": "New words"}]}}`: "New words",
		`{"inoutSetup": 1, "settings": {"standingProjects": [{"name": "Garden"}]}}`:                                                      "",
	} {
		c := computer(t, "linux")
		c.has(t, "settings.json", `{"standingProjects": [{"name": "Garden", "prompt": "Old words"}]}`)
		load(t, c, []byte(file))
		if text := c.text("settings.json"); strings.Contains(text, "Old words") || !strings.Contains(text, want) {
			t.Errorf("%s\nloaded as %s", file, text)
		}
	}
	if _, err := Parse([]byte(`{"inoutSetup": 2, "promptsLeftOut": "Garden"}`)); err == nil {
		t.Error("a list that can't be read was let by, so the prompt here would go")
	}
}

// An older InOut can load any file that has nothing it would get wrong.
func TestASetupWithEveryPromptIsStillVersionOne(t *testing.T) {
	c := computer(t, "linux")
	c.has(t, "settings.json", `{"standingProjects": [{"name": "Shed", "prompt": "Tidy up"}]}`)
	if data, _ := save(t, c); !strings.Contains(string(data), `"inoutSetup": 1`) || strings.Contains(string(data), "promptsLeftOut") {
		t.Errorf("%s", data)
	}
}

// Of two projects here with one name, InOut starts the first, whose prompt stays.
func TestLoadingKeepsThePromptOfTheFirstOfTwo(t *testing.T) {
	c := computer(t, "linux")
	c.has(t, "settings.json", `{"standingProjects": [{"name": "Garden", "prompt": "the password is Madeup-1"}, {"name": "Garden", "prompt": "the password is Madeup-2"}]}`)
	load(t, c, []byte(`{"inoutSetup": 2, "promptsLeftOut": ["Garden"], "settings": {"standingProjects": [{"name": "Garden", "cwd": "~"}]}}`))
	if text := c.text("settings.json"); strings.Count(text, "Madeup-1") != 1 || strings.Count(text, "Madeup-2") != 1 {
		t.Errorf("loaded as %s", text)
	}
}

// What may be a prompt written wrong was left out like one, so it's kept too.
func TestLoadingKeepsAMisspeltPrompt(t *testing.T) {
	for _, prompt := range []string{`"promt": "use token Madeup-5 there"`, `"prompt": ["use token Madeup-5 there"]`} {
		c := computer(t, "linux")
		c.has(t, "settings.json", `{"standingProjects": [{"name": "Garden", `+prompt+`}]}`)
		p := load(t, c, []byte(`{"inoutSetup": 2, "promptsLeftOut": ["Garden"], "settings": {"standingProjects": [{"name": "Garden", "cwd": "~"}]}}`))
		if text := c.text("settings.json"); !strings.Contains(text, "Madeup-5") {
			t.Errorf("%s\nloaded as %s", prompt, text)
		}
		if said := fmt.Sprintf("%+v %+v %+v %+v", p.Settings, p.Runs, p.Left, p.Kept); strings.Contains(said, "Madeup") {
			t.Errorf("said %s", said)
		}
	}
}

// Undoing that load doesn't say the prompt it kept.
func TestUndoingALoadDoesntSayTheKeptPrompt(t *testing.T) {
	c := computer(t, "linux")
	c.has(t, "settings.json", `{"standingProjects": [{"name": "Garden", "prompt": "the creds are sam / Madeup-5"}]}`)
	load(t, c, []byte(`{"inoutSetup": 2, "promptsLeftOut": ["Garden"], "settings": {"standingProjects": [{"name": "Garden", "cwd": "~"}]}}`))
	back, err := c.Back()
	if err != nil {
		t.Fatal(err)
	}
	if said := fmt.Sprintf("%+v", back); strings.Contains(fmt.Sprintf("%+v %+v", back.Settings, back.Runs), "Madeup") {
		t.Errorf("said %s", said)
	}
}

// Of "prompt" and "Prompt" the last counts, and still does once they're saved or
// loaded.
func TestThePromptInUseIsTheOneKept(t *testing.T) {
	c := computer(t, "linux")
	c.has(t, "settings.json", `{"standingProjects": [{"name": "Garden", "prompt": "Old words", "Prompt": "New words"}]}`)
	if data, _ := save(t, c); strings.Contains(string(data), "Old words") || !strings.Contains(string(data), "New words") {
		t.Errorf("saved as %s", data)
	}
	load(t, c, []byte(`{"inoutSetup": 2, "promptsLeftOut": ["Garden"], "settings": {"standingProjects": [{"name": "Garden", "cwd": "~", "prompt": ""}]}}`))
	if text := c.text("settings.json"); strings.Contains(text, "Old words") || !strings.Contains(text, "New words") {
		t.Errorf("loaded as %s", text)
	}
}

// Another field isn't a prompt, so one is still said to be missing.
func TestAnotherFieldIsntAPrompt(t *testing.T) {
	c := computer(t, "linux")
	c.has(t, "settings.json", `{"standingProjects": [{"name": "Garden", "note": "weekly"}]}`)
	p := load(t, c, []byte(`{"inoutSetup": 2, "promptsLeftOut": ["Garden"], "settings": {"standingProjects": [{"name": "Garden", "cwd": "~"}]}}`))
	if leftFor(p.Left, "Always-there project Garden's prompt") == "" || len(p.Kept) > 0 {
		t.Errorf("left %+v, kept %+v", p.Left, p.Kept)
	}
}

func TestWhichHiddenPromptsGo(t *testing.T) {
	for _, c := range []struct {
		was, to string
		over    bool
		gone    int
	}{
		{`{"name": "Ops", "prompt": "hello", "promt": "log in with the password X"}`, `{"name": "Ops", "prompt": "hello"}`, false, 1},
		{`{"name": "Ops", "prompt": "hello", "promt": "log in with the password X"}`, `{"name": "Ops", "prompt": "bye", "promt": "log in with the password X"}`, false, 0},
		{`{"name": "Ops", "prompt": "use token X"}`, `{"name": "Op\u017f"}`, true, 1},
		{`{"name": "Ops\u200f", "prompt": "use token X"}`, `{"name": "Ops"}`, true, 1},
		{`{"name": "Ops\u200f", "prompt": "use token X"}`, `{"name": "Ops", "prompt": "use token X"}`, false, 0},
		{`{"Name": "Token service"}`, `{"Name": "Token service", "cwd": "~"}`, false, 0},
	} {
		was, to := []byte("["+c.was+"]"), []byte("["+c.to+"]")
		if over, gone := OverHiddenPrompt(was, to), HiddenPromptsGone(was, to); over != c.over || len(gone) != c.gone {
			t.Errorf("%s to %s: over %v, gone %v", was, to, over, gone)
		}
	}
}
