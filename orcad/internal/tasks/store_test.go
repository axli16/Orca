package tasks

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func newTestStore(t *testing.T) (*Store, string, *[]string) {
	root := t.TempDir()
	for _, p := range []string{"Orca", "Sandman"} {
		if err := os.MkdirAll(filepath.Join(root, p), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	var writes []string
	return NewStore(root, func(p string) { writes = append(writes, p) }), root, &writes
}

func TestAddUnknownProjectGoesToInbox(t *testing.T) {
	s, root, _ := newTestStore(t)
	tk, err := s.Add("Nope", Inbox, "x", "")
	if err != nil {
		t.Fatal(err)
	}
	if tk.Project != "_Inbox" || tk.Text != "x" {
		t.Fatalf("got %+v", tk)
	}
	if _, err := os.Stat(filepath.Join(root, "_Inbox", "Tasks.md")); err != nil {
		t.Fatal(err)
	}
}

func TestListAcrossProjects(t *testing.T) {
	s, _, _ := newTestStore(t)
	s.Add("Orca", Active, "a", "")
	s.Add("Sandman", Backlog, "b", "")
	ts, err := s.List()
	if err != nil || len(ts) != 2 {
		t.Fatalf("%v %+v", err, ts)
	}
	got := map[string]string{}
	for _, tk := range ts {
		got[tk.Text] = tk.Project
	}
	if got["a"] != "Orca" || got["b"] != "Sandman" {
		t.Fatalf("got %v", got)
	}
}

func TestOpsByID(t *testing.T) {
	s, root, writes := newTestStore(t)
	s.Add("Orca", Inbox, "o", "")
	tk, _ := s.Add("Sandman", Inbox, "s", "")
	path := filepath.Join(root, "Sandman", "Tasks.md")
	*writes = nil
	if err := s.Move(tk.ID, Active); err != nil {
		t.Fatal(err)
	}
	if err := s.SetDone(tk.ID, true, "ok"); err != nil {
		t.Fatal(err)
	}
	if err := s.SetSession(tk.ID, "11111111-1111-1111-1111-111111111111"); err != nil {
		t.Fatal(err)
	}
	g, err := s.Get(tk.ID)
	if err != nil || g.Section != Active || !g.Done || g.Result != "ok" || g.SessionID == "" {
		t.Fatalf("%v %+v", err, g)
	}
	if len(*writes) != 3 || (*writes)[0] != path {
		t.Fatalf("writes %v", *writes)
	}
	if err := s.Delete(tk.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Get(tk.ID); err != ErrNotFound {
		t.Fatalf("want ErrNotFound, got %v", err)
	}
	if err := s.Move("deadbeef", Active); err != ErrNotFound {
		t.Fatalf("want ErrNotFound, got %v", err)
	}
}

func TestListAssignsIDs(t *testing.T) {
	s, root, _ := newTestStore(t)
	p := filepath.Join(root, "Orca", "Tasks.md")
	os.WriteFile(p, []byte("## Inbox\n- [ ] manual\n"), 0o644)
	ts, err := s.List()
	if err != nil || len(ts) != 1 || ts[0].ID == "" {
		t.Fatalf("%v %+v", err, ts)
	}
	b, _ := os.ReadFile(p)
	if !strings.Contains(string(b), "orca:id="+ts[0].ID) {
		t.Fatal("file not rewritten with id")
	}
}

func TestProjectsAlwaysHasInboxOnce(t *testing.T) {
	s, root, _ := newTestStore(t)
	os.Mkdir(filepath.Join(root, ".git"), 0o755)
	os.WriteFile(filepath.Join(root, "file.md"), nil, 0o644)
	ps, _ := s.Projects()
	if len(ps) != 3 {
		t.Fatalf("%v", ps)
	}
	s.Add("x", Inbox, "y", "")
	ps, _ = s.Projects()
	if len(ps) != 3 {
		t.Fatalf("%v", ps)
	}
}
