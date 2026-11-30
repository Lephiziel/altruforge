// Package codex implements the pinned Codex app-server JSON-RPC v2 subset.
package codex

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"
	"sync"
)

const ProtocolVersion = "2"

type rpcMessage struct {
	ID     json.RawMessage `json:"id,omitempty"`
	Method string          `json:"method,omitempty"`
	Params json.RawMessage `json:"params,omitempty"`
	Result json.RawMessage `json:"result,omitempty"`
	Error  *rpcError       `json:"error,omitempty"`
}

type rpcError struct {
	Code    int             `json:"code"`
	Message string          `json:"message"`
	Data    json.RawMessage `json:"data,omitempty"`
}

type wire struct {
	in        io.WriteCloser
	out       io.ReadCloser
	mu        sync.Mutex
	waiters   map[int64]chan rpcMessage
	nextID    int64
	notify    chan rpcMessage
	done      chan error
	closeOnce sync.Once
}

type client interface {
	call(context.Context, string, any) (json.RawMessage, error)
	send(any) error
	notifications() <-chan rpcMessage
	failures() <-chan error
}

func newWire(in io.WriteCloser, out io.ReadCloser) *wire {
	w := &wire{in: in, out: out, waiters: map[int64]chan rpcMessage{}, notify: make(chan rpcMessage, 32), done: make(chan error, 1)}
	go w.readLoop()
	return w
}

func (w *wire) notifications() <-chan rpcMessage { return w.notify }
func (w *wire) failures() <-chan error           { return w.done }

func (w *wire) readLoop() {
	s := bufio.NewScanner(w.out)
	s.Buffer(make([]byte, 4096), 8<<20)
	for s.Scan() {
		var m rpcMessage
		if err := json.Unmarshal(s.Bytes(), &m); err != nil {
			w.done <- fmt.Errorf("malformed app-server message")
			return
		}
		if len(m.ID) != 0 {
			var id int64
			if json.Unmarshal(m.ID, &id) != nil {
				w.done <- errors.New("malformed app-server response id")
				return
			}
			w.mu.Lock()
			ch := w.waiters[id]
			delete(w.waiters, id)
			w.mu.Unlock()
			if ch != nil {
				ch <- m
			}
			continue
		}
		select {
		case w.notify <- m:
		default:
			w.done <- errors.New("app-server notification buffer exceeded")
			return
		}
	}
	if err := s.Err(); err != nil {
		w.done <- fmt.Errorf("read app-server stream")
	} else {
		w.done <- io.EOF
	}
}

func (w *wire) send(v any) error {
	return w.sendContext(context.Background(), v)
}

func (w *wire) sendContext(ctx context.Context, v any) error {
	b, err := json.Marshal(v)
	if err != nil {
		return err
	}
	writeDone := make(chan error, 1)
	go func() {
		w.mu.Lock()
		defer w.mu.Unlock()
		_, writeErr := w.in.Write(append(b, '\n'))
		writeDone <- writeErr
	}()
	select {
	case err = <-writeDone:
		if err != nil {
			return errors.New("write app-server request")
		}
		return nil
	case <-ctx.Done():
		// Closing the owned pipe unblocks an in-flight Write. The app-server is
		// no longer usable after a cancelled/partial JSON-RPC request.
		w.closeTransport()
		return ctx.Err()
	}
}

func (w *wire) closeTransport() {
	w.closeOnce.Do(func() {
		_ = w.in.Close()
		_ = w.out.Close()
	})
}

func (w *wire) call(ctx context.Context, method string, params any) (json.RawMessage, error) {
	w.mu.Lock()
	w.nextID++
	id := w.nextID
	ch := make(chan rpcMessage, 1)
	w.waiters[id] = ch
	w.mu.Unlock()
	if err := w.sendContext(ctx, map[string]any{"id": id, "method": method, "params": params}); err != nil {
		w.mu.Lock()
		delete(w.waiters, id)
		w.mu.Unlock()
		return nil, err
	}
	select {
	case m := <-ch:
		if m.Error != nil {
			return nil, classifyError(m.Error)
		}
		if len(m.Result) == 0 {
			return nil, errors.New("app-server response omitted result")
		}
		return m.Result, nil
	case <-ctx.Done():
		w.mu.Lock()
		delete(w.waiters, id)
		w.mu.Unlock()
		return nil, ctx.Err()
	case <-w.done:
		return nil, errors.New("Codex app-server exited before responding")
	}
}

func classifyError(e *rpcError) error {
	// Do not retain provider payloads: their data may contain private user content.
	text := e.Message
	switch {
	case containsAny(text, "auth", "login", "unauthorized", "credential"):
		return ErrAuthentication
	case containsAny(text, "quota", "rate limit", "usage limit", "billing"):
		return ErrQuota
	default:
		return fmt.Errorf("Codex app-server request failed (code %d)", e.Code)
	}
}

func containsAny(s string, parts ...string) bool {
	for _, p := range parts {
		if strings.Contains(strings.ToLower(s), p) {
			return true
		}
	}
	return false
}
