package testsuite

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/telkomindonesia/go-boilerplate/pkg/log"
	"github.com/telkomindonesia/go-boilerplate/pkg/log/logtest"
	"github.com/telkomindonesia/go-boilerplate/pkg/pubsubrt"
)

type TestSuiteNormal struct {
	KVFactory     func() pubsubrt.KeyValSvc
	PubSubFactory func(workerID string) pubsubrt.PubSubSvc[string]

	// PublishToMessageQueue must return promptly, including during shutdown. Its
	// signature has no context or error result, so the suite cannot interrupt a
	// blocked call or report an error returned by the underlying publisher.
	PublishToMessageQueue func(msg pubsubrt.Message[string])

	Logger log.Logger
}

func (ts *TestSuiteNormal) Run(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	logger := logtest.NewLogger(t)

	tid := uuid.NewString()
	workerGroupNum, workerGroupReplica, workerChannelNum, workerChannelRequests, channelMsgNum := 10, 7, 8, 5, 50
	channels := map[string][]string{}
	channelIDFunc := func(i int) string { return fmt.Sprintf("job-%s-%d", tid, i) }
	for i := range workerGroupNum * workerChannelNum {
		id := channelIDFunc(i)
		for j := range channelMsgNum {
			channels[id] = append(channels[id], fmt.Sprintf("result-%s-%d-%d", tid, i, j))
		}
	}

	count := workerGroupNum * workerGroupReplica * workerChannelNum * workerChannelRequests
	var starts, receivers, routers sync.WaitGroup
	errs := make(chan error, count+workerGroupNum*workerGroupReplica)
	for i := range workerGroupNum {
		for j := range workerGroupReplica {
			workerID := fmt.Sprintf("worker-%d-%d", i, j)
			psrt, err := pubsubrt.New(workerID, ts.KVFactory, ts.PubSubFactory, pubsubrt.WithLogger[string](logger))
			if err != nil {
				// New currently cannot fail with these options, but already started
				// routers must still be stopped and joined before reporting failure.
				cancel()
				receivers.Wait()
				routers.Wait()
				require.NoError(t, err)
			}
			w := worker{workerID: workerID, psrt: psrt, logger: logger}
			routers.Add(1)
			go func() {
				defer routers.Done()
				if err := psrt.Start(ctx); err != nil && !errors.Is(err, context.Canceled) {
					errs <- fmt.Errorf("worker %s router: %w", workerID, err)
					cancel()
				}
			}()
			for k := range workerChannelNum {
				channelID := channelIDFunc(i + workerGroupNum*k)
				for range workerChannelRequests {
					starts.Add(1)
					receivers.Add(1)
					go func() {
						defer receivers.Done()
						if err := w.handle(ctx, channelID, channelMsgNum, &starts, channels); err != nil {
							errs <- err
							cancel()
						}
					}()
				}
			}
		}
	}
	starts.Wait()

	var acks, nacks atomic.Int32
	var publishers sync.WaitGroup
	var publishMu sync.Mutex
	stopping := false
	publish := func(msg pubsubrt.Message[string]) {
		publishMu.Lock()
		defer publishMu.Unlock()
		if stopping || ctx.Err() != nil {
			return
		}
		publishers.Add(1)
		go func() {
			defer publishers.Done()
			ts.PublishToMessageQueue(msg)
		}()
	}
	for id, channel := range channels {
		publishMu.Lock()
		publishers.Add(1)
		publishMu.Unlock()
		go func() {
			defer publishers.Done()
			for _, content := range channel {
				if ctx.Err() != nil {
					return
				}
				msg := pubsubrt.Message[string]{ChannelID: id, Content: content, ACK: func() { acks.Add(1) }}
				msg.NACK = func(pubsubrt.NACKReason) {
					nacks.Add(1)
					publish(msg)
				}
				ts.PublishToMessageQueue(msg)
			}
		}()
	}
	receivers.Wait()
	cancel()
	publishMu.Lock()
	stopping = true
	publishMu.Unlock()
	routers.Wait()
	publishers.Wait()
	close(errs)
	for err := range errs {
		assert.NoError(t, err)
	}
	assert.Equal(t, int32(len(channels)*channelMsgNum), acks.Load())
	if a := nacks.Load(); a > 0 {
		logger.Warn(context.Background(), "non zero nacks", log.Int("message-queue", int(a)))
	}
}

type worker struct {
	workerID string
	psrt     *pubsubrt.PubSubRouter[string]
	logger   log.Logger
}

func (w worker) handle(ctx context.Context, channelID string, channelMessageNum int, starts *sync.WaitGroup, channels map[string][]string) (result error) {
	// Always release the startup barrier, including on subscription failure.
	started := false
	defer func() {
		if !started {
			starts.Done()
		}
	}()
	resultsChan, err := w.psrt.Subscribe(ctx, channelID, channelMessageNum)
	if err != nil {
		return fmt.Errorf("worker %s channel %s subscribe: %w", w.workerID, channelID, err)
	}
	defer func() {
		cleanupCtx, cancel := context.WithTimeout(context.Background(), time.Second)
		defer cancel()
		if err := resultsChan.Close(cleanupCtx); err != nil {
			result = errors.Join(result, fmt.Errorf("worker %s channel %s close: %w", w.workerID, channelID, err))
		}
	}()
	timer := time.NewTimer(time.Second)
	defer timer.Stop()
	select {
	case <-timer.C:
	case <-ctx.Done():
		return ctx.Err()
	}
	starts.Done()
	started = true

	expected := channels[channelID]
	actual := make([]string, 0, len(expected))
	for len(actual) < len(expected) {
		select {
		case <-ctx.Done():
			return fmt.Errorf("worker %s channel %s: %w", w.workerID, channelID, ctx.Err())
		case message, ok := <-resultsChan.Messages():
			if !ok {
				return fmt.Errorf("worker %s channel %s closed early", w.workerID, channelID)
			}
			actual = append(actual, message.Content)
			message.ACK()
		}
	}
	if !assert.ObjectsAreEqualValues(multiset(expected), multiset(actual)) {
		return fmt.Errorf("worker %s channel %s: received messages do not match", w.workerID, channelID)
	}
	w.logger.Debug(ctx, "receiver done", log.String("worker-id", w.workerID), log.String("channel-id", channelID))
	return nil
}

func multiset(values []string) map[string]int {
	counts := make(map[string]int, len(values))
	for _, value := range values {
		counts[value]++
	}
	return counts
}
