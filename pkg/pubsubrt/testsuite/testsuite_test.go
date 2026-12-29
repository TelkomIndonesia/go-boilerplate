package testsuite

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/telkomindonesia/go-boilerplate/pkg/log/logtest"
	"github.com/telkomindonesia/go-boilerplate/pkg/pubsubrt"
)

type testKV struct {
	addErr  error
	removed chan error
}

func (k *testKV) Start(context.Context) error                       { return nil }
func (k *testKV) Add(context.Context, string, string) error         { return k.addErr }
func (k *testKV) Members(context.Context, string) ([]string, error) { return nil, nil }
func (k *testKV) Remove(ctx context.Context, _, _ string) error {
	k.removed <- ctx.Err()
	return nil
}

func TestHandleSubscriptionFailureReleasesBarrier(t *testing.T) {
	kv := &testKV{addErr: errors.New("unavailable")}
	router, err := pubsubrt.New[string]("worker", func() pubsubrt.KeyValSvc { return kv }, func(string) pubsubrt.PubSubSvc[string] { return nil })
	if err != nil {
		t.Fatal(err)
	}
	w := worker{workerID: "worker", psrt: router, logger: logtest.NewLogger(t)}
	var starts sync.WaitGroup
	starts.Add(1)
	if err := w.handle(context.Background(), "channel", 1, &starts, nil); err == nil {
		t.Fatal("expected subscription failure")
	}
	done := make(chan struct{})
	go func() { starts.Wait(); close(done) }()
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("startup barrier was not released")
	}
}

func TestHandleCleanupUsesFreshContext(t *testing.T) {
	kv := &testKV{removed: make(chan error, 1)}
	router, err := pubsubrt.New[string]("worker", func() pubsubrt.KeyValSvc { return kv }, func(string) pubsubrt.PubSubSvc[string] { return nil })
	if err != nil {
		t.Fatal(err)
	}
	w := worker{workerID: "worker", psrt: router, logger: logtest.NewLogger(t)}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	var starts sync.WaitGroup
	starts.Add(1)
	if err := w.handle(ctx, "channel", 1, &starts, nil); !errors.Is(err, context.Canceled) {
		t.Fatalf("expected cancellation, got %v", err)
	}
	starts.Wait()
	if err := <-kv.removed; err != nil {
		t.Fatalf("cleanup context was canceled: %v", err)
	}
}
