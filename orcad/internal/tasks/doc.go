// Package tasks parses and edits Tasks.md files, preserving every line it does not own.
package tasks

import (
	"crypto/rand"
	"encoding/hex"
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
}

var ErrNotFound = errors.New("task not found")

var (
	taskRe   = regexp.MustCompile(`^- \[( |x|X)\] (.*?)(?:\s*<!-- orca:id=([0-9a-f]{8})(?: session=([0-9a-f-]{36}))? -->)?\s*$`)
	resultRe = regexp.MustCompile(`^  - Result: (.*)$`)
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

// entry is a task line located in lines; res is the index of its Result line or -1.
type entry struct {
	Task
	idx, res int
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
			Done: m[1] != " ", SessionID: m[4]}, idx: i, res: -1}
		if i+1 < len(d.lines) {
			if r := resultRe.FindStringSubmatch(d.lines[i+1]); r != nil {
				e.Result, e.res = r[1], i+1
				i++
			}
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

func (d *Doc) block(e entry) []string {
	if e.res < 0 {
		return []string{d.lines[e.idx]}
	}
	return []string{d.lines[e.idx], d.lines[e.res]}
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
					at = e.idx + 1
					if e.res >= 0 {
						at = e.res + 1
					}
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

func (d *Doc) Add(s Section, text string) string {
	id := newID()
	at := d.insertAt(s)
	d.splice(at, at, format(Task{ID: id, Text: oneLine(text)}))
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
