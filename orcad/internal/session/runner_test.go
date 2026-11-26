package session

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

// TestHelperProcess is the fake claude; it only acts when HELPER_MODE is set.
func TestHelperProcess(t *testing.T) {
	mode := os.Getenv("HELPER_MODE")
	if mode == "" {
		return
	}
	stdin, _ := io.ReadAll(os.Stdin)
	switch mode {
	case "args":
		args := os.Args[3:] // after "-test.run=...", "--"
		out, _ := json.Marshal(map[string]any{"args": args, "stdin": string(stdin), "task": os.Getenv("ORCA_TASK_ID")})
		os.WriteFile(os.Getenv("HELPER_OUT"), out, 0o600)
		fmt.Println(`{"type":"result","is_error":false,"result":"ok"}`)
	case "ok":
		fmt.Println(`{"type":"system","subtype":"init"}`)
		fmt.Println(`{"type":"assistant","message":{"content":[{"type":"text","text":"Working on it\nsecond"}]}}`)
		fmt.Println(`not json`)
		fmt.Println(`{"type":"result","subtype":"success","is_error":false,"result":"Done.\nmore"}`)
	case "boom":
		fmt.Fprintln(os.Stderr, "boom")
		os.Exit(1)
	case "block":
		for {
			if _, err := os.Stat(os.Getenv("HELPER_GATE")); err == nil {
				break
			}
			time.Sleep(5 * time.Millisecond)
		}
		fmt.Println(`{"type":"result","is_error":false,"result":"ok"}`)
	}
	os.Exit(0)
}

func helperCmd(mode string, extra ...string) func(string, []string) *exec.Cmd {
	return func(dir string, args []string) *exec.Cmd {
		c := exec.Command(os.Args[0], append([]string{"-test.run=TestHelperProcess", "--"}, args...)...)
		c.Env = append(os.Environ(), append([]string{"HELPER_MODE=" + mode}, extra...)...)
		return c
	}
}

func waitState(t *testing.T, r *Runner, id string, want State) Session {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		if s, ok := r.Get(id); ok && s.State == want {
			return s
		}
		time.Sleep(5 * time.Millisecond)
	}
	s, _ := r.Get(id)
	t.Fatalf("task %s: want state %s, got %+v", id, want, s)
	return s
}

func TestArgsAskAndAuto(t *testing.T) {
	out := filepath.Join(t.TempDir(), "out.json")
	base := []string{"-p", "--output-format", "stream-json", "--verbose", "--session-id"}
	for _, mode := range []Mode{Ask, Auto} {
		r := &Runner{Cmd: helperCmd("args", "HELPER_OUT="+out), TranscriptDir: t.TempDir()}
		s, err := r.Start("t1", "p", t.TempDir(), "do the thing", mode, []string{"Read", "Bash(git:*)"}, "mcp.json")
		if err != nil {
			t.Fatal(err)
		}
		if len(s.SessionID) != 36 || s.SessionID != strings.ToLower(s.SessionID) {
			t.Fatalf("bad session id %q", s.SessionID)
		}
		waitState(t, r, "t1", Finished)
		var got struct {
			Args  []string
			Stdin string
			Task  string
		}
		b, _ := os.ReadFile(out)
		if err := json.Unmarshal(b, &got); err != nil {
			t.Fatal(err)
		}
		want := append(append([]string{}, base...), s.SessionID, "--mcp-config", "mcp.json", "--permission-prompt-tool", "mcp__orca__approve")
		if mode == Ask {
			want = append(want, "--permission-mode", "default")
		} else {
			want = append(want, "--permission-mode", "acceptEdits", "--allowedTools", "Read,Bash(git:*)")
		}
		if !reflect.DeepEqual(got.Args, want) {
			t.Fatalf("%s args:\n got %v\nwant %v", mode, got.Args, want)
		}
		if got.Stdin != "do the thing" || got.Task != "t1" {
			t.Fatalf("stdin/env: %+v", got)
		}
	}
}

func TestStreamToFinished(t *testing.T) {
	r := &Runner{Cmd: helperCmd("ok"), TranscriptDir: filepath.Join(t.TempDir(), "sub")}
	if _, err := r.Start("t1", "p", t.TempDir(), "x", Ask, nil, "m"); err != nil {
		t.Fatal(err)
	}
	s := waitState(t, r, "t1", Finished)
	if s.Result != "Done." || s.IsError || s.LastLine != "Working on it" {
		t.Fatalf("%+v", s)
	}
	b, _ := os.ReadFile(TranscriptPath(r.TranscriptDir, "t1"))
	if n := strings.Count(string(b), "\n"); n != 4 {
		t.Fatalf("transcript lines=%d:\n%s", n, b)
	}
	if _, err := r.Start("t1", "p", t.TempDir(), "x", Ask, nil, "m"); err != nil {
		t.Fatalf("rerun of finished task: %v", err)
	}
	waitState(t, r, "t1", Finished)
	b, _ = os.ReadFile(TranscriptPath(r.TranscriptDir, "t1"))
	if n := strings.Count(string(b), "\n"); n != 4 {
		t.Fatalf("rerun should truncate, lines=%d", n)
	}
}

func TestFailures(t *testing.T) {
	cases := []struct {
		name string
		cmd  func(string, []string) *exec.Cmd
		want string
	}{
		{"stderr", helperCmd("boom"), "boom"},
		{"noresult", helperCmd("silent"), "no result event"},
		{"missing", func(string, []string) *exec.Cmd { return exec.Command("definitely-not-a-binary-orca") }, ""},
	}
	for _, c := range cases {
		r := &Runner{Cmd: c.cmd, TranscriptDir: t.TempDir()}
		if _, err := r.Start("t", "p", t.TempDir(), "x", Ask, nil, "m"); err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}
		s := waitState(t, r, "t", Failed)
		if c.want != "" && s.Result != c.want {
			t.Fatalf("%s: result %q", c.name, s.Result)
		}
		if c.want == "" && s.Result == "" {
			t.Fatalf("%s: empty result", c.name)
		}
	}
}

func TestQueuePerProject(t *testing.T) {
	tmp := t.TempDir()
	gates := map[string]string{"a1": filepath.Join(tmp, "g1"), "a2": filepath.Join(tmp, "g2"), "b1": filepath.Join(tmp, "g3")}
	r := &Runner{TranscriptDir: t.TempDir()}
	r.Cmd = func(dir string, args []string) *exec.Cmd {
		return helperCmd("block", "HELPER_GATE="+gates[dir])(dir, args)
	}
	s1, _ := r.Start("t1", "A", "a1", "x", Ask, nil, "m")
	s2, _ := r.Start("t2", "A", "a2", "x", Ask, nil, "m")
	s3, _ := r.Start("t3", "B", "b1", "x", Ask, nil, "m")
	if s1.State != Running || s2.State != Queued || s3.State != Running {
		t.Fatalf("states %s %s %s", s1.State, s2.State, s3.State)
	}
	if _, err := r.Start("t2", "A", "a2", "x", Ask, nil, "m"); err == nil {
		t.Fatal("expected error for queued task")
	}
	r.SetNeedsYou("t1", true)
	if s, _ := r.Get("t1"); s.State != NeedsYou {
		t.Fatalf("got %s", s.State)
	}
	r.SetNeedsYou("t1", false)
	if s, _ := r.Get("t1"); s.State != Running {
		t.Fatalf("got %s", s.State)
	}
	os.WriteFile(gates["a1"], nil, 0o600)
	waitState(t, r, "t1", Finished)
	if s, _ := r.Get("t2"); s.State != Running && s.State != Finished {
		t.Fatalf("t2 should have started: %s", s.State)
	}
	os.WriteFile(gates["a2"], nil, 0o600)
	os.WriteFile(gates["b1"], nil, 0o600)
	waitState(t, r, "t2", Finished)
	waitState(t, r, "t3", Finished)
}

func stopRunner(t *testing.T) (*Runner, map[string]string) {
	tmp := t.TempDir()
	gates := map[string]string{"a1": filepath.Join(tmp, "g1"), "a2": filepath.Join(tmp, "g2")}
	r := &Runner{TranscriptDir: t.TempDir()}
	r.Cmd = func(dir string, args []string) *exec.Cmd {
		return helperCmd("block", "HELPER_GATE="+gates[dir])(dir, args)
	}
	return r, gates
}

func TestStopRunning(t *testing.T) {
	r, gates := stopRunner(t)
	r.Start("t1", "A", "a1", "x", Ask, nil, "m")
	r.Start("t2", "A", "a2", "x", Ask, nil, "m")
	if q, err := r.Stop("t1"); q || err != nil {
		t.Fatalf("Stop = %v, %v", q, err)
	}
	if s := waitState(t, r, "t1", Failed); s.Result != "Stopped" || !s.IsError {
		t.Fatalf("t1 = %+v", s)
	}
	waitState(t, r, "t2", Running)
	os.WriteFile(gates["a2"], nil, 0o600)
	waitState(t, r, "t2", Finished)
}

func TestStopQueued(t *testing.T) {
	r, gates := stopRunner(t)
	r.Start("t1", "A", "a1", "x", Ask, nil, "m")
	r.Start("t2", "A", "a2", "x", Ask, nil, "m")
	if q, err := r.Stop("t2"); !q || err != nil {
		t.Fatalf("Stop = %v, %v", q, err)
	}
	if _, ok := r.Get("t2"); ok {
		t.Fatal("t2 still present")
	}
	os.WriteFile(gates["a1"], nil, 0o600)
	waitState(t, r, "t1", Finished)
	time.Sleep(200 * time.Millisecond)
	if _, ok := r.Get("t2"); ok {
		t.Fatal("t2 ran")
	}
}

func TestStopNotRunning(t *testing.T) {
	r, gates := stopRunner(t)
	if _, err := r.Stop("nope"); err != ErrNotRunning {
		t.Fatalf("err = %v", err)
	}
	os.WriteFile(gates["a1"], nil, 0o600)
	r.Start("t1", "A", "a1", "x", Ask, nil, "m")
	waitState(t, r, "t1", Finished)
	if _, err := r.Stop("t1"); err != ErrNotRunning {
		t.Fatalf("err = %v", err)
	}
}
