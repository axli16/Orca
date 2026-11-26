package ipc

import (
	"bufio"
	"encoding/json"
	"fmt"
	"net"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"testing"
	"time"
)

func testAddr(t *testing.T) string {
	if runtime.GOOS == "windows" {
		return fmt.Sprintf(`\\.\pipe\orcad-test-%d`, time.Now().UnixNano())
	}
	return filepath.Join(t.TempDir(), "o.sock")
}

func start(t *testing.T, h Handler, on func() []Event) (*Server, string) {
	t.Helper()
	addr := testAddr(t)
	l, err := ListenAt(addr)
	if err != nil {
		t.Fatal(err)
	}
	s := NewServer(h, on)
	go s.Serve(l)
	t.Cleanup(func() { l.Close() })
	return s, addr
}

type client struct {
	c net.Conn
	r *bufio.Reader
}

func dial(t *testing.T, addr string) *client {
	t.Helper()
	c, err := DialAt(addr)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { c.Close() })
	return &client{c, bufio.NewReader(c)}
}

func (c *client) line(t *testing.T) map[string]any {
	t.Helper()
	c.c.SetReadDeadline(time.Now().Add(3 * time.Second))
	l, err := c.r.ReadString('\n')
	if err != nil {
		t.Fatal(err)
	}
	var m map[string]any
	if err := json.Unmarshal([]byte(l), &m); err != nil {
		t.Fatalf("%q: %v", l, err)
	}
	return m
}

func echo(op string, args json.RawMessage) (any, error) {
	if op == "fail" {
		return nil, fmt.Errorf("boom")
	}
	return map[string]any{"op": op, "args": args}, nil
}

func TestRequestReply(t *testing.T) {
	_, addr := start(t, echo, nil)
	c := dial(t, addr)
	fmt.Fprintln(c.c, `{"id":7,"op":"tasks.list","args":{"a":1}}`)
	m := c.line(t)
	if m["id"] != float64(7) || m["ok"] != true || m["result"].(map[string]any)["op"] != "tasks.list" {
		t.Fatalf("%v", m)
	}
}

func TestErrorReply(t *testing.T) {
	_, addr := start(t, echo, nil)
	c := dial(t, addr)
	fmt.Fprintln(c.c, `{"id":2,"op":"fail"}`)
	m := c.line(t)
	if m["id"] != float64(2) || m["ok"] != false || m["error"] != "boom" {
		t.Fatalf("%v", m)
	}
}

func TestMalformedAndOversize(t *testing.T) {
	_, addr := start(t, echo, nil)
	c := dial(t, addr)
	fmt.Fprintln(c.c, `not json`)
	if m := c.line(t); m["ok"] != false || m["id"] != nil {
		t.Fatalf("%v", m)
	}
	go fmt.Fprintln(c.c, strings.Repeat("x", maxLine+10))
	if m := c.line(t); m["ok"] != false {
		t.Fatalf("%v", m)
	}
	fmt.Fprintln(c.c, `{"id":3,"op":"x"}`)
	if m := c.line(t); m["id"] != float64(3) || m["ok"] != true {
		t.Fatalf("connection should survive: %v", m)
	}
}

func TestBlockingDoesNotStall(t *testing.T) {
	release := make(chan struct{})
	h := func(op string, a json.RawMessage) (any, error) {
		if op == "block" {
			<-release
		}
		return op, nil
	}
	_, addr := start(t, h, nil)
	c := dial(t, addr)
	fmt.Fprintln(c.c, `{"id":1,"op":"block"}`)
	fmt.Fprintln(c.c, `{"id":2,"op":"fast"}`)
	if m := c.line(t); m["id"] != float64(2) {
		t.Fatalf("%v", m)
	}
	close(release)
	if m := c.line(t); m["id"] != float64(1) {
		t.Fatalf("%v", m)
	}
}

func TestBroadcast(t *testing.T) {
	s, addr := start(t, echo, nil)
	a, b := dial(t, addr), dial(t, addr)
	// a request round-trip guarantees each connection is registered
	for _, c := range []*client{a, b} {
		fmt.Fprintln(c.c, `{"id":1,"op":"x"}`)
		c.line(t)
	}
	s.Broadcast(Event{"tasks.changed", nil})
	for _, c := range []*client{a, b} {
		if m := c.line(t); m["event"] != "tasks.changed" {
			t.Fatalf("%v", m)
		}
	}
}

func TestReconnectReplaysPending(t *testing.T) {
	on := func() []Event { return []Event{{"permission.requested", map[string]string{"ID": "p1"}}} }
	_, addr := start(t, echo, on)
	for i := 0; i < 2; i++ {
		c := dial(t, addr)
		if m := c.line(t); m["event"] != "permission.requested" {
			t.Fatalf("%v", m)
		}
		c.c.Close()
	}
}

// TestDefaultAddr checks the per-user address without listening on it, so
// tests never touch a running orcad.
func TestDefaultAddr(t *testing.T) {
	addr, err := defaultAddr()
	if err != nil {
		t.Fatal(err)
	}
	if runtime.GOOS == "windows" {
		if name, ok := strings.CutPrefix(addr, `\\.\pipe\orcad-`); !ok || !regexp.MustCompile(`^[A-Za-z0-9._-]+$`).MatchString(name) {
			t.Fatalf("addr = %q", addr)
		}
	} else if filepath.Base(addr) != "orcad.sock" || filepath.Base(filepath.Dir(addr)) != "Orca" {
		t.Fatalf("addr = %q", addr)
	}
}

func TestSecondListenFails(t *testing.T) {
	addr := testAddr(t)
	l, err := ListenAt(addr)
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	if l2, err := ListenAt(addr); err == nil {
		l2.Close()
		t.Fatal("expected error")
	}
}

func TestStuckClientDropped(t *testing.T) {
	old := writeTimeout
	writeTimeout = 200 * time.Millisecond
	defer func() { writeTimeout = old }()
	s, addr := start(t, echo, nil)
	a, b := dial(t, addr), dial(t, addr)
	for _, c := range []*client{a, b} {
		fmt.Fprintln(c.c, `{"id":1,"op":"x"}`)
		c.line(t)
	}
	const n = 2000
	got := make(chan int, 1)
	go func() {
		cnt := 0
		for cnt < n {
			b.c.SetReadDeadline(time.Now().Add(10 * time.Second))
			if _, err := b.r.ReadString('\n'); err != nil {
				break
			}
			cnt++
		}
		got <- cnt
	}()
	pad := strings.Repeat("x", 1024)
	for i := 0; i < n; i++ {
		s.Broadcast(Event{"tasks.changed", pad})
	}
	if cnt := <-got; cnt != n {
		t.Fatalf("B got %d of %d", cnt, n)
	}
	s.mu.Lock()
	left := len(s.conns)
	s.mu.Unlock()
	if left != 1 {
		t.Fatalf("conns = %d, want 1", left)
	}
}
