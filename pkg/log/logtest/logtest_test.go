package logtest

import (
	"sync"
	"testing"

	"github.com/telkomindonesia/go-boilerplate/pkg/log"
)

func TestWithTraceConcurrentLogging(t *testing.T) {
	l := NewLogger(t)
	var wg sync.WaitGroup
	wg.Add(2)
	go func() {
		defer wg.Done()
		for range 100 {
			l.WithTrace()
		}
	}()
	go func() {
		defer wg.Done()
		for range 100 {
			l.Info(t.Context(), "concurrent", log.String("value", "test"))
		}
	}()
	wg.Wait()
}

func TestLogger(t *testing.T) {
	l := NewLogger(t)
	l.Info(t.Context(), "test")
	l.Info(t.Context(), "test2")
	t.Log("test")
}
