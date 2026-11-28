package worker

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"strings"
	"sync"
	"testing"
	"time"
)

// scriptedCounter fails on its first call, succeeds afterwards, and cancels
// the worker's context on its third call.
type scriptedCounter struct {
	mu     sync.Mutex
	calls  int
	cancel context.CancelFunc
}

func (c *scriptedCounter) Count(context.Context) (int64, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.calls++
	switch c.calls {
	case 1:
		return 0, errors.New("database down")
	case 3:
		c.cancel()
	}
	return 42, nil
}

// syncBuffer is a bytes.Buffer safe to write from the worker goroutine.
type syncBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *syncBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *syncBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

func TestRunUserCounter(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	counter := &scriptedCounter{cancel: cancel}
	logs := &syncBuffer{}

	done := make(chan struct{})
	go func() {
		defer close(done)
		RunUserCounter(ctx, counter, time.Millisecond, slog.New(slog.NewTextHandler(logs, nil)))
	}()

	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("worker did not stop after its context was cancelled")
	}

	out := logs.String()
	if !strings.Contains(out, "count users failed") {
		t.Errorf("failure was not logged: %s", out)
	}
	if got := strings.Count(out, `msg="user count" total=42`); got < 1 {
		t.Errorf("worker stopped after a failed count instead of retrying: %s", out)
	}
}
