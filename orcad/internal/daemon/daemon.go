// Package daemon wires the task store, scanner, session runner, permission
// broker and vault sync behind the IPC server.
package daemon

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"

	"github.com/axli16/orca/orcad/internal/config"
	"github.com/axli16/orca/orcad/internal/extract"
	"github.com/axli16/orca/orcad/internal/ipc"
	"github.com/axli16/orca/orcad/internal/llm"
	"github.com/axli16/orca/orcad/internal/permission"
	"github.com/axli16/orca/orcad/internal/session"
	"github.com/axli16/orca/orcad/internal/tasks"
	"github.com/axli16/orca/orcad/internal/vaultgit"
	"github.com/fsnotify/fsnotify"
)

type llmClient interface {
	extract.Extractor
	BuildPrompt(ctx context.Context, taskText, projectStatus string) (string, error)
}

// deps are the pieces tests replace.
type deps struct {
	cmd  func(dir string, args []string) *exec.Cmd // nil: Settings.ClaudePath
	llm  llmClient
	self string // orcad executable, for mcp.json and the tail view
}

type daemon struct {
	ctx      context.Context
	dir      string
	self     string
	mcpPath  string
	projects string // vault locations are fixed at startup; changing them needs a restart
	sessions string
	llm      llmClient
	store    *tasks.Store
	scanner  *extract.Scanner
	runner   *session.Runner
	broker   *permission.Broker
	syncer   *vaultgit.Syncer
	srv      *ipc.Server
	mu       sync.Mutex // guards s and sync
	s        config.Settings
	sync     vaultgit.Status // last sync result, replayed on connect while not OK
	timersMu sync.Mutex
	timers   map[string]*time.Timer
}

// Run serves the daemon on the per-user address until ctx is done.
func Run(ctx context.Context, s config.Settings, dir string) error {
	l, _, err := ipc.Listen()
	if err != nil {
		return fmt.Errorf("listen (is orcad already running?): %w", err)
	}
	self, err := os.Executable()
	if err != nil {
		l.Close()
		return err
	}
	lc := &llm.Client{URL: s.OllamaURL, Model: s.OllamaModel, HTTP: &http.Client{Timeout: 180 * time.Second},
		Backend: "claude", ClaudePath: s.ClaudePath} // shortcut: Ollama disabled for now, use s.LLMBackend to bring it back
	return run(ctx, s, dir, l, deps{llm: lc, self: self})
}

func run(ctx context.Context, s config.Settings, dir string, l net.Listener, dp deps) error {
	defer l.Close()
	d := &daemon{ctx: ctx, dir: dir, self: dp.self, llm: dp.llm, s: s, sync: vaultgit.Status{OK: true}, timers: map[string]*time.Timer{},
		mcpPath:  filepath.Join(dir, "mcp.json"),
		projects: filepath.Join(s.VaultPath, filepath.FromSlash(s.ProjectsDir)),
		sessions: filepath.Join(s.VaultPath, filepath.FromSlash(s.SessionsDir))}
	mcp, _ := json.Marshal(map[string]any{"mcpServers": map[string]any{"orca": map[string]any{
		"command": dp.self, "args": []string{"mcp-permission"}}}})
	if err := os.WriteFile(d.mcpPath, mcp, 0o644); err != nil {
		return err
	}

	d.srv = ipc.NewServer(d.handle, d.onConnect)
	d.syncer = vaultgit.New(s.VaultPath, 5*time.Second, func(st vaultgit.Status) {
		d.mu.Lock()
		d.sync = st
		d.mu.Unlock()
		d.broadcast("sync.status", syncData(st))
	})
	d.store = tasks.NewStore(d.projects, func(path string) {
		if d.settings().GitSync {
			d.syncer.Changed(path)
		}
	})
	statePath := filepath.Join(dir, "state.json")
	d.scanner = extract.NewScanner(d.store, d.llm, statePath)
	if _, err := os.Stat(statePath); errors.Is(err, os.ErrNotExist) {
		// First run: only text written from now on is scanned, not the whole history.
		logs, _ := filepath.Glob(filepath.Join(d.sessions, "*-log.md"))
		if err := d.scanner.Baseline(logs); err != nil {
			fmt.Fprintln(os.Stderr, "orcad: baseline:", err)
		}
	}
	cmd := dp.cmd
	if cmd == nil {
		cmd = func(dir string, args []string) *exec.Cmd {
			c := exec.Command(d.settings().ClaudePath, args...)
			c.Dir = dir
			return c
		}
	}
	d.runner = &session.Runner{Cmd: cmd, TranscriptDir: filepath.Join(dir, "sessions"),
		OnUpdate: func(u session.Session) {
			// Snapshots can arrive out of order across goroutines; send the current state.
			cur, ok := d.runner.Get(u.TaskID)
			if !ok {
				return
			}
			if cur.State == session.Finished || cur.State == session.Failed {
				// Nobody waits for these answers any more; withdraw them.
				for _, r := range d.broker.Pending() {
					if r.TaskID == cur.TaskID {
						d.broker.Answer(r.ID, permission.Answer{Message: "session ended"})
					}
				}
			}
			d.broadcast("session.updated", cur)
		}}
	d.broker = permission.NewBroker(func(r permission.Request) {
		d.runner.SetNeedsYou(r.TaskID, true)
		d.broadcast("permission.requested", r)
	})

	w, err := fsnotify.NewWatcher()
	if err != nil {
		return err
	}
	defer w.Close()
	d.watch(w)
	go d.watchLoop(w)
	go d.scanAll()

	go func() {
		<-ctx.Done()
		l.Close()
	}()
	return d.srv.Serve(l)
}

func (d *daemon) settings() config.Settings {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.s
}

func (d *daemon) broadcast(name string, data any) {
	d.srv.Broadcast(ipc.Event{Event: name, Data: data})
}

func (d *daemon) onConnect() []ipc.Event {
	var es []ipc.Event
	for _, r := range d.broker.Pending() {
		es = append(es, ipc.Event{Event: "permission.requested", Data: r})
	}
	d.mu.Lock()
	st := d.sync
	d.mu.Unlock()
	if !st.OK {
		es = append(es, ipc.Event{Event: "sync.status", Data: syncData(st)})
	}
	return es
}

func syncData(st vaultgit.Status) map[string]any {
	return map[string]any{"ok": st.OK, "message": st.Message}
}

// watch adds the sessions folder, the projects folder and each project folder.
func (d *daemon) watch(w *fsnotify.Watcher) {
	for _, p := range []string{d.sessions, d.projects} {
		if err := w.Add(p); err != nil {
			fmt.Fprintln(os.Stderr, "orcad: watch:", err)
		}
	}
	es, _ := os.ReadDir(d.projects)
	for _, e := range es {
		if e.IsDir() {
			w.Add(filepath.Join(d.projects, e.Name()))
		}
	}
}

func (d *daemon) watchLoop(w *fsnotify.Watcher) {
	for {
		select {
		case ev, ok := <-w.Events:
			if !ok {
				return
			}
			d.onFile(w, ev)
		case err, ok := <-w.Errors:
			if !ok {
				return
			}
			fmt.Fprintln(os.Stderr, "orcad: watch:", err)
		}
	}
}

func (d *daemon) onFile(w *fsnotify.Watcher, ev fsnotify.Event) {
	parent := filepath.Dir(ev.Name)
	switch {
	case parent == d.projects:
		if fi, err := os.Stat(ev.Name); err == nil && fi.IsDir() && ev.Has(fsnotify.Create) {
			w.Add(ev.Name)
			if _, err := os.Stat(filepath.Join(ev.Name, "Tasks.md")); err == nil {
				d.broadcast("tasks.changed", nil)
			}
		}
	case parent == d.sessions && strings.HasSuffix(ev.Name, "-log.md"):
		d.debounce(ev.Name, func() { d.scan(ev.Name) })
	case filepath.Base(ev.Name) == "Tasks.md" && filepath.Dir(parent) == d.projects:
		d.debounce(ev.Name, func() { d.broadcast("tasks.changed", nil) })
	}
}

func (d *daemon) debounce(path string, f func()) {
	d.timersMu.Lock()
	defer d.timersMu.Unlock()
	if t := d.timers[path]; t != nil {
		t.Stop()
	}
	d.timers[path] = time.AfterFunc(500*time.Millisecond, f)
}

func (d *daemon) scan(path string) {
	n, err := d.scanner.Scan(d.ctx, path)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		fmt.Fprintf(os.Stderr, "orcad: scan %s: %v\n", path, err)
	}
	if n > 0 {
		d.broadcast("tasks.changed", nil)
	}
}

func (d *daemon) scanAll() {
	logs, _ := filepath.Glob(filepath.Join(d.sessions, "*-log.md"))
	for _, p := range logs {
		d.scan(p)
	}
}

type args struct {
	ID        string           `json:"id"`
	Section   string           `json:"section"`
	Done      bool             `json:"done"`
	Prompt    string           `json:"prompt"`
	Mode      string           `json:"mode"`
	Project   string           `json:"project"`
	Folder    string           `json:"folder"`
	Allow     bool             `json:"allow"`
	Message   string           `json:"message"`
	TaskID    string           `json:"task_id"`
	ToolName  string           `json:"tool_name"`
	Input     json.RawMessage  `json:"input"`
	Settings  *config.Settings `json:"settings"`
	Minimized bool             `json:"minimized"`
}

type listedTask struct {
	tasks.Task
	Session *session.Session `json:"session"`
}

type answer struct {
	Allow   bool   `json:"allow"`
	Message string `json:"message"`
}

func (d *daemon) handle(op string, raw json.RawMessage) (any, error) {
	var a args
	if len(raw) > 0 && string(raw) != "null" {
		if err := json.Unmarshal(raw, &a); err != nil {
			return nil, fmt.Errorf("bad args: %w", err)
		}
	}
	switch op {
	case "tasks.list":
		ts, err := d.store.List()
		if err != nil {
			return nil, err
		}
		out := make([]listedTask, 0, len(ts))
		for _, t := range ts {
			lt := listedTask{Task: t}
			if s, ok := d.runner.Get(t.ID); ok {
				lt.Session = &s
			}
			out = append(out, lt)
		}
		return out, nil
	case "task.move":
		switch sec := tasks.Section(a.Section); sec {
		case tasks.Inbox, tasks.Active, tasks.Backlog, tasks.UserOnly:
			return nil, d.store.Move(a.ID, sec)
		}
		return nil, fmt.Errorf("bad section %q", a.Section)
	case "task.delete":
		return nil, d.store.Delete(a.ID)
	case "task.done":
		result := ""
		if s, ok := d.runner.Get(a.ID); ok && a.Done {
			result = s.Result
		}
		return nil, d.store.SetDone(a.ID, a.Done, result)
	case "task.prompt":
		return d.prompt(a.ID)
	case "task.start":
		return nil, d.start(a.ID, a.Prompt, a.Mode)
	case "task.stop":
		wasQueued, err := d.runner.Stop(a.ID)
		if wasQueued {
			if serr := d.store.SetSession(a.ID, ""); serr != nil {
				fmt.Fprintf(os.Stderr, "orcad: clear session for %s: %v\n", a.ID, serr)
			}
		}
		return nil, err
	case "task.open":
		return nil, d.open(a.ID, a.Minimized)
	case "project.setFolder":
		if a.Project == "" || a.Folder == "" {
			return nil, errors.New("project and folder required")
		}
		d.mu.Lock()
		defer d.mu.Unlock()
		s := d.s
		s.ProjectFolders = maps.Clone(s.ProjectFolders) // readers hold the old map
		if s.ProjectFolders == nil {
			s.ProjectFolders = map[string]string{}
		}
		s.ProjectFolders[a.Project] = a.Folder
		if err := config.Save(d.dir, s); err != nil {
			return nil, err
		}
		d.s = s
		return nil, nil
	case "permission.answer":
		return nil, d.broker.Answer(a.ID, permission.Answer{Allow: a.Allow, Message: a.Message})
	case "permission.request":
		ans := d.broker.Ask(d.ctx, a.TaskID, a.ToolName, a.Input)
		d.runner.SetNeedsYou(a.TaskID, false)
		return answer{ans.Allow, ans.Message}, nil
	case "settings.get":
		return d.settings(), nil
	case "settings.set":
		if a.Settings == nil {
			return nil, errors.New("settings required")
		}
		if m := a.Settings.DefaultMode; m != "ask" && m != "auto" {
			return nil, fmt.Errorf("bad default_mode %q", m)
		}
		if b := a.Settings.LLMBackend; b != "" && b != "ollama" && b != "claude" {
			return nil, fmt.Errorf("bad llm_backend %q", b)
		}
		d.mu.Lock()
		defer d.mu.Unlock()
		if err := config.Save(d.dir, *a.Settings); err != nil {
			return nil, err
		}
		d.s = *a.Settings
		return nil, nil
	case "sync.resume":
		d.mu.Lock()
		d.sync = vaultgit.Status{OK: true} // a new failure reports again
		d.mu.Unlock()
		d.syncer.Resume()
		return nil, nil
	}
	return nil, fmt.Errorf("unknown op %q", op)
}

func (d *daemon) prompt(id string) (any, error) {
	t, err := d.store.Get(id)
	if err != nil {
		return nil, err
	}
	status, _ := os.ReadFile(filepath.Join(d.projects, t.Project, "_Project_Status.md"))
	p, err := d.llm.BuildPrompt(d.ctx, t.Text, string(status))
	if err != nil {
		p = t.Text
	}
	s := d.settings()
	return map[string]any{"prompt": p, "mode": s.DefaultMode, "skip_picker": s.SkipModePicker}, nil
}

func (d *daemon) start(id, prompt, mode string) error {
	if mode != string(session.Ask) && mode != string(session.Auto) {
		return fmt.Errorf("bad mode %q", mode)
	}
	t, err := d.store.Get(id)
	if err != nil {
		return err
	}
	if strings.TrimSpace(prompt) == "" { // the panel sends none: run the hidden prompt, else the title
		prompt = t.Prompt
		if prompt == "" {
			prompt = t.Text
		}
	}
	s := d.settings()
	dir, ok := s.RepoFor(t.Project)
	if !ok {
		d.broadcast("project.needsFolder", map[string]any{"task_id": id, "project": t.Project})
		return errors.New("needs folder")
	}
	sess, err := d.runner.Start(id, t.Project, dir, prompt, session.Mode(mode), s.AutoAllowedTools, d.mcpPath)
	if err != nil {
		return err
	}
	if err := d.store.SetSession(id, sess.SessionID); err != nil {
		// The session is running; only the Tasks.md record is missing.
		fmt.Fprintf(os.Stderr, "orcad: record session for %s: %v\n", id, err)
	}
	return nil
}

// open shows a task's session in a terminal; minimized opens it in the background without taking focus.
func (d *daemon) open(id string, minimized bool) error {
	if runtime.GOOS != "windows" {
		return errors.New("not supported")
	}
	s, ok := d.runner.Get(id)
	if !ok { // e.g. after a daemon restart: resume the session recorded in Tasks.md
		t, err := d.store.Get(id)
		if err != nil {
			return err
		}
		dir, _ := d.settings().RepoFor(t.Project)
		if t.SessionID == "" || dir == "" {
			return errors.New("no session")
		}
		s = session.Session{TaskID: id, Dir: dir, SessionID: t.SessionID, State: session.Finished}
	}
	args := openArgs(d.self, d.settings().ClaudePath, s)
	if minimized {
		return startMinimized(args[1], args[2:]...) // args[0:2] is wt's "-d <dir>"
	}
	return exec.Command("wt.exe", args...).Start()
}

// openArgs is the wt.exe command line: the tail view while a session is live, claude --resume after.
func openArgs(self, claude string, s session.Session) []string {
	switch s.State {
	case session.Queued, session.Running, session.NeedsYou:
		return []string{"-d", s.Dir, self, "tail", s.TaskID}
	}
	return []string{"-d", s.Dir, claude, "--resume", s.SessionID}
}

// Ask sends one permission.request on c and waits for its reply. Any failure denies.
func Ask(c net.Conn, taskID, tool string, input json.RawMessage) permission.Answer {
	defer c.Close()
	deny := func(err error) permission.Answer {
		return permission.Answer{Message: "orca permission check failed: " + err.Error()}
	}
	req, err := json.Marshal(map[string]any{"id": 1, "op": "permission.request",
		"args": map[string]any{"task_id": taskID, "tool_name": tool, "input": input}})
	if err != nil {
		return deny(err)
	}
	if _, err := c.Write(append(req, '\n')); err != nil {
		return deny(err)
	}
	sc := bufio.NewScanner(c)
	sc.Buffer(nil, 2<<20)
	for sc.Scan() {
		var m struct {
			ID     json.RawMessage `json:"id"`
			OK     bool            `json:"ok"`
			Result answer          `json:"result"`
			Error  string          `json:"error"`
		}
		if json.Unmarshal(sc.Bytes(), &m) != nil || string(m.ID) != "1" {
			continue // events, or replies to nothing we sent
		}
		if !m.OK {
			return deny(errors.New(m.Error))
		}
		return permission.Answer{Allow: m.Result.Allow, Message: m.Result.Message}
	}
	if err := sc.Err(); err != nil {
		return deny(err)
	}
	return deny(io.ErrUnexpectedEOF)
}

// Tail prints a transcript as readable lines, waiting for the file and
// following it until the result line.
func Tail(path string, w io.Writer) error {
	var f *os.File
	for {
		var err error
		if f, err = os.Open(path); err == nil {
			break
		} else if !errors.Is(err, os.ErrNotExist) {
			return err
		}
		time.Sleep(200 * time.Millisecond)
	}
	defer f.Close()
	r := bufio.NewReader(f)
	var partial, last string
	for {
		chunk, err := r.ReadString('\n')
		partial += chunk
		if err == io.EOF {
			time.Sleep(200 * time.Millisecond) // shortcut: polls the file; fine for a viewer window
			continue
		}
		if err != nil {
			return err
		}
		line := partial
		partial = ""
		var ev struct {
			Type    string `json:"type"`
			Result  string `json:"result"`
			Message struct {
				Content []struct {
					Type, Text, Name string
				} `json:"content"`
			} `json:"message"`
		}
		if json.Unmarshal([]byte(line), &ev) != nil {
			continue
		}
		switch ev.Type {
		case "assistant":
			for _, c := range ev.Message.Content {
				if c.Type == "text" && strings.TrimSpace(c.Text) != "" {
					last = strings.TrimSpace(c.Text)
					fmt.Fprintln(w, last)
				} else if c.Type == "tool_use" {
					fmt.Fprintln(w, "> tool: "+c.Name)
				}
			}
		case "result":
			if strings.TrimSpace(ev.Result) != last { // usually repeats the last message
				fmt.Fprintln(w, ev.Result)
			}
			return nil
		}
	}
}
