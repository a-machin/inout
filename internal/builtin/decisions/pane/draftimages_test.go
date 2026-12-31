package pane

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/AaronMachin/inout/internal/builtin/decisions/images"
)

// imageRig is one decision, a data folder and two pictures to drop on it.
type imageRig struct {
	t         *testing.T
	snap      Snapshot
	d         Decision
	data      string
	one, two  string
	draft     string
	draftPics string
}

func newImageRig(t *testing.T) *imageRig {
	t.Helper()
	r := &imageRig{t: t, data: t.TempDir()}
	dir := t.TempDir()
	r.snap = panelSnap(noPick, func(d *Decision) { d.Session, d.Folder = "A", dir })
	r.d = r.snap.Overlay.Groups[0].Decisions[0]
	src := t.TempDir()
	r.one, r.two = filepath.Join(src, "one.png"), filepath.Join(src, "two.jpg")
	for p, b := range map[string]string{r.one: "first", r.two: "second"} {
		if err := os.WriteFile(p, []byte(b), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	r.draft = filepath.Join(dir, r.d.ID+".draft.json")
	r.draftPics = filepath.Join(dir, r.d.ID+".draft-images")
	return r
}

// strip and float are each program started afresh, as after a restart.
func (r *imageRig) strip() (tea.Model, *acts) {
	a := &acts{}
	var m tea.Model = New(Config{Strip: true, Act: a.act, Data: r.data})
	m = stripStep(m, tea.WindowSizeMsg{Width: 100, Height: 20})
	m = stripStep(m, Snapshot{Tab: r.snap.Overlay.Groups[0].Tab, Session: "A", Decisions: []Decision{r.d}})
	return stripStep(m, tea.FocusMsg{}), a
}

func (r *imageRig) float() (tea.Model, *acts) {
	m, a := inPanel(r.t, r.snap)
	o := m.(OverlayModel)
	o.data = r.data
	return o.loadPanelDrafts(), a
}

func (r *imageRig) pics() []string {
	es, _ := os.ReadDir(r.draftPics)
	var out []string
	for _, e := range es {
		b, _ := os.ReadFile(filepath.Join(r.draftPics, e.Name()))
		out = append(out, e.Name()+"="+string(b))
	}
	return out
}

// has is whether f shows text with its images, each file there to be read.
func (r *imageRig) has(where string, f field, text string, want ...string) {
	r.t.Helper()
	if f.text() != text || len(f.images) != len(want) {
		r.t.Fatalf("%s: %q with %v", where, f.text(), f.images)
	}
	for i, p := range f.images {
		if b, err := os.ReadFile(p); err != nil || string(b) != want[i] || filepath.Dir(p) != images.Dir(r.data) {
			r.t.Errorf("%s: image %d is %q, %v at %s", where, i+1, b, err, p)
		}
	}
}

func TestPastedImagesSurviveARestart(t *testing.T) {
	for _, from := range []string{"strip", "float"} {
		// The images folder is swept after 30 days, and a draft can be older.
		for _, swept := range []bool{false, true} {
			r := newImageRig(t)
			if from == "strip" {
				m, _ := r.strip()
				m = press(t, m, "t", "a")
				m = stripStep(m, tea.PasteMsg{Content: r.one})
				m = press(t, m, "b")
				stripStep(m, tea.PasteMsg{Content: r.two})
			} else {
				m, _ := r.float()
				m, _ = ovPress(t, m, "t", "a")
				m, _ = m.Update(tea.PasteMsg{Content: r.one})
				m, _ = ovPress(t, m, "b")
				m.Update(tea.PasteMsg{Content: r.two})
			}
			eq(t, "files", r.pics(), []string{"ask-1.png=first", "ask-2.jpg=second"})
			if swept {
				os.RemoveAll(images.Dir(r.data))
			}
			s, _ := r.strip()
			r.has(from+" to strip", s.(Model).openField(askKey(r.d)), "a[Image #1]b[Image #2]", "first", "second")
			o, _ := r.float()
			r.has(from+" to float", o.(OverlayModel).openField("ask"), "a[Image #1]b[Image #2]", "first", "second")
			if len(o.(OverlayModel).drafts) != 1 || len(o.(OverlayModel).boxes) != 1 {
				t.Errorf("more than the one box: %v", o.(OverlayModel).drafts)
			}
		}
	}
}

// What is sent names a file that outlives the draft's copies.
func TestSendingLeavesClaudeTheImageAndNoDraft(t *testing.T) {
	for _, from := range []string{"strip", "float"} {
		r := newImageRig(t)
		m, _ := r.strip()
		m = press(t, m, "t")
		stripStep(m, tea.PasteMsg{Content: r.one})
		os.RemoveAll(images.Dir(r.data))
		var a *acts
		if from == "strip" {
			m, a = r.strip()
			m = press(t, m, "t")
			stripStep(m, key("enter"))
		} else {
			m, a = r.float()
			ovPress(t, m, "t", "enter")
		}
		act, ok := lastOf(a, "ask")
		path := strings.TrimSuffix(strings.TrimPrefix(act.Text, "[Image #1: "), "]")
		if b, err := os.ReadFile(path); !ok || err != nil || string(b) != "first" {
			t.Errorf("%s: sent %q: %v", from, act.Text, err)
		}
		for _, p := range []string{r.draft, r.draftPics} {
			if _, err := os.Stat(p); !os.IsNotExist(err) {
				t.Errorf("%s: %s is still there", from, filepath.Base(p))
			}
		}
	}
}

func TestEmptyingABoxDeletesOnlyItsImages(t *testing.T) {
	r := newImageRig(t)
	m, _ := r.strip()
	m = press(t, m, "t")
	m = stripStep(m, tea.PasteMsg{Content: r.one})
	m = press(t, m, "esc", "4")
	m = stripStep(m, tea.PasteMsg{Content: r.two})
	eq(t, "both", r.pics(), []string{"answer-1.jpg=second", "ask-1.png=first"})
	m = stripStep(m, key("ctrl+u"))
	eq(t, "one left", r.pics(), []string{"ask-1.png=first"})
	s, _ := r.strip()
	r.has("the other", s.(Model).openField(askKey(r.d)), "[Image #1]", "first")
}

// An image taken in the other view shows in one that is already open, and one
// sent there goes from it.
func TestImagesMoveBetweenOpenViews(t *testing.T) {
	r := newImageRig(t)
	s, _ := r.strip()
	o, _ := r.float()
	s = press(t, s, "t")
	s = stripStep(s, tea.PasteMsg{Content: r.one})
	o, _ = o.Update(tea.FocusMsg{})
	r.has("float", o.(OverlayModel).openField("ask"), "[Image #1]", "first")
	o, _ = ovPress(t, o, "t", "enter")
	s = stripStep(s, tea.FocusMsg{})
	r.has("strip after the send", s.(Model).openField(askKey(r.d)), "")
}

// The file is still text by field name, so an older reader takes the text and
// this one takes an older file.
func TestTheDraftFileStaysReadable(t *testing.T) {
	r := newImageRig(t)
	if err := os.WriteFile(r.draft, []byte(`{"ask":"old [Image #1]"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	m, _ := r.strip()
	r.has("an old file", m.(Model).openField(askKey(r.d)), "old [Image #1]")
	m = press(t, m, "4")
	stripStep(m, tea.PasteMsg{Content: r.one})
	b, _ := os.ReadFile(r.draft)
	var fields map[string]string
	if err := json.Unmarshal(b, &fields); err != nil || fields["ask"] != "old [Image #1]" || fields["answer"] != "[Image #1]" {
		t.Errorf("%v %v", fields, err)
	}
	// An older program that clears the text knows nothing of the images.
	delete(fields, "answer")
	b, _ = json.Marshal(fields)
	os.WriteFile(r.draft, b, 0o600)
	n, _ := r.strip()
	r.has("cleared by an old one", n.(Model).openField(answerKey(r.d)), "")
	eq(t, "files", r.pics(), []string(nil))
	// With nothing else typed the draft goes too, or its row would say so.
	os.WriteFile(r.draft, []byte(`{"images:ask":"{}"}`), 0o600)
	r.strip()
	if _, err := os.Stat(r.draft); !os.IsNotExist(err) {
		t.Error("a draft of nothing is left")
	}
}

// An older program can show another image as the same label.
func TestAListForOtherTextIsNotUsed(t *testing.T) {
	r := newImageRig(t)
	m, _ := r.strip()
	m = press(t, m, "t", "a")
	stripStep(m, tea.PasteMsg{Content: r.one})
	fields, _ := readDrafts(r.draft)
	fields["ask"] = "[Image #1]"
	saveDraft(r.draft, fields)
	n, _ := r.strip()
	r.has("changed by an old one", n.(Model).openField(askKey(r.d)), "[Image #1]")
}

// What the disk refused stays in the box, whatever the draft there says.
func TestAnUnsavedBoxIsNotReplaced(t *testing.T) {
	for _, from := range []string{"strip", "float"} {
		r := newImageRig(t)
		var m tea.Model
		if from == "strip" {
			m, _ = r.strip()
		} else {
			m, _ = r.float()
		}
		m, _ = m.Update(key("t"))
		m, _ = m.Update(key("a"))
		os.Chmod(r.d.Folder, 0o500)
		t.Cleanup(func() { os.Chmod(r.d.Folder, 0o700) })
		m, _ = m.Update(tea.PasteMsg{Content: r.one})
		m, _ = m.Update(key("b"))
		m, _ = m.Update(tea.FocusMsg{})
		box := func() field {
			if o, ok := m.(OverlayModel); ok {
				return o.openField("ask")
			}
			return m.(Model).openField(askKey(r.d))
		}
		r.has(from, box(), "a[Image #1]b", "first")
		os.Chmod(r.d.Folder, 0o700)
		m, _ = m.Update(key("c"))
		s, _ := r.strip()
		r.has(from+" once it can be saved", s.(Model).openField(askKey(r.d)), "a[Image #1]bc", "first")
	}
}

// A label left from a draft that kept no images never gets a new one's.
func TestANewImageTakesAFreeNumber(t *testing.T) {
	r := newImageRig(t)
	os.WriteFile(r.draft, []byte(`{"ask":"old [Image #1] "}`), 0o600)
	m, _ := r.strip()
	m = press(t, m, "t")
	stripStep(m, tea.PasteMsg{Content: r.one})
	n, _ := r.strip()
	f := n.(Model).openField(askKey(r.d))
	if got := f.sendText(); len(f.images) != 2 || got != "old [Image #1] [Image #2: "+f.images[1]+"]" {
		t.Errorf("%q with %v", got, f.images)
	}
}

// A name in the file never reaches outside the two images folders.
func TestADraftCannotNameAFileElsewhere(t *testing.T) {
	r := newImageRig(t)
	os.WriteFile(r.draft, []byte(`{"ask":"[Image #1]","images:ask":"{\"text\":\"[Image #1]\",\"images\":[{\"file\":\"../../secret.png\",\"name\":\"../../out.png\"}]}"}`), 0o600)
	m, _ := r.strip()
	f := m.(Model).openField(askKey(r.d))
	if len(f.images) != 1 || f.images[0] != filepath.Join(images.Dir(r.data), "out.png") {
		t.Errorf("%v", f.images)
	}
}
