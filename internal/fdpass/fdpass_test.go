package fdpass

import (
	"errors"
	"io"
	"net"
	"os"
	"path/filepath"
	"syscall"
	"testing"
	"time"

	"golang.org/x/sys/unix"

	"github.com/AaronMachin/inout/internal/proc"
)

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func pair(t *testing.T) (a, b *net.UnixConn) {
	t.Helper()
	a, b, err := Pair()
	must(t, err)
	t.Cleanup(func() { a.Close(); b.Close() })
	return a, b
}

// socket is both ends of a connection made to a socket, as a session's is.
func socket(t *testing.T) (mine, its net.Conn) {
	t.Helper()
	dir, err := os.MkdirTemp("", "fd") // short enough for a socket's path
	must(t, err)
	t.Cleanup(func() { os.RemoveAll(dir) })
	ln, err := net.Listen("unix", filepath.Join(dir, "s"))
	must(t, err)
	defer ln.Close()
	mine, err = net.Dial("unix", filepath.Join(dir, "s"))
	must(t, err)
	its, err = ln.Accept()
	must(t, err)
	t.Cleanup(func() { mine.Close(); its.Close() })
	return mine, its
}

func says(t *testing.T, from, to net.Conn, what string) {
	t.Helper()
	_, err := from.Write([]byte(what))
	must(t, err)
	got := make([]byte, len(what))
	to.SetReadDeadline(time.Now().Add(20 * time.Second))
	if _, err := io.ReadFull(to, got); err != nil || string(got) != what {
		t.Fatalf("read %q, %v; want %q", got, err, what)
	}
}

// A connection that was passed is the same one: it says what the one that was
// sent would, and still says which program is at its other end.
func TestAPassedConnectionIsTheSameOne(t *testing.T) {
	a, b := pair(t)
	mine, its := socket(t)
	line, far := pair(t)
	must(t, Send(a, its, line))
	got, err := Receive(b, 2)
	must(t, err)
	defer got[0].Close()
	defer got[1].Close()
	its.Close()
	says(t, mine, got[0], "to the first")
	says(t, got[1], far, "from the second")
	if pid := proc.Peer(got[0]); pid != os.Getpid() {
		t.Errorf("the program at its other end is %d, not %d", pid, os.Getpid())
	}
}

// Each send is received on its own, however many have been sent, and what is
// written between them stays in its place.
func TestSendsArentRunTogether(t *testing.T) {
	a, b := pair(t)
	var far []net.Conn
	for range 20 {
		line, end := pair(t)
		must(t, Send(a, line))
		far = append(far, end)
	}
	for i := range far {
		got, err := Receive(b, 1)
		must(t, err)
		says(t, got[0], far[i], "x")
		got[0].Close()
	}
}

func TestTheOtherEndGoing(t *testing.T) {
	a, b := pair(t)
	a.Close()
	if _, err := Receive(b, 1); !errors.Is(err, io.EOF) {
		t.Errorf("got %v", err)
	}
	_, b = pair(t)
	ended := make(chan error, 1)
	go func() { _, err := Receive(b, 1); ended <- err }()
	b.Close()
	select {
	case err := <-ended:
		if err == nil {
			t.Error("it received something")
		}
	case <-time.After(20 * time.Second):
		t.Fatal("it's still waiting")
	}
}

// More than was asked for is lost, and none of it is left open. None is no error.
func TestAnotherNumberOfConnections(t *testing.T) {
	a, b := pair(t)
	must(t, Send(a))
	if got, err := Receive(b, 1); err != nil || len(got) != 0 {
		t.Errorf("none came as %d, %v", len(got), err)
	}
	x, y := pair(t)
	before := open(t)
	must(t, Send(a, x, y))
	if got, err := Receive(b, 1); !errors.Is(err, ErrLost) {
		t.Errorf("2 were taken as %d, %v", len(got), err)
	}
	if after := open(t); after != before {
		t.Errorf("%d files open, %d before", after, before)
	}
	if err := Send(a, struct{ net.Conn }{}); err == nil {
		t.Error("one with no file was sent")
	}
}

func open(t *testing.T) int {
	t.Helper()
	n := 0
	for fd := range 256 {
		if _, err := unix.FcntlInt(uintptr(fd), unix.F_GETFD, 0); err == nil {
			n++
		}
	}
	return n
}

// None of it is passed on to a program this one starts, which could speak for
// the session.
func TestAProgramStartedHasNoneOfThem(t *testing.T) {
	a, b := pair(t)
	line, _ := pair(t)
	must(t, Send(a, line))
	got, err := Receive(b, 1)
	must(t, err)
	defer got[0].Close()
	for _, c := range []net.Conn{a, b, line, got[0]} {
		raw, err := c.(syscall.Conn).SyscallConn()
		must(t, err)
		raw.Control(func(fd uintptr) {
			if flags, err := unix.FcntlInt(fd, unix.F_GETFD, 0); err != nil || flags&unix.FD_CLOEXEC == 0 {
				t.Errorf("file %d would be passed on (%v)", fd, err)
			}
		})
	}
}

// Connections there's no room for are lost, and those after them aren't: the two
// programs can go on. A Mac gives one error under a small limit and another under a
// larger, so there are both.
func TestNoRoomForOne(t *testing.T) {
	a, b := pair(t)
	x, y := pair(t)
	var was syscall.Rlimit
	must(t, syscall.Getrlimit(syscall.RLIMIT_NOFILE, &was))
	defer syscall.Setrlimit(syscall.RLIMIT_NOFILE, &was)
	for more := 4; more < 100; more++ {
		room := more % 3 // that many files can be opened, and it needs 3
		few := was
		few.Cur = uint64(open(t) + more)
		must(t, syscall.Setrlimit(syscall.RLIMIT_NOFILE, &few))
		must(t, Send(a, x, y))
		var full []int
		for {
			fd, err := unix.Dup(0)
			if err != nil {
				break
			}
			full = append(full, fd)
		}
		for _, fd := range full[:room] {
			unix.Close(fd)
		}
		b.SetReadDeadline(time.Now().Add(20 * time.Second))
		got, err := Receive(b, 2)
		for _, fd := range full[room:] {
			unix.Close(fd)
		}
		must(t, syscall.Setrlimit(syscall.RLIMIT_NOFILE, &was))
		if !errors.Is(err, ErrLost) {
			t.Fatalf("limit %d, with room for %d: it got %d, %v", few.Cur, room, len(got), err)
		}
		must(t, Send(a, x))
		for got = nil; len(got) == 0; { // one that was lost can leave its byte, as if none was sent
			if got, err = Receive(b, 2); err != nil {
				t.Fatalf("after room for %d: %v", room, err)
			}
		}
		says(t, y, got[0], "x")
		got[0].Close()
	}
}
