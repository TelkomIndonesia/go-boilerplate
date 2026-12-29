package logtest

import (
	"bytes"
	"context"
	"log/slog"
	"os"
	"strings"
	"sync"
	"testing"

	"github.com/telkomindonesia/go-boilerplate/pkg/log"
)

type logger struct {
	t   *testing.T
	l   log.Logger
	b   *bytes.Buffer
	s   *slog.Logger
	mux sync.Mutex
}

func NewLogger(t *testing.T) log.Logger {
	lvl := log.Level(os.Getenv("TEST_LOG_LEVEL"))
	b := &bytes.Buffer{}
	h := slog.NewTextHandler(b, &slog.HandlerOptions{Level: lvl})
	s := slog.New(h)
	return &logger{t: t, l: log.NewLogger(log.WithHandlers(h)), b: b, s: s}
}

func (l *logger) Enabled(context.Context, log.Level) bool {
	return true
}

func (l *logger) Debug(ctx context.Context, message string, attrs ...log.Attr) {
	l.t.Helper()
	l.log(func(logger log.Logger) func(context.Context, string, ...log.Attr) { return logger.Debug }, l.t.Context(), message, attrs...)
}

func (l *logger) Info(ctx context.Context, message string, attrs ...log.Attr) {
	l.t.Helper()
	l.log(func(logger log.Logger) func(context.Context, string, ...log.Attr) { return logger.Info }, l.t.Context(), message, attrs...)
}

func (l *logger) Warn(ctx context.Context, message string, attrs ...log.Attr) {
	l.t.Helper()
	l.log(func(logger log.Logger) func(context.Context, string, ...log.Attr) { return logger.Warn }, l.t.Context(), message, attrs...)
}

func (l *logger) Error(ctx context.Context, message string, attrs ...log.Attr) {
	l.t.Helper()
	l.log(func(logger log.Logger) func(context.Context, string, ...log.Attr) { return logger.Error }, l.t.Context(), message, attrs...)
}

func (l *logger) Fatal(ctx context.Context, message string, attrs ...log.Attr) {
	l.t.Helper()
	l.log(func(logger log.Logger) func(context.Context, string, ...log.Attr) { return logger.Error }, l.t.Context(), message, attrs...)
	l.t.FailNow()
}

func (l *logger) log(selectMethod func(log.Logger) func(context.Context, string, ...log.Attr), ctx context.Context, message string, attrs ...log.Attr) {
	l.t.Helper()

	l.mux.Lock()
	defer l.mux.Unlock()

	selectMethod(l.l)(ctx, message, attrs...)
	s := l.b.String()
	if s != "" {
		l.t.Log(strings.TrimSpace(s))
	}
	l.b.Reset()
}

func (l *logger) WithAttrs(attrs ...log.Attr) log.Logger {
	l.t.Helper()

	l.mux.Lock()
	defer l.mux.Unlock()

	bc := make([]byte, l.b.Len())
	copy(bc, l.b.Bytes())
	b := bytes.NewBuffer(bc)
	h := slog.NewTextHandler(b, &slog.HandlerOptions{})
	s := slog.New(slog.NewTextHandler(b, &slog.HandlerOptions{}))

	nl := &logger{
		t: l.t,
		l: log.NewLogger(log.WithHandlers(h)).WithAttrs(attrs...),
		b: b,
		s: s,
	}

	return nl
}

func (l *logger) WithTrace() log.Logger {
	l.t.Helper()
	l.mux.Lock()
	defer l.mux.Unlock()
	l.l = l.l.WithTrace()
	return l
}
