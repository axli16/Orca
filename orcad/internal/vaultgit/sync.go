// Package vaultgit pushes orcad's Tasks.md edits to the vault's git remote.
package vaultgit

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

type Status struct {
	OK      bool
	Message string
}

type Syncer struct {
	repo     string
	delay    time.Duration
	onStatus func(Status)

	flushMu sync.Mutex // serializes Flush and timer flushes

	mu      sync.Mutex // guards the fields below; never held while running git
	pending map[string]bool
	timer   *time.Timer
	paused  bool
}

func New(repo string, delay time.Duration, onStatus func(Status)) *Syncer {
	return &Syncer{repo: repo, delay: delay, onStatus: onStatus, pending: map[string]bool{}}
}

// Changed records path and (re)starts the debounce timer. It never blocks on git.
func (s *Syncer) Changed(path string) {
	if filepath.IsAbs(path) {
		if rel, err := filepath.Rel(s.repo, path); err == nil {
			path = rel
		}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.pending[filepath.ToSlash(path)] = true
	if s.paused {
		return
	}
	if s.timer != nil {
		s.timer.Stop()
	}
	s.timer = time.AfterFunc(s.delay, func() { _ = s.Flush() })
}

// Resume re-enables syncing after a failure and retries once there are pending paths.
func (s *Syncer) Resume() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.paused = false
	if len(s.pending) > 0 {
		if s.timer != nil {
			s.timer.Stop()
		}
		s.timer = time.AfterFunc(s.delay, func() { _ = s.Flush() })
	}
}

func (s *Syncer) git(args ...string) (string, error) {
	out, err := exec.Command("git", append([]string{"-C", s.repo}, args...)...).CombinedOutput()
	return strings.TrimSpace(string(out)), err
}

// Flush commits the pending paths, pull --rebase, and pushes to main. Any
// failure pauses syncing and reports via onStatus.
func (s *Syncer) Flush() error {
	s.flushMu.Lock()
	defer s.flushMu.Unlock()

	s.mu.Lock()
	if s.timer != nil {
		s.timer.Stop()
	}
	paths := make([]string, 0, len(s.pending))
	for p := range s.pending {
		paths = append(paths, p)
	}
	s.mu.Unlock()

	if err := s.sync(paths); err != nil {
		s.mu.Lock()
		s.paused = true
		s.mu.Unlock()
		if s.onStatus != nil {
			s.onStatus(Status{Message: err.Error()})
		}
		return err
	}
	s.mu.Lock()
	for _, p := range paths {
		delete(s.pending, p) // paths added during the flush stay for the next one
	}
	s.mu.Unlock()
	if s.onStatus != nil {
		s.onStatus(Status{OK: true})
	}
	return nil
}

// guard refuses to touch a repo that is mid-operation or not on main, so we
// never commit onto, or abort, someone else's rebase/merge.
func (s *Syncer) guard() error {
	if out, err := s.git("symbolic-ref", "-q", "HEAD"); err != nil || out != "refs/heads/main" {
		return errors.New("vault is not on branch main")
	}
	for _, n := range []string{"rebase-merge", "rebase-apply", "MERGE_HEAD", "CHERRY_PICK_HEAD", "REVERT_HEAD"} {
		out, err := s.git("rev-parse", "--git-path", n)
		if err != nil {
			return lastLine(out, err)
		}
		if !filepath.IsAbs(out) {
			out = filepath.Join(s.repo, out)
		}
		if _, err := os.Stat(out); err == nil {
			return errors.New("vault has a git operation in progress")
		}
	}
	return nil
}

func (s *Syncer) sync(paths []string) error {
	if err := s.guard(); err != nil {
		return err
	}
	// Commit before pulling so a conflict happens inside the rebase, which
	// --abort restores cleanly, instead of in an autostash pop that would
	// leave conflict markers in the user's files.
	if len(paths) > 0 {
		if out, err := s.git(append([]string{"add", "--"}, paths...)...); err != nil {
			return lastLine(out, err)
		}
		if _, err := s.git(append([]string{"diff", "--cached", "--quiet", "--"}, paths...)...); err != nil {
			// exit 1 = staged changes; commit only our paths
			if out, err := s.git(append([]string{"commit", "-m", "orca: update tasks", "--"}, paths...)...); err != nil {
				return lastLine(out, err)
			}
		}
	}
	if out, err := s.git("pull", "--rebase", "--autostash"); err != nil {
		_, _ = s.git("rebase", "--abort") // guard() proved no rebase existed, so this is ours
		return lastLine(out, err)
	}
	if out, err := s.git("push", "origin", "HEAD:main"); err != nil {
		return lastLine(out, err)
	}
	return nil
}

func lastLine(out string, err error) error {
	if out == "" {
		return err
	}
	lines := strings.Split(out, "\n")
	return errors.New(strings.TrimSpace(lines[len(lines)-1]))
}
