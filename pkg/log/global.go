package log

import (
	"log/slog"
	"sync"
)

var globalLogger = struct {
	sync.RWMutex
	logger Logger
}{logger: NewLogger()}

func Global() Logger {
	globalLogger.RLock()
	defer globalLogger.RUnlock()
	return globalLogger.logger
}

func SetGlobal(l Logger) {
	globalLogger.Lock()
	defer globalLogger.Unlock()
	globalLogger.logger = l
	if l, ok := l.(*loggerExt); ok {
		if l, ok := l.l.(*logger); ok {
			slog.SetDefault(l.l)
		}
	}
}
