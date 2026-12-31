package perflog

import (
	"strings"
	"testing"
	"time"
)

var three = time.Date(2026, 12, 23, 15, 0, 0, 0, time.UTC)

func calmMac() *Mac { return &Mac{Load: 4, Cores: 10, Free: 50, Pressure: "ok", SwapUsed: 14000} }

func slowKey(ms float64, set func(*Entry)) Entry {
	e := Entry{At: three, From: Window, Kind: KindSlow, What: "key", Ms: ms, Measured: true, CPU: 5, Mac: calmMac()}
	set(&e)
	return e
}

func TestCausesAreToldApart(t *testing.T) {
	swapping, busy := calmMac(), calmMac()
	swapping.In, swapping.Out = 40, 12
	busy.Load = 45
	hold := Entry{At: three.Add(-10 * time.Millisecond), From: Server, Kind: KindSlow, What: "lock", Name: "server.(*Tabs).save", Ms: 170, Mac: calmMac()}
	stuck := hold
	stuck.What, stuck.Name, stuck.Measured, stuck.Mac = "message", "show", true, swapping
	some := calmMac()
	some.In = 5
	quiet := Entry{At: three.Add(30 * time.Second), From: Server, Kind: KindMinute, Secs: 60}
	full := quiet
	full.Times = map[string]Times{"screen": {N: 40, Max: 700}, "call": {N: 1, Max: 9000}}
	call, short := hold, hold
	call.What, call.Name, call.Ms = "call", "send-tab", 1500
	short.Ms = 60
	reading := Entry{At: three, From: Window, Kind: KindSlow, What: "update", Name: "app.serverMsg", Ms: 180, Measured: true, CPU: 170, Mac: calmMac()}
	before := hold
	before.At = three.Add(-time.Minute)
	late := func(who string, ms, load float64) Entry {
		mac := calmMac()
		mac.Load, mac.Cores = load, 11
		return Entry{At: three.Add(-10 * time.Millisecond), From: who, Kind: KindSlow, What: "late", Ms: ms, Mac: mac}
	}
	for _, c := range []struct {
		name  string
		key   Entry
		also  []Entry
		cause Cause
		says  string
	}{
		{"a slow server", slowKey(200, func(e *Entry) { e.Answer = 190 }), []Entry{hold}, TheServer, "server.(*Tabs).save held a lock, 170 ms"},
		{"a slow drawing", slowKey(200, func(e *Entry) { e.Draw, e.CPU = 180, 190 }), nil, InOut, "drawing"},
		{"handling that waits for a file", slowKey(200, func(e *Entry) { e.Handle, e.CPU = 180, 2 }), nil, InOut, "such as a file"},
		{"a swapping computer", slowKey(200, func(e *Entry) { e.Handle, e.Draw, e.Mac = 80, 90, swapping }), nil, Memory, "40 MB a second in and 12 out"},
		{"a server kept waiting by swapping", slowKey(200, func(e *Entry) { e.Answer, e.Mac = 190, swapping }), []Entry{stuck}, Memory, "server was slow"},
		{"InOut working while it swaps", slowKey(200, func(e *Entry) { e.Draw, e.CPU, e.Mac = 180, 190, swapping }), nil, InOut, "working it out"},
		{"a busy computer", slowKey(200, func(e *Entry) { e.Draw, e.Mac = 180, busy }), nil, MacBusy, "load of 45 on 10 cores"},
		{"a slow program", slowKey(900, func(e *Entry) { e.Answer = 890 }), []Entry{before}, Program, "no answer from the program in the tab for 890 ms"},
		{"a slow program on an ordinary evening", slowKey(900, func(e *Entry) { e.Answer, e.Mac = 890, some }), []Entry{quiet}, Program, "while the computer was swapping, 5 MB"},
		{"a slow program on a computer in trouble", slowKey(900, func(e *Entry) { e.Answer, e.Mac = 890, swapping }), []Entry{quiet}, Memory, "no answer from the program in the tab for 890 ms"},
		{"a slow terminal on an ordinary evening", slowKey(300, func(e *Entry) { e.Write, e.Mac = 280, some }), nil, Terminal, "while the computer was swapping"},
		{"a quiet server, which writes nothing for an hour", slowKey(900, func(e *Entry) { e.Answer = 890 }), nil, Program, "nothing slow in InOut's server or window, so perhaps the program or the program that holds the tab"},
		{"a slow server past its few lines", slowKey(900, func(e *Entry) { e.Answer = 890 }), []Entry{full}, TheServer, "a tab's screen took up to 700 ms"},
		{"a call of someone else's", slowKey(900, func(e *Entry) { e.Answer = 890 }), []Entry{call}, Program, "no answer from the program in the tab for 890 ms"},
		{"a server slow for a little of it", slowKey(900, func(e *Entry) { e.Answer = 890 }), []Entry{short}, Program, "no answer from the program in the tab for 890 ms"},
		{"an answer the window was too busy to take", slowKey(200, func(e *Entry) { e.Answer = 190 }), []Entry{quiet, reading}, InOut, "handling app.serverMsg"},
		{"a server that was kept from running", slowKey(1500, func(e *Entry) { e.Answer = 1490 }), []Entry{late(Server, 500, 4)}, TheServer, "InOut's server was kept from running for at least 500 ms of it"},
		{"the same on a computer with a lot to do", slowKey(1500, func(e *Entry) { e.Answer = 1490 }), []Entry{late(Server, 1400, 29)}, TheServer, "at least 1.4 s of it, while the computer was busy"},
		{"the same on a computer in trouble", slowKey(1500, func(e *Entry) { e.Answer = 1490 }), []Entry{late(Server, 1400, 48)}, MacBusy, "kept from running"},
		{"a server kept from running for a little of it", slowKey(9000, func(e *Entry) { e.Answer = 8990 }), []Entry{late(Server, 500, 4)}, Program, "9.0 s"},
		{"keys in a row with nothing back", slowKey(2000, func(e *Entry) { e.What, e.Answer, e.More = "several", 1990, 12 }), []Entry{quiet}, Program, "while 12 more came"},
		{"a slow terminal", slowKey(300, func(e *Entry) { e.Write = 280 }), nil, Terminal, "280 ms to take the drawing"},
		{"a switch never shown", slowKey(3000, func(e *Entry) { e.What, e.Handle, e.CutShort = "switch", 2, true }), []Entry{quiet}, Unknown, "3.0 s coming, though the log has nothing slow from InOut's server. It was cut short by the next input"},
		{"one in a log from before", slowKey(3000, func(e *Entry) { e.What, e.Handle, e.Unanswered = "switch", 2, true }), []Entry{quiet}, Unknown, "It was cut short by the next input"},
	} {
		t.Run(c.name, func(t *testing.T) {
			r := NewReport(append(c.also, c.key), three.Add(-time.Hour), three.Add(time.Hour))
			e := r.Episodes[len(r.Episodes)-1]
			if e.Cause != c.cause || !strings.Contains(e.Says, c.says) {
				t.Errorf("%s: %s", e.Cause, e.Says)
			}
		})
	}
}

// What held a key up can have ended just before the time asked about.
func TestWhatIsJustOutsideStillExplains(t *testing.T) {
	key := slowKey(200, func(e *Entry) { e.Answer = 190 })
	held := Entry{At: three.Add(-20 * time.Millisecond), From: Server, Kind: KindSlow, What: "lock", Name: "server.x", Ms: 170, Mac: calmMac()}
	r := NewReport([]Entry{held, key}, three.Add(-10*time.Millisecond), three.Add(time.Hour))
	if len(r.Episodes) != 1 || len(r.Episodes[0].Moments) != 1 || r.Episodes[0].Cause != TheServer {
		t.Errorf("%+v", r.Episodes)
	}
}

func TestSlowMomentsCloseTogetherAreOne(t *testing.T) {
	swapping := calmMac()
	swapping.In = 40
	at := func(m int, ms float64, mac *Mac) Entry {
		return slowKey(ms, func(e *Entry) { e.At, e.Handle, e.Mac = three.Add(time.Duration(m)*time.Minute), ms, mac })
	}
	list := []Entry{at(2, 120, swapping), at(3, 180, swapping), {At: three.Add(3 * time.Minute), From: Server, Kind: KindSlow, What: "send", Name: "tabs", Ms: 9000, Mac: calmMac()}, at(4, 110, swapping), at(20, 130, calmMac())}
	r := NewReport(list, three, three.Add(time.Hour))
	if len(r.Episodes) != 2 || len(r.Episodes[0].Moments) != 4 {
		t.Fatalf("%+v", r.Episodes)
	}
	if e := r.Episodes[0]; e.Cause != Memory || !strings.HasPrefix(e.Says, "Keys took up to 180 ms. InOut was kept waiting while the computer was swapping") {
		t.Errorf("%s: %s", e.Cause, e.Says)
	}
	if e := r.Episodes[1]; !strings.HasPrefix(e.Says, "A key took 130 ms.") {
		t.Error(e.Says)
	}
}

// Until its hour's line is written a minute counts by itself, and after that
// it's in the hour's.
func TestAMinuteIsntCountedTwice(t *testing.T) {
	k := Times{N: 5, Sum: 50, Max: 10}
	at := func(m int, kind string, secs float64) Entry {
		return Entry{At: three.Add(time.Duration(m) * time.Minute), Start: three, From: Window, Kind: kind, Secs: secs, Times: map[string]Times{"key": k}, Sent: map[string]Count{"terminal": {2, 100}}}
	}
	r := NewReport([]Entry{at(10, KindMinute, 60), at(60, KindHour, 3600), at(70, KindMinute, 60)}, three, three.Add(2*time.Hour))
	if r.Calm["key"].N != 10 || r.SecsCalm != 3660 || r.Sent[Window]["terminal"].Bytes != 200 || !r.FiguresFrom.Equal(three) || !r.FiguresTo.Equal(three.Add(70*time.Minute)) {
		t.Errorf("%+v", r)
	}
}

func TestTheReportAddsUpWithSwappingAndWithout(t *testing.T) {
	times := func(ms int) map[string]Times {
		var k Times
		k.add(time.Duration(ms) * time.Millisecond)
		return map[string]Times{"key": k}
	}
	r := NewReport([]Entry{
		{At: three, Start: three.Add(-time.Hour), Kind: KindHour, From: Window, Secs: 3000, Times: times(10)},
		{At: three.Add(time.Minute), Kind: KindMinute, From: Window, Secs: 60, Times: times(20)},
		{At: three, Start: three.Add(-time.Hour), Kind: KindHour, From: Window, Secs: 600, Swapping: true, Times: times(90)},
		{At: three, Start: three.Add(-time.Hour), Kind: KindHour, From: Server, Secs: 3600},
	}, three.Add(-time.Hour), three.Add(time.Hour))
	if !r.Window || !r.Server || r.SecsCalm != 3060 || r.SecsSwap != 600 || r.Calm["key"].N != 2 || r.Swapping["key"].Max != 90 || len(r.Episodes) != 0 {
		t.Errorf("%+v", r)
	}
}

// While the terminal isn't reading the window can't draw, so all that waits
// for the window is put down to the terminal: also a key whose answer had
// come, and what the server couldn't send as the window took nothing.
func TestWhatATerminalThatIsntReadingHoldsUp(t *testing.T) {
	stuck := Entry{At: three, From: Window, PID: 7, Kind: KindSlow, What: "write", Ms: 12000, Mac: calmMac()}
	at := func(who, what string, pid int, ms float64) Entry {
		return Entry{At: three.Add(5 * time.Millisecond), From: who, PID: pid, Kind: KindSlow, What: what, Name: "screen", Ms: ms, Mac: calmMac()}
	}
	answer, hold := at(Window, "key", 7, 12010), at(Window, "key", 7, 12010)
	answer.Answer, hold.Hold = 12000, 12000
	quick := at(Window, "key", 7, 900) // the program's own time, with the terminal slow for a little of it
	quick.Answer = 890
	short := stuck
	short.Ms = 60
	reading := at(Window, "update", 7, 11900)
	reading.Measured, reading.CPU = true, 11800
	swapping := calmMac()
	swapping.In, swapping.Out = 40, 20
	trouble := stuck
	trouble.Mac = swapping
	two := []Entry{stuck, stuck, stuck}
	for i := range two {
		two[i].Ms = 300
		two[i].At = three.Add(time.Duration(i-2) * 320 * time.Millisecond)
	}
	for _, c := range []struct {
		name  string
		e     Entry
		also  []Entry
		cause Cause
		says  string
	}{
		{"the write itself", stuck, nil, Terminal, "the terminal wasn't reading what InOut drew for 12.0 s"},
		{"the write itself on a computer in trouble", trouble, nil, Memory, "the terminal wasn't reading"},
		{"a message", at(Window, "waited", 7, 10000), []Entry{stuck}, Terminal, "the terminal wasn't reading"},
		{"a message that came near the end of it", at(Window, "waited", 7, 150), []Entry{stuck}, Terminal, "the terminal wasn't reading"},
		{"a message over three writes in a row", at(Window, "waited", 7, 940), two, Terminal, "the terminal wasn't reading"},
		{"a message to another window", at(Window, "waited", 8, 10000), []Entry{stuck}, Unknown, "nothing in the log"},
		{"a message slow for longer than the write", at(Window, "waited", 7, 900), []Entry{short}, Unknown, "nothing in the log"},
		{"a message with the window at work for longer", at(Window, "waited", 7, 12000), []Entry{{At: three, From: Window, PID: 7, Kind: KindSlow, What: "write", Ms: 7000, Mac: calmMac()}, reading}, InOut, "working it out"},
		{"a key whose answer had come", answer, []Entry{stuck}, Terminal, "the terminal wasn't reading"},
		{"a key the server was slow with too", answer, []Entry{stuck, at(Server, "send", 1, 11990)}, Terminal, "the terminal wasn't reading"},
		{"a key waiting to be drawn", hold, []Entry{stuck}, Terminal, "the terminal wasn't reading"},
		{"a key the program was slow with", quick, []Entry{short}, Program, "no answer from the program in the tab for 890 ms"},
		{"the server sending to that window", at(Server, "send", 1, 11990), []Entry{stuck}, Terminal, "a window's terminal wasn't reading"},
		{"a tab's screen on its way there", at(Server, "screen", 1, 11990), []Entry{stuck}, Terminal, "a window's terminal wasn't reading"},
		{"a lock in the server", at(Server, "lock", 1, 11990), []Entry{stuck}, TheServer, "held a lock"},
		{"a message with another window at work", at(Window, "waited", 7, 12000), []Entry{{At: three, From: Window, PID: 7, Kind: KindSlow, What: "write", Ms: 7000, Mac: calmMac()}, func() Entry { e := reading; e.PID = 8; return e }()}, Terminal, "the terminal wasn't reading"},
		{"a message with only another window at work", at(Window, "waited", 7, 12000), []Entry{func() Entry { e := reading; e.PID = 8; return e }()}, Unknown, "nothing in the log"},
		{"a slow program as another window's terminal is stuck", func() Entry { e := quick; e.PID = 8; return e }(), []Entry{stuck, at(Server, "send", 1, 11990)}, Program, "no answer from the program"},
		{"a slow program in the minute after the terminal was stuck", func() Entry { e := quick; e.At = three.Add(20 * time.Second); return e }(), []Entry{stuck, at(Server, "send", 1, 11990), at(Server, "screen", 1, 11991),
			{At: three.Add(40 * time.Second), From: Server, PID: 1, Kind: KindMinute, Secs: 60, Times: map[string]Times{"send": {N: 9, Max: 11990}, "screen": {N: 9, Max: 11991}}}}, Program, "no answer from the program"},
	} {
		t.Run(c.name, func(t *testing.T) {
			list := append(c.also[:len(c.also):len(c.also)], c.e)
			r := NewReport(list, three.Add(-time.Hour), three.Add(time.Hour))
			var got Moment
			for _, e := range r.Episodes {
				for _, m := range e.Moments {
					if m.What == c.e.What && m.PID == c.e.PID && m.Ms == c.e.Ms {
						got = m
					}
				}
			}
			if got.Cause != c.cause || !strings.Contains(got.Why, c.says) {
				t.Errorf("%s: %s", got.Cause, got.Why)
			}
		})
	}
}

// The two seconds a slow moment is written with can have been swapping when
// its minute, on the whole, wasn't.
func TestAWaitIsMovedFromTheFiguresItIsIn(t *testing.T) {
	swapping := calmMac()
	swapping.In = 40
	e := slowKey(12000, func(e *Entry) { e.What, e.Name, e.Answer, e.Mac = "nothing", "click", 11990, swapping })
	held := Entry{At: three, From: Server, Kind: KindSlow, What: "lock", Name: "x", Ms: 11000, Mac: calmMac()}
	var took Times
	took.add(12 * time.Second)
	minute := Entry{At: three.Add(time.Second), From: Window, Kind: KindMinute, Secs: 60, Times: map[string]Times{"nothing": took}}
	r := NewReport([]Entry{held, e, minute}, three.Add(-time.Hour), three.Add(time.Hour))
	if r.Calm["click"].N != 1 || r.Calm["nothing"].N != 0 || r.Swapping["click"].N != 0 {
		t.Errorf("%+v, swapping %+v", r.Calm, r.Swapping)
	}
}

func TestAStuckTerminalIsSaidWithNoKeyPressed(t *testing.T) {
	stuck := Entry{At: three, From: Window, PID: 7, Kind: KindSlow, What: "write", Ms: 43000, Mac: calmMac()}
	r := NewReport([]Entry{stuck}, three.Add(-time.Hour), three.Add(time.Hour))
	want := "No slow key or click was noted, but InOut was kept from drawing. The terminal wasn't reading what InOut drew for 43.0 s."
	if len(r.Episodes) != 1 || r.Episodes[0].Cause != Terminal || r.Episodes[0].Says != want {
		t.Errorf("%+v", r.Episodes)
	}
}

// A stall of the terminal's is what was felt most, though the letters typed in
// it leave no slow key: they're taken when it's over.
func TestAStuckTerminalIsSaidBesideSlowKeys(t *testing.T) {
	stuck := Entry{At: three.Add(30 * time.Second), From: Window, PID: 7, Kind: KindSlow, What: "write", Ms: 20000, Mac: calmMac()}
	blip := stuck
	blip.Ms = 200
	key := slowKey(3000, func(e *Entry) { e.PID, e.Answer = 7, 2990 })
	held := slowKey(20100, func(e *Entry) { e.At, e.PID, e.Write = three.Add(30*time.Second), 7, 20000 })
	start := Entry{At: three.Add(-20 * time.Second), From: Window, PID: 7, Kind: KindSlow, What: "open", Ms: 6400, Blank: 200, Steps: []Step{{Name: "Starting InOut", Ms: 6300}}, Mac: calmMac()}
	frozen := func(after time.Duration, ms float64) Entry {
		return Entry{At: three.Add(after), From: Server, PID: 1, Kind: KindSlow, What: "late", Ms: ms, Mac: calmMac()}
	}
	quick := slowKey(1500, func(e *Entry) { e.PID, e.Answer = 7, 1490 })
	other := Entry{At: three.Add(-30 * time.Second), From: Server, PID: 1, Kind: KindSlow, What: "lock", Name: "server.x", Ms: 90000, Mac: calmMac()}
	for _, c := range []struct {
		name   string
		list   []Entry
		starts string
		cause  Cause
	}{
		{"beside a slow start", []Entry{start, stuck}, "InOut couldn't draw for 20.0 s, opening InOut took 6.4 s. The terminal wasn't reading what InOut drew for 20.0 s.", Terminal},
		{"by itself", []Entry{stuck}, "No slow key or click was noted, but InOut was kept from drawing. The terminal wasn't reading what InOut drew for 20.0 s.", Terminal},
		{"beside a longer wait behind the scenes", []Entry{other, stuck}, "No slow key or click was noted, but InOut couldn't draw for 20.0 s.", TheServer},
		{"a frozen server a key tells of", []Entry{frozen(-10*time.Millisecond, 1100), quick}, "A key took 1.5 s. InOut's server was kept from running for at least 1.1 s of it.", TheServer},
		{"a frozen server longer than the one a key tells of", []Entry{frozen(-10*time.Millisecond, 1100), quick, frozen(20*time.Second, 2500)}, "InOut's server stood still for at least 2.5 s, a key took 1.5 s.", Unknown},
		{"a frozen server by itself", []Entry{frozen(0, 2500)}, "No slow key or click was noted, but InOut's server stood still for at least 2.5 s.", Unknown},
		{"a frozen server and a stall beside a slow key", []Entry{key, frozen(10*time.Second, 2500), stuck}, "InOut couldn't draw for 20.0 s, a key took 3.0 s, InOut's server stood still for at least 2.5 s.", Terminal},
		{"beside a shorter wait", []Entry{key, stuck}, "InOut couldn't draw for 20.0 s, a key took 3.0 s. The terminal wasn't reading what InOut drew for 20.0 s.", Terminal},
		{"with a slow key that tells of it", []Entry{stuck, held}, "A key took 20.1 s. The terminal took 20.0 s to take the drawing.", Terminal},
		{"too short to feel", []Entry{key, blip}, "A key took 3.0 s. There was no answer", Program},
		{"twice", []Entry{key, stuck, func() Entry { e := stuck; e.At, e.Ms = three.Add(50*time.Second), 9000; return e }()}, "InOut couldn't draw for up to 20.0 s, a key took 3.0 s.", Terminal},
	} {
		r := NewReport(c.list, three.Add(-time.Hour), three.Add(time.Hour))
		if len(r.Episodes) != 1 || r.Episodes[0].Cause != c.cause || !strings.HasPrefix(r.Episodes[0].Says, c.starts) {
			t.Errorf("%s: %+v", c.name, r.Episodes)
		}
	}
}

func TestARunSaysWhatItWasOf(t *testing.T) {
	for want, set := range map[string]func(*Entry){
		"A run of 48 keys took 3.0 s.":     func(e *Entry) { e.Keys = 48 },
		"A run of 48 scrolls took 3.0 s.":  func(e *Entry) { e.Wheels = 48 },
		"A run of 3 clicks took 3.0 s.":    func(e *Entry) { e.Clicks = 3 },
		"Typing or scrolling took 3.0 s. ": func(e *Entry) { e.Keys, e.Wheels = 3, 2 },
		"Typing or scrolling took 3.0 s.":  func(e *Entry) {}, // a log from before it was counted
	} {
		r := NewReport([]Entry{slowKey(3000, func(e *Entry) {
			e.What, e.Answer = "several", 2990
			set(e)
			e.More = max(e.Keys+e.Wheels+e.Clicks-1, 1)
		})}, three.Add(-time.Hour), three.Add(time.Hour))
		if !strings.HasPrefix(r.Episodes[0].Says, want) {
			t.Errorf("want %q: %s", want, r.Episodes[0].Says)
		}
	}
}

func TestASlowProgramSaysWhatSortOfTab(t *testing.T) {
	for tab, want := range map[string]string{
		"claude": "there was no answer from Claude for 890 ms", "codex": "there was no answer from Codex for 890 ms", "shell": "there was no answer from the shell in the tab, or what it runs, for 890 ms",
		"other": "there was no answer from the program in the tab for 890 ms", "": "there was no answer from the program in the tab for 890 ms",
	} {
		r := NewReport([]Entry{slowKey(900, func(e *Entry) { e.Answer, e.Tab = 890, tab })}, three.Add(-time.Hour), three.Add(time.Hour))
		if m := r.Episodes[0].Moments[0]; m.Cause != Program || !strings.HasPrefix(m.Why, want) {
			t.Errorf("%q: %s: %s", tab, m.Cause, m.Why)
		}
	}
}

// A click or a scroll with nothing new after it is one the program most
// likely ignored, so it's kept apart. With something of InOut's slow at the
// time it's a wait like any other.
func TestWhatAProgramShowedNothingNewForIsKeptApart(t *testing.T) {
	ignored := slowKey(12100, func(e *Entry) { e.What, e.Name, e.Answer, e.PID = "nothing", "click", 12080, 7 })
	busy := ignored
	busy.Mac = calmMac()
	busy.Mac.Load = 48
	run := slowKey(3200, func(e *Entry) {
		e.What, e.Name, e.Answer, e.More, e.Wheels, e.PID = "nothing", "several", 3190, 47, 48, 7
	})
	drawn := slowKey(12000, func(e *Entry) { e.What, e.Name, e.Answer, e.Write = "nothing", "click", 1100, 10900 })
	at := func(who, what string, ms float64) Entry {
		return Entry{At: three.Add(-5 * time.Millisecond), From: who, PID: 7, Kind: KindSlow, What: what, Name: "x", Ms: ms, Mac: calmMac()}
	}
	minute := Entry{At: three.Add(time.Second), From: Window, PID: 7, Kind: KindMinute, Secs: 60, Times: map[string]Times{}}
	for _, c := range []struct {
		name  string
		e     Entry
		also  []Entry
		cause Cause // "" when it's kept apart
	}{
		{"a click", ignored, nil, ""},
		{"a click on a busy computer", busy, nil, ""},
		{"a run of scrolling", run, nil, ""},
		{"a click with the server slow", ignored, []Entry{at(Server, "lock", 11000)}, TheServer},
		{"a click with the window slow", ignored, []Entry{at(Window, "update", 11000)}, InOut},
		{"a run with the terminal not reading", run, []Entry{at(Window, "write", 3000)}, Terminal},
		{"a click whose drawing the terminal took long over", drawn, nil, Terminal},
	} {
		t.Run(c.name, func(t *testing.T) {
			var took Times
			took.add(time.Duration(c.e.Ms) * time.Millisecond)
			m := minute
			m.Times = map[string]Times{"nothing": took}
			r := NewReport(append(c.also, c.e, m), three.Add(-time.Hour), three.Add(time.Hour))
			var waits []Moment
			for _, e := range r.Episodes {
				for _, m := range e.Moments {
					if m.Ms == c.e.Ms {
						waits = append(waits, m)
					}
				}
			}
			if c.cause == "" {
				if len(waits) != 0 || len(r.Nothing) != 1 || r.Calm["nothing"].N != 1 || r.Calm[c.e.Name].N != 0 || !strings.HasPrefix(r.Nothing[0].Why, "the program showed nothing new for") {
					t.Errorf("%+v, apart %+v, figures %+v", waits, r.Nothing, r.Calm)
				}
				return
			}
			if len(waits) != 1 || len(r.Nothing) != 0 || waits[0].What != c.e.Name || waits[0].Name != "" || waits[0].Cause != c.cause || r.Calm["nothing"].N != 0 || r.Calm[c.e.Name].N != 1 {
				t.Errorf("%+v, apart %+v, figures %+v", waits, r.Nothing, r.Calm)
			}
		})
	}
}
