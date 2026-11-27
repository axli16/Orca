package vaultgit

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

func git(t *testing.T, dir string, args ...string) string {
	t.Helper()
	out, err := exec.Command("git", append([]string{"-C", dir}, args...)...).CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
	return strings.TrimSpace(string(out))
}

func setup(t *testing.T) (origin, a, b string) {
	t.Helper()
	root := t.TempDir()
	origin = filepath.Join(root, "origin.git")
	git(t, root, "init", "--bare", "-b", "main", origin)
	clone := func(name string) string {
		d := filepath.Join(root, name)
		git(t, root, "clone", "-c", "core.autocrlf=false", origin, d)
		git(t, d, "config", "user.name", name)
		git(t, d, "config", "user.email", name+"@example.com")
		git(t, d, "config", "core.autocrlf", "false")
		return d
	}
	a = clone("a")
	git(t, a, "checkout", "-B", "main")
	write(t, filepath.Join(a, "10_Projects/Orca/Tasks.md"), "line\n")
	write(t, filepath.Join(a, "other.md"), "x\n")
	git(t, a, "add", "-A")
	git(t, a, "commit", "-m", "init")
	git(t, a, "push", "origin", "main")
	b = clone("b")
	return
}

func write(t *testing.T, p, s string) {
	t.Helper()
	os.MkdirAll(filepath.Dir(p), 0o755)
	if err := os.WriteFile(p, []byte(s), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestFlushCommitsAndPushes(t *testing.T) {
	_, a, b := setup(t)
	var sts []Status
	s := New(a, time.Hour, func(st Status) { sts = append(sts, st) })
	tf := filepath.Join(a, "10_Projects/Orca/Tasks.md")
	write(t, tf, "from A\n")
	write(t, filepath.Join(a, "other.md"), "dirty, must not be committed\n")
	s.Changed(tf) // absolute path
	if err := s.Flush(); err != nil {
		t.Fatal(err)
	}
	git(t, b, "pull")
	got, _ := os.ReadFile(filepath.Join(b, "10_Projects/Orca/Tasks.md"))
	if string(got) != "from A\n" {
		t.Fatalf("B sees %q", got)
	}
	if files := git(t, b, "show", "--name-only", "--format=", "HEAD"); files != "10_Projects/Orca/Tasks.md" {
		t.Fatalf("commit files: %q", files)
	}
	if len(sts) == 0 || !sts[len(sts)-1].OK {
		t.Fatalf("statuses: %v", sts)
	}
}

func TestConflictPausesSync(t *testing.T) {
	origin, a, b := setup(t)
	var mu sync.Mutex
	var sts []Status
	s := New(a, 20*time.Millisecond, func(st Status) { mu.Lock(); sts = append(sts, st); mu.Unlock() })
	rel := "10_Projects/Orca/Tasks.md"
	write(t, filepath.Join(b, rel), "from B\n")
	git(t, b, "commit", "-am", "b")
	git(t, b, "push", "origin", "HEAD:main")
	before := git(t, origin, "rev-parse", "main")

	write(t, filepath.Join(a, rel), "from A\n")
	s.Changed(rel)
	if err := s.Flush(); err == nil {
		t.Fatal("expected conflict error")
	}
	mu.Lock()
	if len(sts) == 0 || sts[len(sts)-1].OK || sts[len(sts)-1].Message == "" {
		t.Fatalf("statuses: %v", sts)
	}
	n := len(sts)
	mu.Unlock()
	if got, _ := os.ReadFile(filepath.Join(a, rel)); string(got) != "from A\n" {
		t.Fatalf("A file: %q", got)
	}
	for _, d := range []string{"rebase-merge", "rebase-apply"} {
		if _, err := os.Stat(filepath.Join(a, ".git", d)); err == nil {
			t.Fatalf("%s exists", d)
		}
	}
	if git(t, origin, "rev-parse", "main") != before {
		t.Fatal("origin changed")
	}
	s.Changed(rel)
	time.Sleep(150 * time.Millisecond)
	mu.Lock()
	if len(sts) != n {
		t.Fatal("synced while paused")
	}
	mu.Unlock()
}

func TestDebounce(t *testing.T) {
	origin, a, _ := setup(t)
	s := New(a, 50*time.Millisecond, nil)
	tf := filepath.Join(a, "10_Projects/Orca/Tasks.md")
	for _, c := range []string{"1\n", "2\n", "3\n"} {
		write(t, tf, c)
		s.Changed(tf)
		time.Sleep(10 * time.Millisecond)
	}
	var n string
	for i := 0; i < 100 && n != "2"; i++ { // git is slow on Windows; poll
		time.Sleep(50 * time.Millisecond)
		n = git(t, origin, "rev-list", "--count", "main")
	}
	time.Sleep(300 * time.Millisecond) // a wrongly split debounce would add a 3rd commit
	n = git(t, origin, "rev-list", "--count", "main")
	if n != "2" {
		t.Fatalf("commits on origin: %s (want init + 1)", n)
	}
}

func TestRefusesDuringForeignRebase(t *testing.T) {
	origin, a, b := setup(t)
	write(t, filepath.Join(b, "other.md"), "from B\n")
	git(t, b, "commit", "-am", "b")
	git(t, b, "push", "origin", "HEAD:main")
	write(t, filepath.Join(a, "other.md"), "from A\n")
	git(t, a, "commit", "-am", "a")
	_ = exec.Command("git", "-C", a, "pull", "--rebase").Run() // stops on conflict
	if _, err := os.Stat(filepath.Join(a, ".git", "rebase-merge")); err != nil {
		t.Fatalf("setup: no stopped rebase: %v", err)
	}
	otherBefore, _ := os.ReadFile(filepath.Join(a, "other.md"))
	headBefore := git(t, a, "rev-parse", "HEAD")
	originBefore := git(t, origin, "rev-parse", "main")

	var last Status
	s := New(a, time.Hour, func(st Status) { last = st })
	tf := filepath.Join(a, "10_Projects/Orca/Tasks.md")
	write(t, tf, "from orca\n")
	s.Changed(tf)
	if err := s.Flush(); err == nil {
		t.Fatal("expected error")
	}
	if last.OK || last.Message == "" {
		t.Fatalf("status: %v", last)
	}
	if _, err := os.Stat(filepath.Join(a, ".git", "rebase-merge")); err != nil {
		t.Fatal("foreign rebase was aborted")
	}
	if got, _ := os.ReadFile(filepath.Join(a, "other.md")); string(got) != string(otherBefore) {
		t.Fatal("other.md changed")
	}
	if git(t, a, "rev-parse", "HEAD") != headBefore || git(t, origin, "rev-parse", "main") != originBefore {
		t.Fatal("commit created or origin changed")
	}
}

func TestRefusesOffMain(t *testing.T) {
	origin, a, _ := setup(t)
	git(t, a, "checkout", "-b", "side")
	headBefore := git(t, a, "rev-parse", "HEAD")
	originBefore := git(t, origin, "rev-parse", "main")
	s := New(a, time.Hour, nil)
	tf := filepath.Join(a, "10_Projects/Orca/Tasks.md")
	write(t, tf, "from orca\n")
	s.Changed(tf)
	if err := s.Flush(); err == nil {
		t.Fatal("expected error")
	}
	if git(t, a, "rev-parse", "HEAD") != headBefore || git(t, origin, "rev-parse", "main") != originBefore {
		t.Fatal("commit created or origin changed")
	}
}

func TestDirtyFileChangedUpstreamRefuses(t *testing.T) {
	origin, a, b := setup(t)
	write(t, filepath.Join(b, "other.md"), "from B\n")
	git(t, b, "commit", "-am", "b")
	git(t, b, "push", "origin", "HEAD:main")
	before := git(t, origin, "rev-parse", "main")

	write(t, filepath.Join(a, "other.md"), "user edit\n") // uncommitted
	s := New(a, time.Hour, nil)
	tf := filepath.Join(a, "10_Projects/Orca/Tasks.md")
	write(t, tf, "from orca\n")
	s.Changed(tf)
	err := s.Flush()
	if err == nil || !strings.Contains(err.Error(), "other.md") {
		t.Fatalf("err = %v", err)
	}
	if got, _ := os.ReadFile(filepath.Join(a, "other.md")); string(got) != "user edit\n" {
		t.Fatalf("other.md = %q", got)
	}
	if st := git(t, a, "stash", "list"); st != "" {
		t.Fatalf("stash: %q", st)
	}
	if u := git(t, a, "diff", "--name-only", "--diff-filter=U"); u != "" {
		t.Fatalf("unmerged: %q", u)
	}
	if git(t, origin, "rev-parse", "main") != before {
		t.Fatal("origin changed")
	}
}

func TestDirtyUnrelatedFileKept(t *testing.T) {
	origin, a, b := setup(t)
	write(t, filepath.Join(b, "b.md"), "new from B\n")
	git(t, b, "add", "b.md")
	git(t, b, "commit", "-m", "b")
	git(t, b, "push", "origin", "HEAD:main")

	write(t, filepath.Join(a, "other.md"), "user edit\n") // uncommitted
	s := New(a, time.Hour, nil)
	tf := filepath.Join(a, "10_Projects/Orca/Tasks.md")
	write(t, tf, "from orca\n")
	s.Changed(tf)
	if err := s.Flush(); err != nil {
		t.Fatal(err)
	}
	if got, _ := os.ReadFile(filepath.Join(a, "other.md")); string(got) != "user edit\n" {
		t.Fatalf("other.md = %q", got)
	}
	if st := git(t, a, "stash", "list"); st != "" {
		t.Fatalf("stash: %q", st)
	}
	if files := git(t, origin, "show", "--name-only", "--format=", "main"); files != "10_Projects/Orca/Tasks.md" {
		t.Fatalf("pushed commit files: %q", files)
	}
	if git(t, origin, "rev-list", "--count", "main") != "3" {
		t.Fatal("want init + b + orca on origin")
	}
}

func TestDirtyFileRenamedUpstreamRefuses(t *testing.T) {
	origin, a, b := setup(t)
	git(t, b, "mv", "other.md", "renamed.md")
	git(t, b, "commit", "-m", "rename")
	git(t, b, "push", "origin", "HEAD:main")
	before := git(t, origin, "rev-parse", "main")

	write(t, filepath.Join(a, "other.md"), "user edit\n") // uncommitted
	s := New(a, time.Hour, nil)
	tf := filepath.Join(a, "10_Projects/Orca/Tasks.md")
	write(t, tf, "from orca\n")
	s.Changed(tf)
	err := s.Flush()
	if err == nil || !strings.Contains(err.Error(), "other.md") {
		t.Fatalf("err = %v", err)
	}
	if got, _ := os.ReadFile(filepath.Join(a, "other.md")); string(got) != "user edit\n" {
		t.Fatalf("other.md = %q", got)
	}
	if st := git(t, a, "stash", "list"); st != "" {
		t.Fatalf("stash: %q", st)
	}
	if u := git(t, a, "diff", "--name-only", "--diff-filter=U"); u != "" {
		t.Fatalf("unmerged: %q", u)
	}
	if git(t, origin, "rev-parse", "main") != before {
		t.Fatal("origin changed")
	}
}

func TestRefusesWithUnmergedPaths(t *testing.T) {
	origin, a, _ := setup(t)
	write(t, filepath.Join(a, "other.md"), "stashed\n")
	git(t, a, "stash")
	write(t, filepath.Join(a, "other.md"), "committed\n")
	git(t, a, "commit", "-am", "a")
	_ = exec.Command("git", "-C", a, "stash", "pop").Run() // conflicts, no op state
	if u := git(t, a, "diff", "--name-only", "--diff-filter=U"); u != "other.md" {
		t.Fatalf("setup: unmerged = %q", u)
	}
	headBefore := git(t, a, "rev-parse", "HEAD")
	originBefore := git(t, origin, "rev-parse", "main")

	s := New(a, time.Hour, nil)
	tf := filepath.Join(a, "10_Projects/Orca/Tasks.md")
	write(t, tf, "from orca\n")
	s.Changed(tf)
	if err := s.Flush(); err == nil || !strings.Contains(err.Error(), "other.md") {
		t.Fatalf("err = %v", err)
	}
	if git(t, a, "rev-parse", "HEAD") != headBefore || git(t, origin, "rev-parse", "main") != originBefore {
		t.Fatal("commit created or origin changed")
	}
}

// Real vaults have core.autocrlf=true; git then warns on stderr about dirty LF files.
func TestWarningsDoNotPauseSync(t *testing.T) {
	_, a, _ := setup(t)
	git(t, a, "config", "core.autocrlf", "true")
	rel := "10_Projects/Orca/Tasks.md"
	write(t, filepath.Join(a, "other.md"), "dirty LF\n")
	write(t, filepath.Join(a, rel), "from A\n")
	s := New(a, time.Hour, nil)
	s.Changed(rel)
	if err := s.Flush(); err != nil {
		t.Fatal(err)
	}
}
