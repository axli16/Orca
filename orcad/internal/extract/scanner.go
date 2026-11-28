package extract

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"

	"github.com/axli16/orca/orcad/internal/llm"
	"github.com/axli16/orca/orcad/internal/tasks"
)

type Extractor interface {
	ExtractTasks(ctx context.Context, logText string, existing, projects []string) ([]llm.Extracted, error)
}

// Prompter, when the extractor also is one, turns a task's details into the hidden run prompt.
type Prompter interface {
	BuildPrompt(ctx context.Context, taskText, projectStatus string) (string, error)
}

type Scanner struct {
	store     *tasks.Store
	ex        Extractor
	statePath string
	mu        sync.Mutex
}

func NewScanner(store *tasks.Store, ex Extractor, statePath string) *Scanner {
	return &Scanner{store: store, ex: ex, statePath: statePath}
}

var checkbox = regexp.MustCompile(`^\s*- \[ \] (.+)$`)

func norm(s string) string { return strings.ToLower(strings.TrimSpace(s)) }

// heading returns the project named by a "## " line: "## Project: Tyr (notes)",
// "## Orca: x" and "## Sandman — step 2" name Tyr, Orca and Sandman.
func heading(line string) (string, bool) {
	h, ok := strings.CutPrefix(strings.TrimRight(line, "\r"), "## ")
	if !ok {
		return "", false
	}
	h = strings.TrimSpace(h)
	if len(h) >= 8 && strings.EqualFold(h[:8], "project:") {
		h = h[8:]
	}
	for _, sep := range []string{":", " (", " —"} {
		h, _, _ = strings.Cut(h, sep)
	}
	return strings.TrimSpace(h), true
}

func (s *Scanner) loadState() (map[string]int64, error) {
	st := map[string]int64{}
	b, err := os.ReadFile(s.statePath)
	if errors.Is(err, os.ErrNotExist) {
		return st, nil
	}
	if err != nil {
		return nil, err
	}
	return st, json.Unmarshal(b, &st)
}

func (s *Scanner) saveState(st map[string]int64) error {
	b, err := json.Marshal(st)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(s.statePath), 0o755); err != nil {
		return err
	}
	tmp := s.statePath + ".tmp"
	if err := os.WriteFile(tmp, b, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, s.statePath)
}

// Baseline marks every complete line of the given logs as already scanned, so
// only text written later is scanned.
func (s *Scanner) Baseline(logPaths []string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	state, err := s.loadState()
	if err != nil {
		return err
	}
	for _, p := range logPaths {
		data, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		state[p] = int64(bytes.LastIndexByte(data, '\n') + 1) // offsets stay on line starts
	}
	return s.saveState(state)
}

func (s *Scanner) Scan(ctx context.Context, logPath string) (added int, err error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	data, err := os.ReadFile(logPath)
	if err != nil {
		return 0, err
	}
	state, err := s.loadState()
	if err != nil {
		return 0, err
	}
	off := state[logPath]
	if off > int64(len(data)) {
		off = 0
	}
	// Only complete lines: a half-written trailing line waits for its newline.
	end := bytes.LastIndexByte(data[off:], '\n')
	if end < 0 {
		return 0, nil
	}
	end += int(off) + 1
	old, text := string(data[:off]), string(data[off:end])

	projects, err := s.store.Projects()
	if err != nil {
		return 0, err
	}
	known := map[string]bool{}
	for _, p := range projects {
		known[p] = true
	}
	current := ""
	for _, l := range strings.Split(old, "\n") {
		if h, ok := heading(l); ok {
			current = h
		}
	}
	existing, err := s.store.List()
	if err != nil {
		return 0, err
	}
	seen := map[string]bool{}
	var existingTexts []string
	for _, t := range existing {
		seen[norm(t.Text)] = true
		existingTexts = append(existingTexts, t.Text)
	}
	add := func(project, text string, sec tasks.Section, prompt string) error {
		text = strings.TrimSpace(text)
		if text == "" || seen[norm(text)] {
			return nil
		}
		if !known[project] {
			project = "_Inbox"
		}
		if _, err := s.store.Add(project, sec, text, prompt); err != nil {
			return err
		}
		seen[norm(text)] = true
		added++
		return nil
	}

	var rest []string
	for _, l := range strings.SplitAfter(text, "\n") {
		if h, ok := heading(l); ok {
			current = h
		}
		if m := checkbox.FindStringSubmatch(strings.TrimRight(l, "\r\n")); m != nil {
			if err := add(current, m[1], tasks.Inbox, ""); err != nil {
				return added, err
			}
			continue
		}
		rest = append(rest, l)
	}

	if remaining := strings.Join(rest, ""); strings.TrimSpace(remaining) != "" {
		ext, err := s.ex.ExtractTasks(ctx, remaining, existingTexts, projects)
		if err != nil {
			return added, err
		}
		for _, e := range ext {
			sec, prompt := tasks.Inbox, e.Details
			if e.UserOnly {
				sec = tasks.UserOnly // never run: the details are kept as they are
			} else if p, ok := s.ex.(Prompter); ok && !seen[norm(e.Text)] && strings.TrimSpace(e.Details) != "" {
				if built, err := p.BuildPrompt(ctx, e.Details, s.store.Status(e.Project)); err == nil {
					prompt = built
				} // on failure the details still make a usable prompt
			}
			if err := add(e.Project, e.Text, sec, prompt); err != nil {
				return added, err
			}
		}
	}
	state[logPath] = int64(end)
	return added, s.saveState(state)
}
