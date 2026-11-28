package tasks

import (
	"errors"
	"strings"
	"testing"
)

const crlfDoc = "# Tasks\r\n\r\nfree text\r\n\r\n## Inbox\r\n- [ ] no id\r\n- [ ] one <!-- orca:id=aaaaaaaa -->\r\n\r\n## Active\r\n- [x] two <!-- orca:id=0b12aa34 session=3e1f3e1f-3e1f-3e1f-3e1f-3e1f3e1f3e1f -->\r\n  - Result: Fixed it.\r\n\r\n## Notes\r\n- [ ] note\r\n\r\n## Backlog\r\n"

func TestRoundTripUntouched(t *testing.T) {
	for _, in := range []string{crlfDoc, strings.TrimSuffix(crlfDoc, "\r\n"), "", "a\nb\n", "a\nb"} {
		if got := string(Parse("p", []byte(in)).Bytes()); got != in {
			t.Errorf("got %q want %q", got, in)
		}
	}
}

func TestTasksParse(t *testing.T) {
	ts := Parse("proj", []byte(crlfDoc)).Tasks()
	if len(ts) != 3 {
		t.Fatalf("got %d tasks: %+v", len(ts), ts)
	}
	want := Task{ID: "0b12aa34", Project: "proj", Text: "two", Section: Active, Done: true,
		Result: "Fixed it.", SessionID: "3e1f3e1f-3e1f-3e1f-3e1f-3e1f3e1f3e1f"}
	if ts[2] != want {
		t.Errorf("got %+v", ts[2])
	}
	if ts[1].ID != "aaaaaaaa" || ts[1].Section != Inbox || ts[1].Text != "one" {
		t.Errorf("got %+v", ts[1])
	}
}

func TestMoveKeepsResult(t *testing.T) {
	d := Parse("p", []byte(crlfDoc))
	if err := d.Move("0b12aa34", Backlog); err != nil {
		t.Fatal(err)
	}
	blk := "- [x] two <!-- orca:id=0b12aa34 session=3e1f3e1f-3e1f-3e1f-3e1f-3e1f3e1f3e1f -->\r\n  - Result: Fixed it.\r\n"
	want := strings.Replace(crlfDoc, blk, "", 1) + blk
	if got := string(d.Bytes()); got != want {
		t.Errorf("got %q\nwant %q", got, want)
	}
}

func TestDeleteRemovesResult(t *testing.T) {
	d := Parse("p", []byte(crlfDoc))
	if err := d.Delete("0b12aa34"); err != nil {
		t.Fatal(err)
	}
	if got := string(d.Bytes()); strings.Contains(got, "two") || strings.Contains(got, "Fixed") {
		t.Errorf("got %q", got)
	}
}

func TestSetDone(t *testing.T) {
	d := Parse("p", []byte("## Active\n- [ ] x <!-- orca:id=aaaaaaaa -->\n"))
	if err := d.SetDone("aaaaaaaa", true, "ok"); err != nil {
		t.Fatal(err)
	}
	if got, want := string(d.Bytes()), "## Active\n- [x] x <!-- orca:id=aaaaaaaa -->\n  - Result: ok\n"; got != want {
		t.Errorf("got %q", got)
	}
	if err := d.SetDone("aaaaaaaa", false, ""); err != nil {
		t.Fatal(err)
	}
	if got, want := string(d.Bytes()), "## Active\n- [ ] x <!-- orca:id=aaaaaaaa -->\n"; got != want {
		t.Errorf("got %q", got)
	}
}

func TestSetSession(t *testing.T) {
	d := Parse("p", []byte("## Active\n- [ ] x <!-- orca:id=aaaaaaaa -->\n"))
	s := "3e1f3e1f-3e1f-3e1f-3e1f-3e1f3e1f3e1f"
	if err := d.SetSession("aaaaaaaa", s); err != nil {
		t.Fatal(err)
	}
	if got := d.Tasks()[0].SessionID; got != s {
		t.Errorf("got %q", got)
	}
}

func TestAddCreatesMissingSection(t *testing.T) {
	d := Parse("p", []byte("## Active\n- [ ] a <!-- orca:id=aaaaaaaa -->\n"))
	id := d.Add(Inbox, "new", "")
	want := "## Active\n- [ ] a <!-- orca:id=aaaaaaaa -->\n\n## Inbox\n- [ ] new <!-- orca:id=" + id + " -->\n"
	if got := string(d.Bytes()); got != want {
		t.Errorf("got %q want %q", got, want)
	}
	e := Parse("p", nil)
	e.Add(Active, "z", "")
	if !strings.HasPrefix(string(e.Bytes()), "# Tasks\n\n## Active\n- [ ] z") {
		t.Errorf("got %q", e.Bytes())
	}
}

func TestAssignIDs(t *testing.T) {
	d := Parse("p", []byte("## Active\r\n- [ ] no id\r\n"))
	if !d.AssignIDs() {
		t.Fatal("expected change")
	}
	ts := d.Tasks()
	if len(ts[0].ID) != 8 || ts[0].Text != "no id" {
		t.Errorf("got %+v", ts[0])
	}
	if d.AssignIDs() {
		t.Error("second call changed")
	}
}

func TestNotFound(t *testing.T) {
	d := Parse("p", []byte("## Active\n"))
	if err := d.Move("deadbeef", Active); !errors.Is(err, ErrNotFound) {
		t.Errorf("got %v", err)
	}
}

func TestMultilineIsSingleLine(t *testing.T) {
	d := Parse("p", []byte("## Active\n"))
	id := d.Add(Active, "a\r\n## Inbox\n- [ ] x", "")
	if err := d.SetDone(id, true, "r1\n## Backlog\n- [ ] y"); err != nil {
		t.Fatal(err)
	}
	if n := strings.Count(string(d.Bytes()), "\n"); n != 3 {
		t.Errorf("got %d lines: %q", n, d.Bytes())
	}
	if ts := d.Tasks(); len(ts) != 1 || ts[0].Section != Active || !strings.HasPrefix(ts[0].Result, "r1 ## Backlog") {
		t.Errorf("got %+v", ts)
	}
}

func TestHiddenPromptRoundTrip(t *testing.T) {
	d := Parse("Orca", []byte("# Tasks\n\n## Inbox\n"))
	prompt := "## Goal\nShip it -->\n\"quoted\""
	id := d.Add(Inbox, "Ship it", prompt)
	if strings.Count(string(d.Bytes()), "\n") != 5 { // the prompt is one line
		t.Fatalf("doc:\n%s", d.Bytes())
	}
	if err := d.SetDone(id, true, "ok"); err != nil {
		t.Fatal(err)
	}
	e := Parse("Orca", d.Bytes())
	ts := e.Tasks()
	if len(ts) != 1 || ts[0].Text != "Ship it" || ts[0].Prompt != prompt || ts[0].Result != "ok" {
		t.Fatalf("tasks %+v", ts)
	}
	e.Add(Inbox, "Next", "")
	if err := e.Delete(id); err != nil {
		t.Fatal(err)
	}
	if got := string(e.Bytes()); strings.Contains(got, "orca:prompt") || strings.Contains(got, "Result") {
		t.Fatalf("delete left lines:\n%s", got)
	}
}
