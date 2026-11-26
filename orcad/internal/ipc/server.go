// Package ipc is the newline-delimited JSON server between orcad and its UIs/helpers.
package ipc

import (
	"bufio"
	"encoding/json"
	"errors"
	"io"
	"net"
	"sync"
	"time"
)

const maxLine = 1 << 20

// writeTimeout bounds each write so a client that stops reading is dropped, not waited on.
var writeTimeout = 5 * time.Second

type Event struct {
	Event string `json:"event"`
	Data  any    `json:"data"`
}

type Handler func(op string, args json.RawMessage) (any, error)

type request struct {
	ID   json.RawMessage `json:"id"`
	Op   string          `json:"op"`
	Args json.RawMessage `json:"args"`
}

type reply struct {
	ID     json.RawMessage `json:"id"`
	OK     bool            `json:"ok"`
	Result any             `json:"result,omitempty"`
	Error  string          `json:"error,omitempty"`
}

type conn struct {
	c  net.Conn
	mu sync.Mutex // serializes writes
}

func (c *conn) write(v any) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.writeLocked(v)
}

// writeLocked requires c.mu held. A failed write closes the connection.
func (c *conn) writeLocked(v any) error {
	b, err := json.Marshal(v)
	if err != nil {
		return err
	}
	c.c.SetWriteDeadline(time.Now().Add(writeTimeout))
	if _, err = c.c.Write(append(b, '\n')); err != nil {
		c.c.Close()
	}
	return err
}

type Server struct {
	h         Handler
	onConnect func() []Event
	mu        sync.Mutex
	conns     map[*conn]struct{}
}

func NewServer(h Handler, onConnect func() []Event) *Server {
	return &Server{h: h, onConnect: onConnect, conns: map[*conn]struct{}{}}
}

// Listen listens on the per-user default address and returns it.
func Listen() (net.Listener, string, error) {
	addr, err := defaultAddr()
	if err != nil {
		return nil, "", err
	}
	l, err := ListenAt(addr)
	return l, addr, err
}

func Dial() (net.Conn, error) {
	addr, err := defaultAddr()
	if err != nil {
		return nil, err
	}
	return DialAt(addr)
}

// Serve accepts connections until the listener is closed.
func (s *Server) Serve(l net.Listener) error {
	for {
		nc, err := l.Accept()
		if err != nil {
			if errors.Is(err, net.ErrClosed) {
				return nil
			}
			return err
		}
		go s.handle(nc)
	}
}

func (s *Server) Broadcast(e Event) {
	s.mu.Lock()
	cs := make([]*conn, 0, len(s.conns))
	for c := range s.conns {
		cs = append(cs, c)
	}
	s.mu.Unlock()
	for _, c := range cs {
		if c.write(e) != nil {
			s.mu.Lock()
			delete(s.conns, c)
			s.mu.Unlock()
		}
	}
}

func (s *Server) handle(nc net.Conn) {
	c := &conn{c: nc}
	// Hold the write lock while registering so onConnect events precede any broadcast.
	c.mu.Lock()
	s.mu.Lock()
	s.conns[c] = struct{}{}
	s.mu.Unlock()
	defer func() {
		s.mu.Lock()
		delete(s.conns, c)
		s.mu.Unlock()
		nc.Close()
	}()
	if s.onConnect != nil {
		for _, e := range s.onConnect() {
			if c.writeLocked(e) != nil {
				break
			}
		}
	}
	c.mu.Unlock()

	r := bufio.NewReaderSize(nc, 64*1024)
	for {
		line, tooLong, err := readLine(r)
		if err != nil {
			return
		}
		if tooLong {
			c.write(reply{ID: json.RawMessage("null"), Error: "line too long"})
			continue
		}
		var req request
		if err := json.Unmarshal(line, &req); err != nil || req.Op == "" {
			id := req.ID
			if id == nil {
				id = json.RawMessage("null")
			}
			c.write(reply{ID: id, Error: "malformed request"})
			continue
		}
		go s.dispatch(c, req)
	}
}

func (s *Server) dispatch(c *conn, req request) {
	res, err := s.h(req.Op, req.Args)
	if err != nil {
		c.write(reply{ID: req.ID, Error: err.Error()})
		return
	}
	c.write(reply{ID: req.ID, OK: true, Result: res})
}

// readLine returns one line without its newline; lines over maxLine are drained and flagged.
func readLine(r *bufio.Reader) (line []byte, tooLong bool, err error) {
	for {
		chunk, err := r.ReadSlice('\n')
		if !tooLong {
			if len(line)+len(chunk) > maxLine+1 {
				tooLong, line = true, nil
			} else {
				line = append(line, chunk...)
			}
		}
		switch {
		case err == nil:
			if tooLong {
				return nil, true, nil
			}
			return line[:len(line)-1], false, nil
		case errors.Is(err, bufio.ErrBufferFull):
			continue
		default:
			if err == io.EOF {
				err = io.ErrUnexpectedEOF
			}
			return nil, false, err
		}
	}
}
