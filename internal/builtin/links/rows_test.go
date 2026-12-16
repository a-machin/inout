package links

import (
	"fmt"
	"testing"
	"time"

	"github.com/AaronMachin/inout/internal/linkscan"
)

func TestOrderPinnedFirstThenNewest(t *testing.T) {
	base := time.Date(2026, 12, 15, 9, 0, 0, 0, time.UTC)
	es := []entry{
		{Text: "https://a.example", Kind: linkscan.Web, Seen: base.Add(1 * time.Minute)},
		{Text: "https://b.example", Kind: linkscan.Web, Seen: base.Add(3 * time.Minute)},
		{Text: "https://c.example", Kind: linkscan.Web, Seen: base, Pinned: base.Add(time.Hour)},
		{Text: "https://d.example", Kind: linkscan.Web, Seen: base.Add(5 * time.Minute), Pinned: base.Add(2 * time.Hour)},
		{Text: "https://e.example", Kind: linkscan.Web, Seen: base.Add(2 * time.Minute)},
	}
	var got []string
	for _, e := range order(es) {
		got = append(got, e.Text)
	}
	want := []string{"https://d.example", "https://c.example", "https://b.example", "https://e.example", "https://a.example"}
	if fmt.Sprint(got) != fmt.Sprint(want) {
		t.Fatalf("order %v, want %v", got, want)
	}
}

func TestOrderCapsAt500(t *testing.T) {
	base := time.Date(2026, 12, 15, 9, 0, 0, 0, time.UTC)
	var es []entry
	for i := range 600 {
		es = append(es, entry{Text: fmt.Sprintf("https://x.example/%d", i), Kind: linkscan.Web, Seen: base.Add(time.Duration(i) * time.Second)})
	}
	got := order(es)
	if len(got) != 500 {
		t.Fatalf("%d rows, want 500", len(got))
	}
	if got[0].Text != "https://x.example/599" || got[499].Text != "https://x.example/100" {
		t.Fatalf("kept %s to %s, want the newest 500", got[0].Text, got[499].Text)
	}
}

func TestEntryID(t *testing.T) {
	if id := (entry{Text: "a/b.go", Line: 12}).id(); id != "a/b.go#12" {
		t.Errorf("id %q", id)
	}
	if id := (entry{Text: "https://a.example"}).id(); id != "https://a.example" {
		t.Errorf("id %q", id)
	}
}
