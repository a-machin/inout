package unseen

import (
	"math/rand/v2"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"
	"unicode"
	"unicode/utf8"
)

// How each of these is written has a character in it that doesn't show.
func TestLanguagesAndEmojiAreLeftAlone(t *testing.T) {
	for what, s := range map[string]string{
		"Persian":               "\u0645\u06cc\u200c\u062e\u0648\u0627\u0647\u0645",
		"Persian after Latin":   "API\u200c\u0647\u0627",
		"Persian after a quote": "\u00ab\u0639\u0644\u06cc\u00bb\u200c\u0647\u0627",
		"a Persian initial":     "\u0647\u200d.\u0634",
		"many Persian words":    strings.Repeat("\u0645\u06cc\u200c\u0634\u0648\u062f ", 6),
		"Malayalam":             "\u0d28\u0d4d\u200d",
		"Hindi":                 "\u0915\u094d\u200d\u0937",
		"Bengali":               "\u09b0\u200d\u09cd\u09af\u09be\u09ae",
		"Kannada":               "\u0cb0\u200d\u0ccd\u0caf",
		"Khmer":                 "\u1781\u17d2\u1789\u17bb\u17c6\u200b\u1785\u1784\u17cb",
		"an Arabic number":      "\u06dd\u0661",
		"Chinese":               "\u845b \u300c\u6599\u7406\u300d \U0002ebf0\U000323b0",
		"a joined emoji":        "\U0001f468\u200d\U0001f373 \u2764\ufe0f\u200d\U0001f525 \U0001f469\U0001f3fd\u200d\U0001f680",
		"a keycap":              "1\ufe0f\u20e3",
		"a sign":                "\u203c\ufe0f \u2139\ufe0f \u303d\ufe0f",
		"flags":                 "\U0001f1f3\U0001f1ff \U0001f3f4\U000e0067\U000e0062\U000e0065\U000e006e\U000e0067\U000e007f \U0001f3f3\ufe0f\u200d\U0001f308",
		"a newer emoji":         "\U0001fae9",
		"an icon from a font":   "\uf121",
		"text and emoji":        "\u2764 \u2764\ufe0f \u26a1\ufe0e \u26a1 \u00a9\ufe0f",
		"a family":              "\U0001f468\u200d\U0001f469\u200d\U0001f467\u200d\U0001f466",
		"a kiss, with skin":     "\U0001f469\U0001f3fd\u200d\u2764\ufe0f\u200d\U0001f48b\u200d\U0001f468\U0001f3fd",
		"holding hands":         "\U0001f9d1\U0001f3fb\u200d\U0001f91d\u200d\U0001f9d1\U0001f3ff",
		"running away":          "\U0001f3c3\U0001f3fd\u200d\u2640\ufe0f\u200d\u27a1\ufe0f \U0001f468\u200d\U0001f9af\u200d\u27a1\ufe0f",
		"an eye in a bubble":    "\U0001f441\ufe0f\u200d\U0001f5e8\ufe0f",
		"a polar bear":          "\U0001f43b\u200d\u2744\ufe0f",
		"a trans flag":          "\U0001f3f3\ufe0f\u200d\u26a7\ufe0f",
		"Persian with slashes":  strings.Repeat("\u0645\u06cc\u200c\u0634\u0648\u062f/", 6),
		"Hindi before a space":  "\u0928\u094d\u200d \u0915",
		"a pirate":              "\U0001f3f4\u200d\u2620\ufe0f",
		"a newer pair":          "\U0001faf1\U0001f3fb\u200d\U0001faf2\U0001f3fc",
		"a Persian number":      "\u06f2\u06f0\u200c\u0627\u0645",
		"Sinhala":               "\u0dc1\u0dca\u200d\u0dbb\u0dd3",
		"Mongolian":             "\u182e\u1823\u1829\u182d\u1823\u182f \u1820\u180b \u182f\u180e\u1820",
		"Thai":                  "\u0e44\u0e17\u0e22\u200b\u0e14\u0e35",
		"a file's name":         "Shot at 10.30\u202fAM.png, 5\u00a0kg, \u6771\u3000\u4eac",
		"a Windows line":        "one\r\ntwo",
		"a tree of folders":     "shop\n\u251c\u2500\u2500 till\n\u2502\u00a0\u00a0 \u251c\u2500\u2500 a\n\u2502\u00a0\u00a0 \u2502\u00a0\u00a0 \u2514\u2500\u2500 b",
		"Japanese paragraphs":   "\u4e00\u884c\u76ee\u3002\n\u3000\u4e8c\u884c\u76ee\u3002",
		"Chinese paragraphs":    "\u3000\u3000\u7b2c\u4e00\u6bb5\u3002\r\n\u3000\u3000\u7b2c\u4e8c\u6bb5\u3002",
		"Telugu at an end":      "\u0c2b\u0c4b\u0c28\u0c4d\u200c \u0c2b\u0c4b\u0c28\u0c4d\u200c.",
		"a Khmer sign":          "\u1794\u200c\u17ca\u17b8",
		"a terminal's pictures": "\U0001cc21\U0001cd00",
		"a date in Arabic":      "\u0661\u0664\u0664\u0666 \u0647\u200d \u0661\u0664\u0664\u0666 \u0647\u200d",
		"Persian on a quote":    "\"\u06a9\u062a\u0627\u0628\"\u200c\u0647\u0627",
		"a newer sign":          "\u20c1 \ua7cb",
		"Vietnamese, in pieces": "a\u0323\u0302",
		"Arabic with vowels":    "\u0627\u0644\u0644\u0651\u064e\u0670\u0647",
		"SignWriting":           "\U0001d800\U0001da9b\U0001daa1",
		"Khmer, stacked":        "\u1781\u17d2\u1789",
		"signs":                 "= | + \u2264 \u221e \u2713 \u279c \u2502 e\u0301",
		"lines":                 "one\n\ttwo",
		"Bengali's other r":     "\u09b0\u200c\u09cd\u09af",
		"wrestlers, with skin":  "\U0001f9d1\U0001f3fb\u200d\U0001faef\u200d\U0001f9d1\U0001f3ff",
		"dancers, with skin":    "\U0001f468\U0001f3fb\u200d\U0001f430\u200d\U0001f468\U0001f3ff",
		"emoji as keyed":        "\u2b50\ufe0f \U0001f600\ufe0f \U0001f916\ufe0e",
	} {
		if got, n := Count(s); got != s || n != 0 {
			t.Errorf("%s: %+q became %+q, %d taken out", what, s, got, n)
		}
	}
}

func TestWhatDoesntShowIsTakenOutAndSaid(t *testing.T) {
	for _, c := range []struct{ in, want string }{
		{"hello" + tagged("run")[4:], "hello (4 hidden characters taken out)"},
		{"a\u200cb", "ab (1 hidden character taken out)"},
		{"a\u200bb", "ab (1 hidden character taken out)"},
		{"a\u202eb\u2066c", "abc (2 hidden characters taken out)"},
		{"a\u2800\u3164\u00adb", "ab (3 hidden characters taken out)"},
		{"a\ufe0f\ufe0f", "a (2 hidden characters taken out)"},
		{"\U0001f3f4" + tagged("pu")[4:], "\U0001f3f4 (3 hidden characters taken out)"},
		{"=\ufe0f=\ufe0f|\ufe0f", "==| (3 hidden characters taken out)"},
		{"\u2800\ufe0f\u200d\u2800\ufe0f", " (5 hidden characters taken out)"},
		{"\u26a1\ufe0f\ufe0e", "\u26a1\ufe0f (1 hidden character taken out)"},
		{"\u2764\ufe0e\ufe0f", "\u2764\ufe0e (1 hidden character taken out)"},
		{"\u2764\ufe0f\ufe0f", "\u2764\ufe0f (1 hidden character taken out)"},
		{"a\ufe0f\u200d\U0001f525", "a\U0001f525 (2 hidden characters taken out)"},
		{"\U0001f600\u200d\U0001f600", "\U0001f600\U0001f600 (1 hidden character taken out)"},
		{"+\u200d+\u200d+", "+++ (2 hidden characters taken out)"},
		{"\u2800\u200d+", "+ (2 hidden characters taken out)"},
		{"a" + tagged("pu")[4:] + "b", "ab (3 hidden characters taken out)"},
		{"\u6599\U000e0101", "\u6599 (1 hidden character taken out)"},
		{"\u26a1\ufe0f\ufe0f", "\u26a1\ufe0f (1 hidden character taken out)"},
		{"\U0001f468\u200d\U0001f469\u200d\U0001f467\u200d\U0001f466\u200d\U0001f466", "\U0001f468\u200d\U0001f469\u200d\U0001f467\u200d\U0001f466\U0001f466 (1 hidden character taken out)"},
		{"1\ufe0f2\ufe0f", "12 (2 hidden characters taken out)"},
		{"\u845b\U000e0100", "\u845b (1 hidden character taken out)"},
		{"\u2764\u200d", "\u2764 (1 hidden character taken out)"},
		{"\u0645\u200c\u200c\u200d\u0645", "\u0645\u0645 (3 hidden characters taken out)"},
		{"\u0645\u200d", "\u0645 (1 hidden character taken out)"},
		{"a\u2003\u2009\u00a0b\u2028c", "a   b\nc (4 hidden characters taken out)"},
		{"a\x9bb\x1b[c", "a (2 hidden characters taken out)"},
		{"All fine.\x1b]0;SECRET\x07 Thanks.", "All fine. Thanks. (11 hidden characters taken out)"},
		{"a\x1b_SECRET\x1b\\b", "ab (10 hidden characters taken out)"},
		{"a\x1bPSECRET\x1b\\b", "ab (10 hidden characters taken out)"},
		{"a\x1b]0;SECRET", "a (10 hidden characters taken out)"}, // with no end
		{"a\rb", "a b"},
		{"a\x1b[2Jb", "ab"},
		{"\x1b(Bdone\x1b7\x1b=", "done"},
		{"a \u00a0b\u00a0\u3000c", "a  b\u00a0 c (2 hidden characters taken out)"},
		{"\x1b[1;31mred\x1b[0m", "red"}, // nor do these, which have no words
		{"\u0645\u200c\u0645\u200c\u0645\u200c\u0645\u200c\u0645", "\u0645\u200c\u0645\u200c\u0645\u200c\u0645\u0645 (1 hidden character taken out)"},
		{"\u0915\u200c\u0915\u200c\u0915", "\u0915\u0915\u0915 (2 hidden characters taken out)"},
		{"\u0645\u200d\u062d", "\u0645\u062d (1 hidden character taken out)"},
		{strings.Repeat("\u1820\u180b", 5), strings.Repeat("\u1820\u180b", 3) + "\u1820\u1820 (2 hidden characters taken out)"},
		{"a\u2d7fb", "ab (1 hidden character taken out)"},
		{"```\nx\u200b\n```", "```\nx\n```\n\n(1 hidden character taken out)"},
		{"a\ufffcb", "ab (1 hidden character taken out)"},
		{"a\U0001da9b\U0001daa1", "a (2 hidden characters taken out)"},
		{"\U0001d800\U0001da9b\U0001da9b\U0001da9b", "\U0001d800\U0001da9b (2 hidden characters taken out)"},
		{"a\U0001bc9d\u17d2\U00013447", "a (3 hidden characters taken out)"},
		{"\u1781\u17d2\u17d2", "\u1781\u17d2 (1 hidden character taken out)"},
		{"a" + strings.Repeat("\u0336\u0338", 4), "a\u0336\u0338\u0336\u0338 (4 hidden characters taken out)"},
		{"\u2588\u200b\u0301", "\u2588 (2 hidden characters taken out)"},
		{"\u0627\u200d.", "\u0627. (1 hidden character taken out)"},
		{"a\x00b", "ab (1 hidden character taken out)"},
		{"", ""},
	} {
		got := Said(c.in)
		if got != c.want {
			t.Errorf("%+q gave %+q, want %+q", c.in, got, c.want)
		}
		if again := Said(got); again != got {
			t.Errorf("%+q changed again, to %+q", got, again)
		}
		if out := Out(c.in); strings.Contains(out, "taken out") || !strings.HasPrefix(c.want, out) {
			t.Errorf("%+q alone is %+q", c.in, out)
		}
	}
}

// invisible are the characters a message could be spelled out with.
func invisible() []rune {
	out := []rune{0xad, 0x34f, 0x61c, 0x115f, 0x1160, 0x17b4, 0x2800, 0x3164, 0xffa0, 0xfeff, 0xfff9, 0x1d159, 0x1d173, 0xe0001, 0xe0068, 0xe01ef}
	for _, span := range [][2]rune{{0x180b, 0x180f}, {0x200b, 0x200f}, {0x202a, 0x202e}, {0x2060, 0x206f}, {0xfe00, 0xfe0f}} {
		for r := span[0]; r <= span[1]; r++ {
			out = append(out, r)
		}
	}
	return out
}

func hides(r rune) bool { return slices.Contains(invisible(), r) }

// Whatever character they follow, at most two stay after it, which only emoji have:
// what makes one of it, and a joiner to the next.
func TestNoCharacterCarriesMore(t *testing.T) {
	marks := invisible()
	carriers := 0
	for c := rune(0x20); c <= 0x1ffff; c++ {
		if !shows(c) {
			continue
		}
		var b strings.Builder
		for _, m := range marks {
			b.WriteRune(c)
			b.WriteRune(m)
			b.WriteRune(m)
			b.WriteRune(0xfe0f)
			b.WriteRune(m)
		}
		most, run, stay := 0, 0, 0
		for _, r := range Out(b.String()) {
			if run++; !hides(r) {
				run = 0
			} else {
				stay++
			}
			most = max(most, run)
		}
		if most > 2 {
			t.Fatalf("%U carries %d", c, most)
		}
		if stay > 0 {
			carriers++
			if !unicode.Is(emoji, c) && !newEmoji(c) && !unicode.In(c, unspaced...) && !unicode.In(c, cursive...) && !unicode.In(c, stacked...) {
				t.Errorf("%U keeps %d after it", c, stay)
			}
		}
	}
	if carriers == 0 {
		t.Error("nothing keeps any, not even emoji")
	}
}

// A message spelled out between the letters of ordinary words doesn't get through.
func TestNothingIsSpelledOutInWords(t *testing.T) {
	for _, m := range invisible() {
		s := strings.Repeat("a"+string(m)+"="+string(m)+"1"+string(m)+"|", 50)
		if got, n := Count(s); got != strings.Repeat("a=1|", 50) || n != 150 {
			t.Errorf("%U: %d taken out, left %+q", m, n, got[:20])
		}
	}
}

func FuzzOutTwiceIsTheSame(f *testing.F) {
	for _, m := range invisible() {
		f.Add("\u094d\u2764\u1781\u2800\ufe0f1\u27641\u00bb\u0645\u200d\u200b\u0645\u094d\ufe0f\u0645\u200d\u2800" + string(m))
		f.Add("\u0645" + string(m) + "\u2764\ufe0f" + string(m) + "\U0001f525 \u0915\u094d" + string(m) + "\u00a0" + string(m) + "\u00a0\u1781" + string(m) + "\u1785")
	}
	f.Fuzz(func(t *testing.T, s string) {
		once, n := Count(s)
		if twice, more := Count(once); twice != once || more != 0 {
			t.Errorf("%+q became %+q, then %+q", s, once, twice)
		}
		if !utf8.ValidString(once) {
			t.Errorf("%+q became %+q, which isn't UTF-8", s, once)
		}
		odd := 0
		replace(s, func(rune) string { return "" }, func() { odd++ })
		if swapped := Replace(s, func(rune) string { return "" }); swapped != once || strings.Count(Replace(s, func(rune) string { return "\x00" }), "\x00")+odd != n {
			t.Errorf("Replace leaves something else than Out of %+q", s)
		}
	})
}

// Long odd text takes as long for each character as short text does.
func TestLongOddTextIsQuick(t *testing.T) {
	for _, piece := range []string{"\u200d", "\ufe0f", "\U0001f3f4\U000e0067", "\u2764\ufe0f\u200d", "\u0645\u200c", "\U000e0041", "\u00a0", "\u1781\u200b"} {
		s := strings.Repeat(piece, 4<<20/len(piece))
		began := time.Now()
		Count(s)
		if took := time.Since(began); took > 5*time.Second {
			t.Errorf("4 MB of %+q took %s", piece, took)
		}
	}
}

// The same, over many mixes of what matters.
func TestASecondPassChangesNothing(t *testing.T) {
	from := append(invisible(), []rune("a1=| .\n\u00a0\u2003\u00bb\u20e3\u0645\u06cc\u0915\u094d\u09b0\u09cd\u1781\u17d2\u0e44\u182e\u6599\u2764\u26a1\u2640\u27a1\U0001f468\U0001f469\U0001f3fd\U0001f3f4\U0001f525\U0001f600\U0001fae9\u200c\u200c\u200d\u200d\u200d\u200b\ufe0f\ufe0f\u0336\u0301\u0301\u2588\u0647\"\U0001da9b\U0001d800")...)
	rnd := rand.New(rand.NewPCG(1, 2))
	for range 200000 {
		s := make([]rune, 1+rnd.IntN(10))
		for i := range s {
			s[i] = from[rnd.IntN(len(from))]
		}
		once, _ := Count(string(s))
		if twice, more := Count(once); twice != once || more != 0 {
			t.Fatalf("%+q became %+q, then %+q", string(s), once, twice)
		}
	}
}

// What's refused counts whatever would be changed, a colour too.
func TestHiddenIsZeroOnlyWhenNothingWouldChange(t *testing.T) {
	for s, want := range map[string]int{"a b": 0, "\u2b50\ufe0f": 0, "a\u200bb": 1, "\x1b[31mred": 1, "a\u2003b": 1, "a\rb": 1} {
		if got := Hidden(s); got != want {
			t.Errorf("%+q has %d, want %d", s, got, want)
		}
	}
}

// The user's words among others' stay as they are, wherever and however often they
// come, and what's round them doesn't.
func TestTheUsersWordsAreLeftAlone(t *testing.T) {
	const own = "my\u200bwords"
	for in, want := range map[string]string{
		own:                                    own,
		"a\u200bb " + own + " c\u200bd " + own: "ab " + own + " cd " + own + " (2 hidden characters taken out)",
		"other\u200bwords":                     "otherwords (1 hidden character taken out)",
		own + "\u200b" + own:                   own + own + " (1 hidden character taken out)",
		own + " e\u200bf":                      own + " e\u200bf", // typed too, and the shorter is in it
	} {
		if got := SaidBut(in, "", "words", own, own+" e\u200bf"); got != want {
			t.Errorf("%+q became %+q, want %+q", in, got, want)
		}
	}
}

// A refusal says what to take out, and where, as whoever wrote it can't see it.
func TestFirstSaysWhereItIs(t *testing.T) {
	for s, want := range map[string]string{
		"plain \u2b50\ufe0f":           "",
		"rm -r build\u200b x":          `U+200B on line 1, after "rm -r build"`,
		"\u200b/clear":                 "U+200B at the start of line 1",
		"one\ntwo\x1b[31m red":         `a terminal code on line 2, after "two"`,
		"yes\r":                        `a return on line 1, after "yes"`,
		"a\u2028b":                     `an unusual line break, U+2028 on line 1, after "a"`,
		"a\n\u2003b":                   "an unusual space, U+2003 at the start of line 2",
		"a\xffb":                       `a byte that isn't text on line 1, after "a"`,
		"0123456789012345678901\u200b": `U+200B on line 1, after "23456789012345678901"`,
	} {
		if got := First(s); got != want {
			t.Errorf("%+q: %q, want %q", s, got, want)
		}
	}
}

// A secret is found whatever is hidden in it, and one that's found only because of what
// was hidden goes too.
func TestThroughTakesWhatIsHidden(t *testing.T) {
	take := func(s string) string {
		return regexp.MustCompile(`maple\d+|\bzebra\b|tin\x{2003}a`).ReplaceAllString(s, "[gone]")
	}
	for in, want := range map[string]string{
		"a maple77 b":                    "a [gone] b",
		"a ma\u200cple77 b":              "a [gone] b",
		"a ma\x1b[1mple77 b":             "a [gone] b",
		"a mapl\u200be7\u200b7 b":        "a [gone] b",
		"no secret\u200b here":           "no secret\u200b here",
		"\u00e9 maple77":                 "\u00e9 [gone]",
		"x\u200bzebra=maple77":           "[gone]",
		"Data tin\u2003a ma\u200cple7 a": "[gone]",
		// Hidden only as it's written, and the same words are further on.
		"tin\u2003a\nma\u200cple7\nis a\nthe tin\n": "[gone]\n[gone]\nis a\nthe tin\n",
		// Both hide it, and its words are further on.
		"\u200bnotes\ntin\u2003a maple77\nis a\n": "notes\n[gone]\nis a\n",
		// Each hides another copy of one.
		"x\u200bzebra\nma\u200cple7 xzebra\n":      "x[gone]\n[gone] xzebra\n",
		"  zebra\u200bs ma\u200cple7 b\r\nthe end": "  [gone]\r\nthe end",
		"a\u2028b ma\u200cple7\nc":                 "a b [gone]\nc",
		"maple77\n\x1b]0;build\nand on":            "[gone]\n\nand on",
		"ma\u200cple77\r\nand on":                  "[gone]\r\nand on",
		"zebra\u200bs and ma\u200cple77 b":         "[gone]",
	} {
		if got := Through(in, "[gone]", take); got != want {
			t.Errorf("%+q left %+q, want %+q", in, got, want)
		}
	}
}

// What's sure to show is never changed, so a text of that needn't be looked through.
func TestAllSeenIsSeen(t *testing.T) {
	for r := rune(0); r <= 0x3000; r++ {
		if s := "a" + string(r) + "b"; allSeen(s) && Out(s) != s {
			t.Errorf("%U is changed", r)
		}
	}
}

// What the user types is kept with all that doesn't show, but for what a terminal acts on.
func TestAlikeIsHowNamesLook(t *testing.T) {
	for _, same := range [][2]string{{"Egg timer", " egg\u00a0 timer"}, {"Admin", "Admin\u200f"}, {"\u3000Foo", "foo"}, {"\u2b50 Ideas", "\u2b50\ufe0f ideas"}} {
		if !Alike(same[0], same[1]) {
			t.Errorf("%+q and %+q look the same", same[0], same[1])
		}
	}
	if Alike("Eggtimer", "Egg timer") {
		t.Error("a space shows")
	}
	names := []string{"Egg timer", "egg  timer", "Shed\u200f"}
	for want, at := range map[string]int{"Egg  timer": 1, "egg\u00a0timer": 0, "shed": 2, "Garden": -1} {
		if got := IndexAlike(len(names), func(i int) string { return names[i] }, want); got != at {
			t.Errorf("%+q is at %d, want %d", want, got, at)
		}
	}
}

func TestTypedKeepsWhatWasTyped(t *testing.T) {
	const words = "\u0645\u06cc\u200c\u062e\u0648\u0627\u0647\u0645 \U0001f469\u200d\U0001f467 10\u00a0km a  b \u05d0\u200f(1) odd\u200bone so\u00adft"
	for in, want := range map[string]string{
		words:                          words,
		" \n" + words + "\t\r\n":       words,
		"\u3000\u3000\u4f60\n\tnext":   "\u3000\u3000\u4f60\n\tnext",
		"one\r\ntwo\rthree":            "one\ntwo\nthree",
		"bell\a\x1b[2J \u009b\x00rest": "bell[2J rest",
		" \u200b\u200f ":               "",
		"\u00a0":                       "",
	} {
		got := Typed(in)
		if got != want {
			t.Errorf("%+q became %+q, want %+q", in, got, want)
		}
		if again := Typed(got); again != got {
			t.Errorf("%+q became %+q the second time", got, again)
		}
	}
	for in, want := range map[string]string{
		words:                        words,
		"one  \n\n\t two\u2028three": "one two three",
		"a\tb":                       "a b",
	} {
		if got := TypedLine(in); got != want || TypedLine(got) != got {
			t.Errorf("on one line %+q became %+q, want %+q", in, got, want)
		}
	}
	if got := OnOneLine(" \u200d\n"); got != " \u200d " {
		t.Errorf("to go in beside the rest it's %+q", got)
	}
}
