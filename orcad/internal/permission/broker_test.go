package permission

import (
	"context"
	"encoding/json"
	"testing"
	"time"
)

func TestBrokerAskAnswer(t *testing.T) {
	got := make(chan Request, 1)
	b := NewBroker(func(r Request) { got <- r })
	res := make(chan Answer, 1)
	go func() { res <- b.Ask(context.Background(), "t1", "Write", json.RawMessage(`{"a":1}`)) }()

	var req Request
	select {
	case req = <-got:
	case <-time.After(2 * time.Second):
		t.Fatal("onRequest not fired")
	}
	if req.TaskID != "t1" || req.ToolName != "Write" || string(req.Input) != `{"a":1}` || len(req.ID) != 8 {
		t.Fatalf("bad request %+v", req)
	}
	if p := b.Pending(); len(p) != 1 || p[0].ID != req.ID {
		t.Fatalf("pending %+v", p)
	}
	if err := b.Answer(req.ID, Answer{Allow: true}); err != nil {
		t.Fatal(err)
	}
	select {
	case a := <-res:
		if !a.Allow {
			t.Fatalf("got %+v", a)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("Ask not unblocked")
	}
	if len(b.Pending()) != 0 {
		t.Fatal("pending not empty")
	}
	if b.Answer(req.ID, Answer{}) == nil {
		t.Fatal("unknown id should error")
	}
}

func TestBrokerCancel(t *testing.T) {
	b := NewBroker(nil)
	ctx, cancel := context.WithCancel(context.Background())
	res := make(chan Answer, 1)
	go func() { res <- b.Ask(ctx, "t", "Bash", nil) }()
	for len(b.Pending()) == 0 {
		time.Sleep(time.Millisecond)
	}
	cancel()
	a := <-res
	if a.Allow || a.Message != "cancelled" {
		t.Fatalf("got %+v", a)
	}
	if len(b.Pending()) != 0 {
		t.Fatal("pending not cleaned")
	}
}
