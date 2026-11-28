package extract

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/axli16/orca/orcad/internal/llm"
	"github.com/axli16/orca/orcad/internal/tasks"
)

type fakeEx struct {
	calls []string
	out   []llm.Extracted
	err   error
}

func (f *fakeEx) ExtractTasks(_ context.Context, text string, _, _ []string) ([]llm.Extracted, error) {
	f.calls = append(f.calls, text)
	return f.out, f.err
}

func setup(t *testing.T, ex Extractor) (*Scanner, *tasks.Store, string) {
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "Orca"), 0o755); err != nil {
		t.Fatal(err)
	}
	st := tasks.NewStore(root, nil)
	return NewScanner(st, ex, filepath.Join(t.TempDir(), "state.json")), st, filepath.Join(t.TempDir(), "log.md")
}

func write(t *testing.T, p, s string, appendMode bool) {
	flag := os.O_CREATE | os.O_WRONLY | os.O_TRUNC
	if appendMode {
		flag = os.O_CREATE | os.O_WRONLY | os.O_APPEND
	}
	f, err := os.OpenFile(p, flag, 0o644)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if _, err := f.WriteString(s); err != nil {
		t.Fatal(err)
	}
}

func texts(t *testing.T, st *tasks.Store) map[string]string {
	ts, err := st.List()
	if err != nil {
		t.Fatal(err)
	}
	m := map[string]string{}
	for _, k := range ts {
		m[k.Text] = k.Project
	}
	return m
}

func TestRegexTasksUseHeadingProject(t *testing.T) {
	s, st, log := setup(t, &fakeEx{})
	write(t, log, "## Orca: stuff\n- [ ] Write protocol doc\n", false)
	n, err := s.Scan(context.Background(), log)
	if err != nil || n != 1 {
		t.Fatalf("n=%d err=%v", n, err)
	}
	if got := texts(t, st)["Write protocol doc"]; got != "Orca" {
		t.Fatalf("project %q", got)
	}
}

func TestOnlyNewTextScanned(t *testing.T) {
	ex := &fakeEx{}
	s, _, log := setup(t, ex)
	write(t, log, "first line\n", false)
	s.Scan(context.Background(), log)
	write(t, log, "second line\n", true)
	s.Scan(context.Background(), log)
	if len(ex.calls) != 2 || ex.calls[1] != "second line\n" {
		t.Fatalf("calls %q", ex.calls)
	}
}

func TestExtractorErrorKeepsOffset(t *testing.T) {
	ex := &fakeEx{err: errors.New("down")}
	s, st, log := setup(t, ex)
	write(t, log, "talked about things\n- [ ] Do X\n", false)
	n, err := s.Scan(context.Background(), log)
	if err == nil || n != 1 {
		t.Fatalf("n=%d err=%v", n, err)
	}
	ex.err = nil
	ex.out = []llm.Extracted{{Text: "Do Y", Project: "Nope"}}
	n, err = s.Scan(context.Background(), log)
	if err != nil || n != 1 {
		t.Fatalf("n=%d err=%v", n, err)
	}
	if ex.calls[0] != ex.calls[1] || !strings.Contains(ex.calls[1], "talked about things") {
		t.Fatalf("calls %q", ex.calls)
	}
	m := texts(t, st)
	if len(m) != 2 || m["Do Y"] != "_Inbox" {
		t.Fatalf("tasks %v", m)
	}
}

func TestDedupe(t *testing.T) {
	ex := &fakeEx{out: []llm.Extracted{{Text: "  do x ", Project: ""}, {Text: "DO X"}}}
	s, st, log := setup(t, ex)
	st.Add("Orca", tasks.Inbox, "Do X", "")
	write(t, log, "chat\n", false)
	n, err := s.Scan(context.Background(), log)
	if err != nil || n != 0 || len(texts(t, st)) != 1 {
		t.Fatalf("n=%d err=%v", n, err)
	}
}

func TestDedupeWithinScan(t *testing.T) {
	s, _, log := setup(t, &fakeEx{})
	write(t, log, "- [ ] A\n- [ ] a\n", false)
	if n, _ := s.Scan(context.Background(), log); n != 1 {
		t.Fatalf("n=%d", n)
	}
}

func TestTruncatedLogRescanned(t *testing.T) {
	ex := &fakeEx{}
	s, _, log := setup(t, ex)
	write(t, log, "a long first version of the log\n", false)
	s.Scan(context.Background(), log)
	write(t, log, "short\n", false)
	s.Scan(context.Background(), log)
	if len(ex.calls) != 2 || ex.calls[1] != "short\n" {
		t.Fatalf("calls %q", ex.calls)
	}
}

func TestHeadingFromProcessedText(t *testing.T) {
	s, st, log := setup(t, &fakeEx{})
	write(t, log, "## Orca\n", false)
	s.Scan(context.Background(), log)
	write(t, log, "- [ ] Later\n", true)
	s.Scan(context.Background(), log)
	if got := texts(t, st)["Later"]; got != "Orca" {
		t.Fatalf("project %q", got)
	}
}

func TestWhitespaceOnlySkipsExtractor(t *testing.T) {
	ex := &fakeEx{}
	s, _, log := setup(t, ex)
	write(t, log, "- [ ] A\n\n", false)
	if _, err := s.Scan(context.Background(), log); err != nil || len(ex.calls) != 0 {
		t.Fatalf("err=%v calls=%q", err, ex.calls)
	}
}

func TestMissingLog(t *testing.T) {
	s, _, log := setup(t, &fakeEx{})
	if _, err := s.Scan(context.Background(), log); err == nil {
		t.Fatal("want error")
	}
}

func TestPartialTrailingLineWaits(t *testing.T) {
	ex := &fakeEx{}
	s, st, log := setup(t, ex)
	write(t, log, "## Orca: x\n- [ ] Wri", false)
	if n, err := s.Scan(context.Background(), log); err != nil || n != 0 {
		t.Fatalf("n=%d err=%v", n, err)
	}
	write(t, log, "te doc\n", true)
	if n, err := s.Scan(context.Background(), log); err != nil || n != 1 {
		t.Fatalf("n=%d err=%v", n, err)
	}
	m := texts(t, st)
	if len(m) != 1 || m["Write doc"] != "Orca" {
		t.Fatalf("tasks %v", m)
	}
	for _, c := range ex.calls {
		if strings.Contains(c, "Wri") {
			t.Fatalf("extractor saw fragment: %q", ex.calls)
		}
	}
}

func TestBaselineSkipsExistingText(t *testing.T) {
	ex := &fakeEx{}
	s, st, log := setup(t, ex)
	write(t, log, "## Orca: x\n- [ ] Old\nold talk\n", false)
	if err := s.Baseline([]string{log}); err != nil {
		t.Fatal(err)
	}
	if n, err := s.Scan(context.Background(), log); err != nil || n != 0 || len(ex.calls) != 0 {
		t.Fatalf("n=%d err=%v calls=%q", n, err, ex.calls)
	}
	write(t, log, "- [ ] New\n", true)
	if n, err := s.Scan(context.Background(), log); err != nil || n != 1 {
		t.Fatalf("n=%d err=%v", n, err)
	}
	if m := texts(t, st); len(m) != 1 || m["New"] != "Orca" {
		t.Fatalf("tasks %v", m)
	}
}

func TestHeading(t *testing.T) {
	for in, want := range map[string]string{
		"## Project: Tyr (notes)": "Tyr",
		"## project: Tyr":         "Tyr",
		"## Orca: x":              "Orca",
		"## Sandman — step 2":     "Sandman",
		"## Orca\r":               "Orca",
	} {
		if got, ok := heading(in); !ok || got != want {
			t.Errorf("heading(%q) = %q, %v; want %q", in, got, ok, want)
		}
	}
}

func TestUserOnlyTasksGoToTheirSection(t *testing.T) {
	ex := &fakeEx{out: []llm.Extracted{
		{Text: "Build the macOS UI", Project: "Orca"},
		{Text: "Try the drag swim by hand", Project: "Orca", UserOnly: true},
	}}
	s, st, log := setup(t, ex)
	write(t, log, "notes\n", false)
	if n, err := s.Scan(context.Background(), log); err != nil || n != 2 {
		t.Fatalf("n=%d err=%v", n, err)
	}
	ts, err := st.List()
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]tasks.Section{}
	for _, k := range ts {
		got[k.Text] = k.Section
	}
	if got["Build the macOS UI"] != tasks.Inbox || got["Try the drag swim by hand"] != tasks.UserOnly {
		t.Fatalf("sections %v", got)
	}
}

type fakePrompter struct{ fakeEx }

func (*fakePrompter) BuildPrompt(_ context.Context, details, status string) (string, error) {
	return "PROMPT for " + details, nil
}

func TestExtractedTasksGetHiddenPrompts(t *testing.T) {
	ex := &fakePrompter{fakeEx{out: []llm.Extracted{
		{Text: "Build macOS UI", Details: "SwiftUI app with popover", Project: "Orca"},
		{Text: "Check it by hand", Details: "try the drag", Project: "Orca", UserOnly: true},
	}}}
	s, st, log := setup(t, ex)
	write(t, log, "notes\n", false)
	if _, err := s.Scan(context.Background(), log); err != nil {
		t.Fatal(err)
	}
	ts, err := st.List()
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]string{}
	for _, k := range ts {
		got[k.Text] = k.Prompt
	}
	if got["Build macOS UI"] != "PROMPT for SwiftUI app with popover" || got["Check it by hand"] != "try the drag" {
		t.Fatalf("prompts %v", got)
	}
}
