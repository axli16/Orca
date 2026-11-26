// Package permission holds tool-permission requests until the user answers.
package permission

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"sync"
)

type Request struct {
	ID, TaskID, ToolName string
	Input                json.RawMessage
}

type Answer struct {
	Allow   bool
	Message string
}

type pending struct {
	req Request
	ch  chan Answer // buffered 1
}

type Broker struct {
	onRequest func(Request)
	mu        sync.Mutex
	order     []string
	byID      map[string]*pending
}

func NewBroker(onRequest func(Request)) *Broker {
	return &Broker{onRequest: onRequest, byID: map[string]*pending{}}
}

// Ask blocks until the request is answered; a done ctx yields deny "cancelled".
func (b *Broker) Ask(ctx context.Context, taskID, tool string, input json.RawMessage) Answer {
	p := &pending{req: Request{TaskID: taskID, ToolName: tool, Input: input}, ch: make(chan Answer, 1)}
	b.mu.Lock()
	for {
		var raw [4]byte
		rand.Read(raw[:])
		id := hex.EncodeToString(raw[:])
		if _, dup := b.byID[id]; !dup {
			p.req.ID = id
			break
		}
	}
	b.byID[p.req.ID] = p
	b.order = append(b.order, p.req.ID)
	b.mu.Unlock()

	if b.onRequest != nil {
		b.onRequest(p.req)
	}
	select {
	case a := <-p.ch:
		return a
	case <-ctx.Done():
		b.remove(p.req.ID)
		select { // an answer may have raced in
		case a := <-p.ch:
			return a
		default:
		}
		return Answer{Message: "cancelled"}
	}
}

func (b *Broker) remove(id string) *pending {
	b.mu.Lock()
	defer b.mu.Unlock()
	p := b.byID[id]
	if p == nil {
		return nil
	}
	delete(b.byID, id)
	for i, o := range b.order {
		if o == id {
			b.order = append(b.order[:i], b.order[i+1:]...)
			break
		}
	}
	return p
}

func (b *Broker) Answer(id string, a Answer) error {
	p := b.remove(id)
	if p == nil {
		return fmt.Errorf("no pending permission request %q", id)
	}
	p.ch <- a
	return nil
}

// Pending returns a copy of the open requests, oldest first.
func (b *Broker) Pending() []Request {
	b.mu.Lock()
	defer b.mu.Unlock()
	out := make([]Request, 0, len(b.order))
	for _, id := range b.order {
		out = append(out, b.byID[id].req)
	}
	return out
}
