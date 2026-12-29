package log

import (
	"sync"
	"testing"
)

func TestGlobalConcurrentReplacement(t *testing.T) {
	original := Global()
	t.Cleanup(func() { SetGlobal(original) })
	loggers := []Logger{NewLogger(), NewLogger().WithAttrs(String("name", "other"))}

	var wg sync.WaitGroup
	for i := range 8 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for j := 0; j < 1000; j++ {
				if i%2 == 0 {
					SetGlobal(loggers[j%len(loggers)])
				} else if Global() == nil {
					t.Error("Global returned nil")
					return
				}
			}
		}()
	}
	wg.Wait()
}
