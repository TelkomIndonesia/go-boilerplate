package oteloader

import (
	"context"
	"sync"
	"testing"

	"github.com/telkomindonesia/go-boilerplate/pkg/log"
)

// discardLogger allows concurrent calls without introducing shared output state.
type discardLogger struct{}

func (discardLogger) Enabled(context.Context, log.Level) bool    { return true }
func (discardLogger) Debug(context.Context, string, ...log.Attr) {}
func (discardLogger) Info(context.Context, string, ...log.Attr)  {}
func (discardLogger) Warn(context.Context, string, ...log.Attr)  {}
func (discardLogger) Error(context.Context, string, ...log.Attr) {}
func (discardLogger) Fatal(context.Context, string, ...log.Attr) {}
func (l discardLogger) WithAttrs(...log.Attr) log.Logger         { return l }
func (l discardLogger) WithTrace() log.Logger                    { return l }

func TestLoggerWithValuesDoesNotShareAppendStorage(t *testing.T) {
	fields := make([]any, 2, 8)
	copy(fields, []any{"parent", "value"})
	parent := logger{l: discardLogger{}, fields: fields}
	first := parent.WithValues("first", 1).(logger)
	second := parent.WithValues("second", 2).(logger)
	if first.fields[2] != "first" || first.fields[3] != 1 {
		t.Fatalf("first logger fields changed: %v", first.fields)
	}
	if second.fields[2] != "second" || second.fields[3] != 2 {
		t.Fatalf("unexpected second logger fields: %v", second.fields)
	}
}

func TestLoggerConcurrentFieldAppends(t *testing.T) {
	fields := make([]any, 2, 8)
	copy(fields, []any{"parent", "value"})
	parent := logger{l: discardLogger{}, fields: fields}
	var wg sync.WaitGroup
	for i := range 8 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for range 100 {
				parent.Info(0, "info", "worker", i)
				parent.Error(nil, "error", "worker", i)
				parent.WithValues("worker", i)
			}
		}()
	}
	wg.Wait()
}
