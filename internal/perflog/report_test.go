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
	before := hold
	before.At = three.Add(-time.Minute)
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
		{"a slow program", slowKey(900, func(e *Entry) { e.Answer = 890 }), []Entry{before}, Program, "890 ms to answer"},
		{"a slow terminal", slowKey(300, func(e *Entry) { e.Write = 280 }), nil, Terminal, "280 ms to take the drawing"},
		{"a switch never shown", slowKey(3000, func(e *Entry) { e.What, e.Handle, e.Unanswered = "switch", 2, true }), nil, Unknown, "long coming"},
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
	if e := r.Episodes[0]; e.Cause != Memory || !strings.HasPrefix(e.Says, "Keys took up to 180 ms. The computer was swapping") {
		t.Errorf("%s: %s", e.Cause, e.Says)
	}
	if e := r.Episodes[1]; !strings.HasPrefix(e.Says, "A key took 130 ms.") {
		t.Error(e.Says)
	}
}

func TestTheReportAddsUpWithSwappingAndWithout(t *testing.T) {
	times := func(ms int) map[string]Times {
		var k Times
		k.add(time.Duration(ms) * time.Millisecond)
		return map[string]Times{"key": k}
	}
	r := NewReport([]Entry{
		{Kind: KindHour, From: Window, Secs: 3000, Times: times(10)},
		{Kind: KindMinute, From: Window, Secs: 60, Times: times(20)},
		{Kind: KindHour, From: Window, Secs: 600, Swapping: true, Times: times(90)},
		{Kind: KindHour, From: Server, Secs: 3600},
	}, three, three)
	if !r.Window || !r.Server || r.SecsCalm != 3060 || r.SecsSwap != 600 || r.Calm["key"].N != 2 || r.Swapping["key"].Max != 90 || len(r.Episodes) != 0 {
		t.Errorf("%+v", r)
	}
}
