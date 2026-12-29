package pubsubrt

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestChannelCloseAndDrain(t *testing.T) {
	for _, buffered := range []bool{false, true} {
		name := "empty"
		if buffered {
			name = "buffered"
		}
		t.Run(name, func(t *testing.T) {
			ch := newChannel("test", 1, func(context.Context, Channel[int]) error { return nil })
			messages := ch.Messages()
			if buffered {
				require.NoError(t, ch.write(t.Context(), Message[int]{Content: 42}))
			}
			require.NoError(t, ch.Close(t.Context()))
			if buffered {
				select {
				case msg, ok := <-messages:
					require.True(t, ok)
					require.Equal(t, 42, msg.Content)
				default:
					t.Fatal("buffered message not available")
				}
			}
			select {
			case _, ok := <-messages:
				require.False(t, ok)
			default:
				t.Fatal("Messages still open after Close")
			}
		})
	}
}

func TestChannelConcurrentWriteAndClose(t *testing.T) {
	var unregisters atomic.Int32
	ch := newChannel("test", 128, func(context.Context, Channel[int]) error {
		unregisters.Add(1)
		return nil
	})
	copyOfChannel := ch
	start := make(chan struct{})
	var wg sync.WaitGroup
	for range 64 {
		wg.Add(2)
		go func() {
			defer wg.Done()
			<-start
			_ = copyOfChannel.write(t.Context(), Message[int]{NACK: func(NACKReason) {}})
		}()
		go func() {
			defer wg.Done()
			<-start
			if err := ch.Close(t.Context()); err != nil {
				t.Errorf("Close: %v", err)
			}
		}()
	}
	close(start)
	wg.Wait()
	require.EqualValues(t, 1, unregisters.Load())
	var reason NACKReason
	err := copyOfChannel.write(t.Context(), Message[int]{NACK: func(r NACKReason) {
		reason = r
		// NACK must run outside the delivery lock.
		require.NoError(t, ch.Close(t.Context()))
	}})
	require.Error(t, err)
	require.Equal(t, NACKReasonStoppedSubscriber, reason.Code)
}

func TestChannelCloseCanRetry(t *testing.T) {
	failure := errors.New("unregister failed")
	attempts := 0
	ch := newChannel("test", 1, func(context.Context, Channel[int]) error {
		attempts++
		if attempts == 1 {
			return failure
		}
		return nil
	})
	require.ErrorIs(t, ch.Close(t.Context()), failure)
	require.NoError(t, ch.write(t.Context(), Message[int]{Content: 42}))
	require.NoError(t, ch.Close(t.Context()))
	require.NoError(t, ch.Close(t.Context()))
	require.Equal(t, 2, attempts)
}
