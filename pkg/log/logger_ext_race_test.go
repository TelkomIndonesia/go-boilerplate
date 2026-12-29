package log

import (
	"context"
	"io"
	"log/slog"
	"sync"
	"testing"
)

func TestLoggerExtEnabled(t *testing.T) {
	l := NewLogger(WithHandlers(slog.NewJSONHandler(io.Discard, nil)))
	if !l.Enabled(context.Background(), Level("info")) {
		t.Fatal("info level should be enabled")
	}
	if l.Enabled(context.Background(), Level("debug")) {
		t.Fatal("debug level should be disabled")
	}
}

func TestLoggerExtConcurrentAttrs(t *testing.T) {
	// Exercise a stored slice with spare capacity, regardless of allocator behavior.
	stored := make([]Attr, 1, 2)
	stored[0] = String("stored", "value")
	base := logger{l: slog.New(slog.NewJSONHandler(io.Discard, nil))}
	l := loggerExt{l: base, attrs: stored}

	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for j := 0; j < 100; j++ {
				l.Info(context.Background(), "message", String("call", "value"))
			}
		}()
	}
	wg.Wait()

	if got := stored[:cap(stored)][1]; got.attr.Key != "" {
		t.Fatalf("logging modified spare stored attribute: %v", got.attr)
	}
}
