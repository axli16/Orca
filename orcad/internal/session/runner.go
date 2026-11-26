// Package session runs headless Claude Code sessions, one per project at a time.
package session

import (
	"bufio"
	"bytes"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
)

type State string

const (
	Queued   State = "Queued"
	Running  State = "Running"
	NeedsYou State = "NeedsYou"
	Finished State = "Finished"
	Failed   State = "Failed"
)

type Mode string

const (
	Ask  Mode = "ask"
	Auto Mode = "auto"
)

type Session struct {
	TaskID, Project, Dir, SessionID string
	Mode                            Mode
	State                           State
	LastLine, Result                string
	IsError                         bool
}

type Runner struct {
	// Cmd builds the process; nil means exec.Command("claude", args...) in dir.
	Cmd           func(dir string, args []string) *exec.Cmd
	TranscriptDir string
	OnUpdate      func(Session)

	mu      sync.Mutex
	byTask  map[string]*Session
	busy    map[string]bool
	waiting map[string][]job
	procs   map[string]*exec.Cmd
	stopped map[string]bool
}

// ErrNotRunning means the task has no queued or live session.
var ErrNotRunning = errors.New("not running")

type job struct {
	taskID, prompt string
	args           []string
}

func TranscriptPath(dir, taskID string) string { return filepath.Join(dir, taskID+".jsonl") }

func newUUID() string {
	b := make([]byte, 16)
	rand.Read(b)
	b[6] = b[6]&0x0f | 0x40
	b[8] = b[8]&0x3f | 0x80
	return fmt.Sprintf("%x-%x-%x-%x-%x", b[0:4], b[4:6], b[6:8], b[8:10], b[10:])
}

func (r *Runner) Start(taskID, project, dir, prompt string, mode Mode, allowed []string, mcpConfigPath string) (Session, error) {
	id := newUUID()
	args := []string{"-p", "--output-format", "stream-json", "--verbose", "--session-id", id,
		"--mcp-config", mcpConfigPath, "--permission-prompt-tool", "mcp__orca__approve"}
	if mode == Auto {
		args = append(args, "--permission-mode", "acceptEdits")
		if len(allowed) > 0 {
			args = append(args, "--allowedTools", strings.Join(allowed, ","))
		}
	} else {
		args = append(args, "--permission-mode", "default")
	}

	r.mu.Lock()
	if r.byTask == nil {
		r.byTask, r.busy, r.waiting = map[string]*Session{}, map[string]bool{}, map[string][]job{}
		r.procs, r.stopped = map[string]*exec.Cmd{}, map[string]bool{}
	}
	if old, ok := r.byTask[taskID]; ok && (old.State == Queued || old.State == Running || old.State == NeedsYou) {
		r.mu.Unlock()
		return Session{}, fmt.Errorf("task %s already %s", taskID, old.State)
	}
	s := &Session{TaskID: taskID, Project: project, Dir: dir, SessionID: id, Mode: mode, State: Queued}
	r.byTask[taskID] = s
	if r.busy[project] {
		r.waiting[project] = append(r.waiting[project], job{taskID, prompt, args})
	} else {
		r.busy[project] = true
		s.State = Running
		go r.run(taskID, prompt, args)
	}
	cp := *s
	r.mu.Unlock()
	r.notify(cp)
	return cp, nil
}

func (r *Runner) Get(taskID string) (Session, bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	s, ok := r.byTask[taskID]
	if !ok {
		return Session{}, false
	}
	return *s, true
}

// Stop removes a queued task (wasQueued) or kills a running one; run then marks it Failed "Stopped".
func (r *Runner) Stop(taskID string) (wasQueued bool, err error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	s, ok := r.byTask[taskID]
	if !ok {
		return false, ErrNotRunning
	}
	switch s.State {
	case Queued:
		q := r.waiting[s.Project]
		for i, j := range q {
			if j.taskID == taskID {
				r.waiting[s.Project] = append(q[:i:i], q[i+1:]...)
				break
			}
		}
		delete(r.byTask, taskID)
		return true, nil
	case Running, NeedsYou:
		r.stopped[taskID] = true
		if c := r.procs[taskID]; c != nil {
			killTree(c.Process)
		}
		return false, nil
	}
	return false, ErrNotRunning
}

func (r *Runner) SetNeedsYou(taskID string, on bool) {
	from, to := NeedsYou, Running
	if on {
		from, to = Running, NeedsYou
	}
	r.mu.Lock()
	s, ok := r.byTask[taskID]
	if !ok || s.State != from {
		r.mu.Unlock()
		return
	}
	s.State = to
	cp := *s
	r.mu.Unlock()
	r.notify(cp)
}

func (r *Runner) notify(s Session) {
	if r.OnUpdate != nil {
		r.OnUpdate(s)
	}
}

// update mutates the session under the lock, then notifies outside it.
func (r *Runner) update(taskID string, f func(*Session)) {
	r.mu.Lock()
	s := r.byTask[taskID]
	f(s)
	cp := *s
	r.mu.Unlock()
	r.notify(cp)
}

func firstLine(s string, max int) string {
	s = strings.TrimSpace(s)
	if i := strings.IndexAny(s, "\r\n"); i >= 0 {
		s = s[:i]
	}
	if rs := []rune(s); len(rs) > max {
		s = string(rs[:max])
	}
	return s
}

func lastLine(s string) string {
	lines := strings.Split(strings.TrimSpace(s), "\n")
	return strings.TrimSpace(lines[len(lines)-1])
}

func (r *Runner) run(taskID, prompt string, args []string) {
	sawResult, failure := r.exec(taskID, prompt, args)
	r.update(taskID, func(s *Session) {
		if r.stopped[taskID] { // mu is held by update
			delete(r.stopped, taskID)
			s.State, s.IsError, s.Result = Failed, true, "Stopped"
			return
		}
		if failure == "" && sawResult && !s.IsError {
			s.State = Finished
			return
		}
		s.State = Failed
		if failure != "" {
			s.Result = failure
		} else if !sawResult {
			s.Result = "no result event"
		}
	})

	r.mu.Lock()
	project := r.byTask[taskID].Project
	var next *job
	var cp Session
	if q := r.waiting[project]; len(q) > 0 {
		next, r.waiting[project] = &q[0], q[1:]
		r.byTask[next.taskID].State = Running
		cp = *r.byTask[next.taskID]
	} else {
		r.busy[project] = false
	}
	r.mu.Unlock()
	if next != nil {
		r.notify(cp)
		go r.run(next.taskID, next.prompt, next.args)
	}
}

// exec runs the process and streams output. failure describes a spawn, I/O or
// exit problem; it is empty when the process ended cleanly or a result event
// explains the outcome.
func (r *Runner) exec(taskID, prompt string, args []string) (sawResult bool, failure string) {
	r.mu.Lock()
	dir := r.byTask[taskID].Dir
	r.mu.Unlock()

	if err := os.MkdirAll(r.TranscriptDir, 0o755); err != nil {
		return false, err.Error()
	}
	tf, err := os.Create(TranscriptPath(r.TranscriptDir, taskID))
	if err != nil {
		return false, err.Error()
	}
	defer tf.Close()

	var cmd *exec.Cmd
	if r.Cmd != nil {
		cmd = r.Cmd(dir, args)
	} else {
		cmd = exec.Command("claude", args...)
		cmd.Dir = dir
	}
	if cmd.Env == nil {
		cmd.Env = os.Environ()
	}
	cmd.Env = append(cmd.Env, "ORCA_TASK_ID="+taskID)
	cmd.Stdin = strings.NewReader(prompt)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.StdoutPipe()
	if err != nil {
		return false, err.Error()
	}
	if err := cmd.Start(); err != nil {
		return false, err.Error()
	}
	r.mu.Lock()
	r.procs[taskID] = cmd
	if r.stopped[taskID] { // Stop arrived before the process existed
		killTree(cmd.Process)
	}
	r.mu.Unlock()
	defer func() {
		r.mu.Lock()
		delete(r.procs, taskID)
		r.mu.Unlock()
	}()

	br := bufio.NewReader(out)
	for {
		line, rerr := br.ReadString('\n')
		if line != "" {
			tf.WriteString(strings.TrimRight(line, "\r\n") + "\n")
			if r.parse(taskID, line) {
				sawResult = true
			}
		}
		if rerr != nil {
			break
		}
	}
	werr := cmd.Wait()
	if werr == nil {
		return sawResult, ""
	}
	r.mu.Lock()
	explained := sawResult && r.byTask[taskID].IsError
	r.mu.Unlock()
	if explained {
		return sawResult, ""
	}
	var ee *exec.ExitError
	if l := lastLine(stderr.String()); l != "" {
		return sawResult, l
	} else if errors.As(werr, &ee) {
		return sawResult, fmt.Sprintf("exit code %d", ee.ExitCode())
	}
	return sawResult, werr.Error()
}

// parse updates the session from one stream line and reports whether it was a result event.
func (r *Runner) parse(taskID, line string) bool {
	var ev struct {
		Type    string `json:"type"`
		IsError bool   `json:"is_error"`
		Result  string `json:"result"`
		Message struct {
			Content []struct {
				Type string `json:"type"`
				Text string `json:"text"`
			} `json:"content"`
		} `json:"message"`
	}
	if json.Unmarshal([]byte(line), &ev) != nil {
		return false
	}
	switch ev.Type {
	case "assistant":
		for _, c := range ev.Message.Content {
			if c.Type == "text" && strings.TrimSpace(c.Text) != "" {
				ll := firstLine(c.Text, 120)
				r.update(taskID, func(s *Session) { s.LastLine = ll })
			}
		}
	case "result":
		res := firstLine(ev.Result, 120)
		r.update(taskID, func(s *Session) { s.Result, s.IsError = res, ev.IsError })
		return true
	}
	return false
}
