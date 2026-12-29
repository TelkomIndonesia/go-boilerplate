package pubsubrt

import (
	"context"
	"errors"
	"iter"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

type startKV struct{ calls atomic.Int32 }

func (k *startKV) Start(ctx context.Context) error                 { k.calls.Add(1); <-ctx.Done(); return nil }
func (*startKV) Add(context.Context, string, string) error         { return nil }
func (*startKV) Members(context.Context, string) ([]string, error) { return nil, nil }
func (*startKV) Remove(context.Context, string, string) error      { return nil }

type failingStartKV struct {
	startKV
	err error
}

func (k *failingStartKV) Start(context.Context) error { return k.err }

type startPubSub struct{ calls atomic.Int32 }

func (p *startPubSub) Start(ctx context.Context) error { p.calls.Add(1); <-ctx.Done(); return nil }
func (*startPubSub) MessageQueue(ctx context.Context) (iter.Seq2[Message[int], error], error) {
	return func(func(Message[int], error) bool) { <-ctx.Done() }, nil
}
func (*startPubSub) WorkerChannel(ctx context.Context) (iter.Seq2[Message[int], error], error) {
	return func(func(Message[int], error) bool) { <-ctx.Done() }, nil
}
func (*startPubSub) PublishWorkerMessage(context.Context, string, string, int) error { return nil }

func TestStartCancelsComponentsOnFailure(t *testing.T) {
	failure := errors.New("keyval failed")
	kv, ps := &failingStartKV{err: failure}, &startPubSub{}
	router, err := New("worker", func() KeyValSvc { return kv }, func(string) PubSubSvc[int] { return ps })
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	result := make(chan error, 1)
	go func() { result <- router.Start(ctx) }()
	select {
	case err := <-result:
		if !errors.Is(err, failure) {
			t.Fatalf("expected component error, got %v", err)
		}
		if ctx.Err() != nil {
			t.Fatal("Start canceled the caller's context")
		}
		if ps.calls.Load() != 1 {
			t.Fatalf("pubsub Start calls: %d", ps.calls.Load())
		}
	case <-time.After(3 * time.Second):
		t.Fatal("Start did not cancel and wait for remaining components")
	}
}

func TestStartOnlyOnce(t *testing.T) {
	kv, ps := &startKV{}, &startPubSub{}
	router, err := New("worker", func() KeyValSvc { return kv }, func(string) PubSubSvc[int] { return ps })
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	const callers = 24
	results := make(chan error, callers)
	var wg sync.WaitGroup
	for range callers {
		wg.Add(1)
		go func() { defer wg.Done(); results <- router.Start(ctx) }()
	}
	for range callers - 1 {
		if err := <-results; !errors.Is(err, ErrAlreadyStarted) {
			t.Fatalf("expected ErrAlreadyStarted, got %v", err)
		}
	}
	cancel()
	wg.Wait()
	if err := <-results; err != nil {
		t.Fatalf("first Start: %v", err)
	}
	if kv.calls.Load() != 1 || ps.calls.Load() != 1 {
		t.Fatalf("component Start calls: kv=%d pubsub=%d", kv.calls.Load(), ps.calls.Load())
	}
	if err := router.Start(context.Background()); !errors.Is(err, ErrAlreadyStarted) {
		t.Fatalf("restart: %v", err)
	}
}
