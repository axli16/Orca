package daemon

import (
	"bufio"
	"context"
	"encoding/json"
	"io"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/axli16/orca/orcad/internal/config"
	"github.com/axli16/orca/orcad/internal/ipc"
	"github.com/axli16/orca/orcad/internal/llm"
	"github.com/axli16/orca/orcad/internal/permission"
	"github.com/axli16/orca/orcad/internal/session"
)

// TestHelperProcess is the fake claude; it only acts when HELPER_MODE is set.
func TestHelperProcess(t *testing.T) {
	mode := os.Getenv("HELPER_MODE")
	if mode == "" {
		return
	}
	switch mode {
	case "ok":
		fmt.Println(`{"type":"assistant","message":{"content":[{"type":"text","text":"Working"}]}}`)
		fmt.Println(`{"type":"result","subtype":"success","is_error":false,"result":"Done."}`)
	case "echo": // the result is the prompt it got on stdin
		in, _ := io.ReadAll(os.Stdin)
		b, _ := json.Marshal(string(in))
		fmt.Printf(`{"type":"result","is_error":false,"result":%s}`+"\n", b)
	case "block":
		for {
			if _, err := os.Stat(os.Getenv("HELPER_GATE")); err == nil {
				break
			}
			time.Sleep(5 * time.Millisecond)
		}
		fmt.Println(`{"type":"result","is_error":false,"result":"ok"}`)
	case "ask": // asks for permission, then exits at the gate without waiting for the answer
		c, err := ipc.DialAt(os.Getenv("HELPER_ADDR"))
		if err != nil {
			os.Exit(1)
		}
		fmt.Fprintf(c, `{"id":1,"op":"permission.request","args":{"task_id":%q,"tool_name":"Bash","input":{}}}`+"\n", os.Getenv("ORCA_TASK_ID"))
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

type fakeLLM struct{}

func (fakeLLM) ExtractTasks(context.Context, string, []string, []string) ([]llm.Extracted, error) {
	return nil, nil
}
func (fakeLLM) BuildPrompt(_ context.Context, text, _ string) (string, error) {
	return "P: " + text, nil
}

func testAddr(t *testing.T) string {
	if runtime.GOOS == "windows" {
		return fmt.Sprintf(`\\.\pipe\orcad-dtest-%d`, time.Now().UnixNano())
	}
	return filepath.Join(t.TempDir(), "o.sock")
}

type env struct {
	vault, dir, addr string
	s                config.Settings
}

// startDaemon builds a temp vault with project Orca, runs the daemon on a test address.
func startDaemon(t *testing.T, s config.Settings, cmd func(string, []string) *exec.Cmd) env {
	t.Helper()
	return startDaemonAt(t, testAddr(t), s, cmd)
}

// before runs on the vault before the daemon starts.
func startDaemonAt(t *testing.T, addr string, s config.Settings, cmd func(string, []string) *exec.Cmd, before ...func(vault string)) env {
	t.Helper()
	vault, dir := t.TempDir(), t.TempDir()
	os.MkdirAll(filepath.Join(vault, "10_Projects", "Orca"), 0o755)
	os.MkdirAll(filepath.Join(vault, "20_Memory", "Sessions"), 0o755)
	for _, f := range before {
		f(vault)
	}
	s.VaultPath, s.ProjectsDir, s.SessionsDir = vault, "10_Projects", "20_Memory/Sessions"
	if s.ReposRoot == "" {
		s.ReposRoot = t.TempDir()
	}
	if s.DefaultMode == "" {
		s.DefaultMode = "ask"
	}
	l, err := ipc.ListenAt(addr)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- run(ctx, s, dir, l, deps{cmd: cmd, llm: fakeLLM{}, self: "orcad.exe"}) }()
	t.Cleanup(func() {
		cancel()
		if err := <-done; err != nil {
			t.Errorf("run: %v", err)
		}
	})
	return env{vault, dir, addr, s}
}

type msg struct {
	ID     json.RawMessage `json:"id"`
	OK     bool            `json:"ok"`
	Result json.RawMessage `json:"result"`
	Error  string          `json:"error"`
	Event  string          `json:"event"`
	Data   json.RawMessage `json:"data"`
}

type client struct {
	t      *testing.T
	c      net.Conn
	n      int
	events chan msg
	reps   chan msg
}

func dial(t *testing.T, addr string) *client {
	t.Helper()
	c, err := ipc.DialAt(addr)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { c.Close() })
	cl := &client{t: t, c: c, events: make(chan msg, 100), reps: make(chan msg, 100)}
	go func() {
		sc := bufio.NewScanner(c)
		sc.Buffer(nil, 2<<20)
		for sc.Scan() {
			var m msg
			json.Unmarshal(sc.Bytes(), &m)
			if m.Event != "" {
				cl.events <- m
			} else {
				cl.reps <- m
			}
		}
	}()
	cl.call("settings.get", nil) // round trip: the daemon is serving
	return cl
}

func (c *client) call(op string, args any) msg {
	c.t.Helper()
	c.n++
	b, _ := json.Marshal(map[string]any{"id": c.n, "op": op, "args": args})
	if _, err := c.c.Write(append(b, '\n')); err != nil {
		c.t.Fatal(err)
	}
	for {
		select {
		case m := <-c.reps:
			if string(m.ID) == fmt.Sprint(c.n) {
				return m
			}
		case <-time.After(10 * time.Second):
			c.t.Fatalf("%s: no reply", op)
		}
	}
}

func (c *client) ok(op string, args any) json.RawMessage {
	c.t.Helper()
	m := c.call(op, args)
	if !m.OK {
		c.t.Fatalf("%s: %s", op, m.Error)
	}
	return m.Result
}

// wait returns the first event named name whose data satisfies match.
func (c *client) wait(name string, match func(json.RawMessage) bool) json.RawMessage {
	c.t.Helper()
	deadline := time.After(10 * time.Second)
	for {
		select {
		case m := <-c.events:
			if m.Event == name && (match == nil || match(m.Data)) {
				return m.Data
			}
		case <-deadline:
			c.t.Fatalf("no %s event", name)
		}
	}
}

func state(want session.State) func(json.RawMessage) bool {
	return func(d json.RawMessage) bool {
		var s session.Session
		json.Unmarshal(d, &s)
		return s.State == want
	}
}

type listed struct {
	ID, Project, Text, Section, Result string
	Done                               bool
	Session                            *session.Session `json:"session"`
}

func (c *client) list() []listed {
	var ts []listed
	json.Unmarshal(c.ok("tasks.list", nil), &ts)
	return ts
}

func writeTasks(t *testing.T, e env, project, body string) {
	p := filepath.Join(e.vault, "10_Projects", project, "Tasks.md")
	os.MkdirAll(filepath.Dir(p), 0o755)
	if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestLogSaveAddsInboxTask(t *testing.T) {
	e := startDaemon(t, config.Settings{}, helperCmd("ok"))
	c := dial(t, e.addr)
	log := filepath.Join(e.vault, "20_Memory", "Sessions", "2026-11-25-log.md")
	os.WriteFile(log, []byte("## Orca: y\n- [ ] X\n"), 0o644)
	c.wait("tasks.changed", nil)
	ts := c.list()
	if len(ts) != 1 || ts[0].Text != "X" || ts[0].Project != "Orca" || ts[0].Section != "Inbox" || ts[0].Session != nil {
		t.Fatalf("tasks = %+v", ts)
	}
}

func TestStartNeedsFolder(t *testing.T) {
	e := startDaemon(t, config.Settings{}, helperCmd("ok"))
	writeTasks(t, e, "Orca", "## Active\n- [ ] Do it\n")
	c := dial(t, e.addr)
	id := c.list()[0].ID
	if m := c.call("task.start", map[string]any{"id": id, "prompt": "p", "mode": "ask"}); m.OK || m.Error != "needs folder" {
		t.Fatalf("start = %+v", m)
	}
	var nf struct {
		TaskID  string `json:"task_id"`
		Project string `json:"project"`
	}
	json.Unmarshal(c.wait("project.needsFolder", nil), &nf)
	if nf.TaskID != id || nf.Project != "Orca" {
		t.Fatalf("needsFolder = %+v", nf)
	}
	folder := t.TempDir()
	c.ok("project.setFolder", map[string]any{"project": "Orca", "folder": folder})
	saved, err := config.Load(e.dir)
	if err != nil || saved.ProjectFolders["Orca"] != folder {
		t.Fatalf("saved = %+v, %v", saved.ProjectFolders, err)
	}
	c.ok("task.start", map[string]any{"id": id, "prompt": "p", "mode": "ask"})
	c.wait("session.updated", state(session.Finished))
}

func TestEmptyPromptRunsHiddenPrompt(t *testing.T) {
	e := startDaemon(t, config.Settings{}, helperCmd("echo"))
	os.MkdirAll(filepath.Join(e.s.ReposRoot, "Orca"), 0o755)
	writeTasks(t, e, "Orca", "## Active\n- [ ] Short title\n  <!-- orca:prompt \"Long hidden prompt\" -->\n")
	c := dial(t, e.addr)
	ts := c.list()
	if len(ts) != 1 || ts[0].Text != "Short title" {
		t.Fatalf("listed = %+v", ts)
	}
	c.ok("task.start", map[string]any{"id": ts[0].ID, "prompt": "", "mode": "ask"})
	c.wait("session.updated", state(session.Finished))
	if s := c.list()[0].Session; s == nil || s.Result != "Long hidden prompt" {
		t.Fatalf("session = %+v", s)
	}
}

func TestStartToDone(t *testing.T) {
	e := startDaemon(t, config.Settings{}, helperCmd("ok"))
	os.MkdirAll(filepath.Join(e.s.ReposRoot, "Orca"), 0o755)
	writeTasks(t, e, "Orca", "## Active\n- [ ] Do it\n")
	c := dial(t, e.addr)
	id := c.list()[0].ID
	c.ok("task.start", map[string]any{"id": id, "prompt": "p", "mode": "ask"})
	c.wait("session.updated", state(session.Running))
	c.wait("session.updated", state(session.Finished))
	if ts := c.list(); ts[0].Session == nil || ts[0].Session.State != session.Finished {
		t.Fatalf("listed = %+v", ts[0])
	}
	c.ok("task.done", map[string]any{"id": id, "done": true})
	b, _ := os.ReadFile(filepath.Join(e.vault, "10_Projects", "Orca", "Tasks.md"))
	if !strings.Contains(string(b), "- [x] Do it") || !strings.Contains(string(b), "\n  - Result: Done.\n") {
		t.Fatalf("Tasks.md =\n%s", b)
	}
	if _, err := os.Stat(filepath.Join(e.dir, "sessions", id+".jsonl")); err != nil {
		t.Fatal(err)
	}
}

func TestPermissionRoundTrip(t *testing.T) {
	gate := filepath.Join(t.TempDir(), "gate")
	e := startDaemon(t, config.Settings{}, helperCmd("block", "HELPER_GATE="+gate))
	defer os.WriteFile(gate, nil, 0o644)
	os.MkdirAll(filepath.Join(e.s.ReposRoot, "Orca"), 0o755)
	writeTasks(t, e, "Orca", "## Active\n- [ ] Do it\n")
	c := dial(t, e.addr)
	id := c.list()[0].ID
	c.ok("task.start", map[string]any{"id": id, "prompt": "p", "mode": "ask"})
	c.wait("session.updated", state(session.Running))

	conn, err := ipc.DialAt(e.addr)
	if err != nil {
		t.Fatal(err)
	}
	got := make(chan permission.Answer, 1)
	go func() { got <- Ask(conn, id, "Write", json.RawMessage(`{"file_path":"a.txt"}`)) }()

	c.wait("session.updated", state(session.NeedsYou)) // sent before permission.requested
	var req struct{ ID, TaskID, ToolName string }
	json.Unmarshal(c.wait("permission.requested", nil), &req)
	if req.TaskID != id || req.ToolName != "Write" {
		t.Fatalf("request = %+v", req)
	}
	// A reconnecting UI sees the open prompt again.
	dial(t, e.addr).wait("permission.requested", nil)
	c.ok("permission.answer", map[string]any{"id": req.ID, "allow": true, "message": ""})
	select {
	case a := <-got:
		if !a.Allow {
			t.Fatalf("answer = %+v", a)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("Ask did not return")
	}
	c.wait("session.updated", state(session.Running))
	os.WriteFile(gate, nil, 0o644)
	c.wait("session.updated", state(session.Finished)) // fake claude exits before temp dirs go
}

func TestSessionEndWithdrawsPrompts(t *testing.T) {
	gate := filepath.Join(t.TempDir(), "gate")
	addr := testAddr(t)
	e := startDaemonAt(t, addr, config.Settings{}, helperCmd("ask", "HELPER_GATE="+gate, "HELPER_ADDR="+addr))
	defer os.WriteFile(gate, nil, 0o644)
	os.MkdirAll(filepath.Join(e.s.ReposRoot, "Orca"), 0o755)
	writeTasks(t, e, "Orca", "## Active\n- [ ] Do it\n")
	c := dial(t, e.addr)
	id := c.list()[0].ID
	c.ok("task.start", map[string]any{"id": id, "prompt": "p", "mode": "ask"})
	c.wait("permission.requested", nil)
	os.WriteFile(gate, nil, 0o644) // fake claude exits without an answer
	c.wait("session.updated", state(session.Finished))

	d := dial(t, e.addr) // settings.get round trip: any replay has arrived
	select {
	case m := <-d.events:
		t.Fatalf("replayed after session end: %s %s", m.Event, m.Data)
	default:
	}
}

func TestAskFailsClosed(t *testing.T) {
	a, b := net.Pipe()
	b.Close()
	if got := Ask(a, "t", "Bash", json.RawMessage(`{}`)); got.Allow || got.Message == "" {
		t.Fatalf("answer = %+v", got)
	}
}

func TestOpenArgs(t *testing.T) {
	run := session.Session{TaskID: "a1b2c3d4", Dir: `C:\r`, SessionID: "s-1", State: session.Running}
	if got, want := openArgs(`C:\o.exe`, "claude", run), []string{"-d", `C:\r`, `C:\o.exe`, "tail", "a1b2c3d4"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("running: %q", got)
	}
	run.State = session.Finished
	if got, want := openArgs(`C:\o.exe`, "claude", run), []string{"-d", `C:\r`, "claude", "--resume", "s-1"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("finished: %q", got)
	}
}

func TestTail(t *testing.T) {
	p := filepath.Join(t.TempDir(), "x.jsonl")
	go func() {
		time.Sleep(100 * time.Millisecond) // file appears late
		f, _ := os.Create(p)
		f.WriteString(`{"type":"system"}` + "\n" + `{"type":"assistant","message":{"content":[{"type":"text","text":"Hi"},{"type":"tool_use","name":"Write"}]}}` + "\n" +
			`{"type":"assistant","message":{"content":[{"type":"text","text":"Done."}]}}` + "\n" + `{"type":"res`)
		time.Sleep(300 * time.Millisecond) // half-written line completes later
		f.WriteString(`ult","result":"Done."}` + "\n")
		f.Close()
	}()
	var out strings.Builder
	if err := Tail(p, &out); err != nil {
		t.Fatal(err)
	}
	// The result repeats the last message, so it prints once.
	if want := "Hi\n> tool: Write\nDone.\n"; out.String() != want {
		t.Fatalf("tail = %q, want %q", out.String(), want)
	}
}

func TestFailedSyncReplayedOnConnect(t *testing.T) {
	e := startDaemon(t, config.Settings{GitSync: true}, helperCmd("ok")) // vault is not a git repo
	writeTasks(t, e, "Orca", "## Active\n- [ ] Do it\n")
	c := dial(t, e.addr)
	c.ok("task.move", map[string]any{"id": c.list()[0].ID, "section": "Backlog"})
	c.wait("sync.status", nil) // after the 5 s debounce

	var st struct {
		OK      bool   `json:"ok"`
		Message string `json:"message"`
	}
	json.Unmarshal(dial(t, e.addr).wait("sync.status", nil), &st)
	if st.OK || st.Message == "" {
		t.Fatalf("replayed = %+v", st)
	}
}

func TestFirstRunSkipsExistingLogs(t *testing.T) {
	rel := filepath.Join("20_Memory", "Sessions", "2026-11-24-log.md")
	e := startDaemonAt(t, testAddr(t), config.Settings{}, helperCmd("ok"), func(vault string) {
		os.WriteFile(filepath.Join(vault, rel), []byte("## Orca: y\n- [ ] old\n"), 0o644)
	})
	c := dial(t, e.addr)
	f, err := os.OpenFile(filepath.Join(e.vault, rel), os.O_APPEND|os.O_WRONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	f.WriteString("- [ ] new\n")
	f.Close()
	c.wait("tasks.changed", nil)
	if ts := c.list(); len(ts) != 1 || ts[0].Text != "new" || ts[0].Project != "Orca" {
		t.Fatalf("tasks = %+v", ts)
	}
}

func TestStopQueuedClearsSession(t *testing.T) {
	gate := filepath.Join(t.TempDir(), "gate")
	e := startDaemon(t, config.Settings{}, helperCmd("block", "HELPER_GATE="+gate))
	os.MkdirAll(filepath.Join(e.s.ReposRoot, "Orca"), 0o755)
	writeTasks(t, e, "Orca", "## Active\n- [ ] One\n- [ ] Two\n")
	c := dial(t, e.addr)
	ts := c.list()
	c.ok("task.start", map[string]any{"id": ts[0].ID, "prompt": "p", "mode": "ask"})
	c.ok("task.start", map[string]any{"id": ts[1].ID, "prompt": "p", "mode": "ask"})
	c.ok("task.stop", map[string]any{"id": ts[1].ID})
	b, _ := os.ReadFile(filepath.Join(e.vault, "10_Projects", "Orca", "Tasks.md"))
	if !strings.Contains(string(b), "orca:id="+ts[1].ID+" -->") || strings.Contains(string(b), "orca:id="+ts[1].ID+" session=") {
		t.Fatalf("Tasks.md =\n%s", b)
	}
	for _, lt := range c.list() {
		if lt.ID == ts[1].ID && lt.Session != nil {
			t.Fatalf("session = %+v", lt.Session)
		}
	}
	os.WriteFile(gate, nil, 0o644)
	c.wait("session.updated", state(session.Finished)) // no live helper at cleanup
}

func TestStopRunning(t *testing.T) {
	gate := filepath.Join(t.TempDir(), "gate")
	e := startDaemon(t, config.Settings{}, helperCmd("block", "HELPER_GATE="+gate))
	defer os.WriteFile(gate, nil, 0o644)
	os.MkdirAll(filepath.Join(e.s.ReposRoot, "Orca"), 0o755)
	writeTasks(t, e, "Orca", "## Active\n- [ ] Do it\n")
	c := dial(t, e.addr)
	id := c.list()[0].ID
	c.ok("task.start", map[string]any{"id": id, "prompt": "p", "mode": "ask"})
	c.wait("session.updated", state(session.Running))
	c.ok("task.stop", map[string]any{"id": id})
	c.wait("session.updated", state(session.Failed))
	if ts := c.list(); ts[0].Session == nil || ts[0].Session.Result != "Stopped" {
		t.Fatalf("listed = %+v", ts[0])
	}
}

func TestStopUnknown(t *testing.T) {
	e := startDaemon(t, config.Settings{}, helperCmd("ok"))
	c := dial(t, e.addr)
	if m := c.call("task.stop", map[string]any{"id": "nope"}); m.OK || m.Error != "not running" {
		t.Fatalf("reply = %+v", m)
	}
}
