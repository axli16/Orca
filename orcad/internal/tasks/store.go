package tasks

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
)

const inboxProject = "_Inbox"

type Store struct {
	root    string
	onWrite func(path string)
	mu      sync.Mutex
}

func NewStore(projectsRoot string, onWrite func(path string)) *Store {
	return &Store{root: projectsRoot, onWrite: onWrite}
}

func (s *Store) path(project string) string { return filepath.Join(s.root, project, "Tasks.md") }

func (s *Store) projects() ([]string, error) {
	es, err := os.ReadDir(s.root)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	ps := []string{inboxProject}
	for _, e := range es {
		if e.IsDir() && !strings.HasPrefix(e.Name(), ".") && e.Name() != inboxProject {
			ps = append(ps, e.Name())
		}
	}
	return ps, nil
}

func (s *Store) Projects() ([]string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.projects()
}

// load parses a project's Tasks.md; a missing file is an empty doc.
func (s *Store) load(project string) (*Doc, error) {
	b, err := os.ReadFile(s.path(project))
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	return Parse(project, b), nil
}

func (s *Store) save(project string, d *Doc) error {
	p := s.path(project)
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		return err
	}
	tmp := p + ".tmp"
	if err := os.WriteFile(tmp, d.Bytes(), 0o644); err != nil {
		return err
	}
	if err := os.Rename(tmp, p); err != nil {
		return err
	}
	if s.onWrite != nil {
		s.onWrite(p)
	}
	return nil
}

func (s *Store) List() ([]Task, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	ps, err := s.projects()
	if err != nil {
		return nil, err
	}
	var all []Task
	for _, p := range ps {
		if _, err := os.Stat(s.path(p)); err != nil {
			continue
		}
		d, err := s.load(p)
		if err != nil {
			return nil, err
		}
		if d.AssignIDs() {
			if err := s.save(p, d); err != nil {
				return nil, err
			}
		}
		all = append(all, d.Tasks()...)
	}
	return all, nil
}

func (s *Store) Add(project string, sec Section, text, prompt string) (Task, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	ps, err := s.projects()
	if err != nil {
		return Task{}, err
	}
	known := false
	for _, p := range ps {
		known = known || p == project
	}
	if !known {
		project = inboxProject
	}
	d, err := s.load(project)
	if err != nil {
		return Task{}, err
	}
	id := d.Add(sec, text, prompt)
	if err := s.save(project, d); err != nil {
		return Task{}, err
	}
	for _, t := range d.Tasks() {
		if t.ID == id {
			return t, nil
		}
	}
	return Task{}, ErrNotFound
}

// edit applies fn to the doc holding id and saves it; ErrNotFound if none does.
func (s *Store) edit(id string, fn func(*Doc) error) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	ps, err := s.projects()
	if err != nil {
		return err
	}
	for _, p := range ps {
		d, err := s.load(p)
		if err != nil {
			return err
		}
		if err := fn(d); errors.Is(err, ErrNotFound) {
			continue
		} else if err != nil {
			return err
		}
		return s.save(p, d)
	}
	return ErrNotFound
}

func (s *Store) Move(id string, sec Section) error {
	return s.edit(id, func(d *Doc) error { return d.Move(id, sec) })
}

func (s *Store) Delete(id string) error {
	return s.edit(id, func(d *Doc) error { return d.Delete(id) })
}

func (s *Store) SetDone(id string, done bool, result string) error {
	return s.edit(id, func(d *Doc) error { return d.SetDone(id, done, result) })
}

func (s *Store) SetSession(id, sessionID string) error {
	return s.edit(id, func(d *Doc) error { return d.SetSession(id, sessionID) })
}

// Status is the project's _Project_Status.md, or "" if it has none.
func (s *Store) Status(project string) string {
	b, _ := os.ReadFile(filepath.Join(s.root, project, "_Project_Status.md"))
	return string(b)
}

func (s *Store) Get(id string) (Task, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	ps, err := s.projects()
	if err != nil {
		return Task{}, err
	}
	for _, p := range ps {
		d, err := s.load(p)
		if err != nil {
			return Task{}, err
		}
		for _, t := range d.Tasks() {
			if id != "" && t.ID == id {
				return t, nil
			}
		}
	}
	return Task{}, ErrNotFound
}
