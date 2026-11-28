// Package tasks parses and edits Tasks.md files, preserving every line it does not own.
package tasks

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"regexp"
	"strings"
)

type Section string

const (
	Inbox   Section = "Inbox"
	Active  Section = "Active"
	Backlog Section = "Backlog"
	// UserOnly holds tasks Claude cannot do (hands-on checks, decisions, hardware, logins); they are never started.
	UserOnly Section = "Only you"
)

type Task struct {
	ID, Project, Text string
	Section           Section
	Done              bool
	Result, SessionID string
	// Prompt is what a run sends to Claude; Text is only the short title shown in the panel.
	// Kept off the wire: orcad resolves it itself on task.start.
	Prompt string `json:"-"`
}

var ErrNotFound = errors.New("task not found")

var (
	taskRe   = regexp.MustCompile(`^- \[( |x|X)\] (.*?)(?:\s*<!-- orca:id=([0-9a-f]{8})(?: session=([0-9a-f-]{36}))? -->)?\s*$`)
	resultRe = regexp.MustCompile(`^  - Result: (.*)$`)
	// A hidden prompt: an HTML comment (not shown by Obsidian) holding a JSON string, so it stays one line.
	promptRe = regexp.MustCompile(`^  <!-- orca:prompt (".*") -->$`)
)

type Doc struct {
	project  string
	lines    []string
	eol      string
	trailing bool // input ended with a line break
}

func Parse(project string, data []byte) *Doc {
	s := string(data)
	d := &Doc{project: project, eol: "\n"}
	if i := strings.Index(s, "\n"); i > 0 && s[i-1] == '\r' {
		d.eol = "\r\n"
	}
	if s == "" {
		d.trailing = true
		return d
	}
	if d.trailing = strings.HasSuffix(s, d.eol); d.trailing {
		s = strings.TrimSuffix(s, d.eol)
	}
	d.lines = strings.Split(s, d.eol)
	return d
}

func (d *Doc) Bytes() []byte {
	s := strings.Join(d.lines, d.eol)
	if d.trailing && len(d.lines) > 0 {
		s += d.eol
	}
	return []byte(s)
}

// entry is a task line located in lines; prm and res index its Prompt and Result lines, or -1.
type entry struct {
	Task
	idx, prm, res int
}

func isSection(s Section) bool { return s == Inbox || s == Active || s == Backlog || s == UserOnly }

func (d *Doc) scan() []entry {
	var out []entry
	var sec Section
	for i := 0; i < len(d.lines); i++ {
		l := d.lines[i]
		if strings.HasPrefix(l, "## ") {
			sec = Section(strings.TrimSpace(l[3:]))
			continue
		}
		m := taskRe.FindStringSubmatch(l)
		if m == nil || !isSection(sec) {
			continue
		}
		e := entry{Task: Task{ID: m[3], Project: d.project, Text: m[2], Section: sec,
			Done: m[1] != " ", SessionID: m[4]}, idx: i, prm: -1, res: -1}
		for i+1 < len(d.lines) { // the prompt and result lines that follow, in either order
			next := d.lines[i+1]
			if r := resultRe.FindStringSubmatch(next); r != nil && e.res < 0 {
				e.Result, e.res = r[1], i+1
			} else if p := promptRe.FindStringSubmatch(next); p != nil && e.prm < 0 && json.Unmarshal([]byte(p[1]), &e.Prompt) == nil {
				e.prm = i + 1
			} else {
				break
			}
			i++
		}
		out = append(out, e)
	}
	return out
}

func (d *Doc) Tasks() []Task {
	var ts []Task
	for _, e := range d.scan() {
		ts = append(ts, e.Task)
	}
	return ts
}

func (d *Doc) find(id string) (entry, error) {
	if id != "" {
		for _, e := range d.scan() {
			if e.ID == id {
				return e, nil
			}
		}
	}
	return entry{}, ErrNotFound
}

func format(t Task) string {
	box := " "
	if t.Done {
		box = "x"
	}
	meta := ""
	if t.ID != "" {
		meta = " <!-- orca:id=" + t.ID
		if t.SessionID != "" {
			meta += " session=" + t.SessionID
		}
		meta += " -->"
	}
	return "- [" + box + "] " + t.Text + meta
}

// promptLine stores p as one hidden line. json.Marshal escapes newlines and <, >, so "-->" cannot end the comment early.
func promptLine(p string) string {
	b, _ := json.Marshal(p)
	return "  <!-- orca:prompt " + string(b) + " -->"
}

// oneLine collapses all whitespace so a value cannot span physical lines.
func oneLine(s string) string { return strings.Join(strings.Fields(s), " ") }

func newID() string {
	b := make([]byte, 4)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

// splice replaces lines[from:to] with repl.
func (d *Doc) splice(from, to int, repl ...string) {
	out := append([]string{}, d.lines[:from]...)
	out = append(out, repl...)
	d.lines = append(out, d.lines[to:]...)
}

// block is the task line and the prompt and result lines right after it.
func (d *Doc) block(e entry) []string {
	end := max(e.idx, e.prm, e.res) + 1
	return append([]string{}, d.lines[e.idx:end]...)
}

// insertAt returns the line index for a new last task of section s, creating s at the end if missing.
func (d *Doc) insertAt(s Section) int {
	for {
		head := -1
		for i, l := range d.lines {
			if strings.HasPrefix(l, "## ") && Section(strings.TrimSpace(l[3:])) == s {
				head = i
				break
			}
		}
		if head >= 0 {
			at := head + 1
			for _, e := range d.scan() {
				if e.Section == s && e.idx > head {
					at = e.idx + len(d.block(e))
				}
			}
			return at
		}
		if len(d.lines) == 0 {
			d.lines = []string{"# Tasks"}
		}
		if d.lines[len(d.lines)-1] != "" {
			d.lines = append(d.lines, "")
		}
		d.lines = append(d.lines, "## "+string(s))
		d.trailing = true
	}
}

// Add appends a task with a short title; a non-empty prompt is stored hidden under it.
func (d *Doc) Add(s Section, text, prompt string) string {
	id := newID()
	at := d.insertAt(s)
	lines := []string{format(Task{ID: id, Text: oneLine(text)})}
	if prompt != "" {
		lines = append(lines, promptLine(prompt))
	}
	d.splice(at, at, lines...)
	return id
}

func (d *Doc) Move(id string, s Section) error {
	e, err := d.find(id)
	if err != nil {
		return err
	}
	blk := d.block(e)
	d.splice(e.idx, e.idx+len(blk))
	at := d.insertAt(s)
	d.splice(at, at, blk...)
	return nil
}

func (d *Doc) Delete(id string) error {
	e, err := d.find(id)
	if err != nil {
		return err
	}
	d.splice(e.idx, e.idx+len(d.block(e)))
	return nil
}

func (d *Doc) SetDone(id string, done bool, result string) error {
	e, err := d.find(id)
	if err != nil {
		return err
	}
	e.Done = done
	repl := []string{format(e.Task)}
	if e.Prompt != "" {
		repl = append(repl, promptLine(e.Prompt))
	}
	if done && result != "" {
		repl = append(repl, "  - Result: "+oneLine(result))
	}
	d.splice(e.idx, e.idx+len(d.block(e)), repl...)
	return nil
}

func (d *Doc) SetSession(id, sessionID string) error {
	e, err := d.find(id)
	if err != nil {
		return err
	}
	e.SessionID = sessionID
	d.lines[e.idx] = format(e.Task)
	return nil
}

func (d *Doc) AssignIDs() bool {
	changed := false
	for _, e := range d.scan() {
		if e.ID == "" {
			d.lines[e.idx] += " <!-- orca:id=" + newID() + " -->"
			changed = true
		}
	}
	return changed
}
