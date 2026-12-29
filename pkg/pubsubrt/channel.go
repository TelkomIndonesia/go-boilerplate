package pubsubrt

import (
	"context"
	"fmt"
	"sync"
)

type Message[T any] struct {
	Content T

	ChannelID string
	ACK       func()
	NACK      func(reason NACKReason)
}

type NACKReason struct {
	Code    NACKReasonCode
	Message string
}

type NACKReasonCode int

const (
	NACKReasonKVError NACKReasonCode = iota
	NACKReasonNoWorker
	NACKReasonWorkerQueueError
	NACKReasonWorkerQueuePartialError
	NACKReasonNoSubscriber
	NACKReasonSlowSubscriber
	NACKReasonStoppedSubscriber
	NACKReasonContextCancelled
)

type Channel[T any] struct {
	id    string
	state *channelState[T]
}

type channelState[T any] struct {
	messages    chan Message[T]
	beforeClose func(context.Context, Channel[T]) error

	closeMu sync.Mutex // Serializes unregister attempts.
	mu      sync.Mutex // Serializes delivery with channel closure.
	closed  bool       // Protected by mu.
}

func newChannel[T any](channelID string, buflen int, beforeClose func(context.Context, Channel[T]) error) Channel[T] {
	return Channel[T]{
		id: channelID,
		state: &channelState[T]{
			messages:    make(chan Message[T], buflen),
			beforeClose: beforeClose,
		},
	}
}

func (c Channel[T]) equal(other Channel[T]) bool {
	return c.state == other.state
}

func (c Channel[T]) write(ctx context.Context, msg Message[T]) (err error) {
	if c.state == nil {
		msg.NACK(NACKReason{Code: NACKReasonNoSubscriber, Message: "no subscriber"})
		return fmt.Errorf("no subscriber")
	}

	s := c.state
	s.mu.Lock()
	var reason NACKReason
	if s.closed {
		reason = NACKReason{Code: NACKReasonStoppedSubscriber, Message: "channel has been closed"}
		err = fmt.Errorf("channel has been closed")
	} else {
		select {
		case <-ctx.Done():
			err = ctx.Err()
			reason = NACKReason{Code: NACKReasonContextCancelled, Message: err.Error()}
		case s.messages <- msg:
		default:
			err = fmt.Errorf("slow subscriber")
			reason = NACKReason{Code: NACKReasonSlowSubscriber, Message: err.Error()}
		}
	}
	s.mu.Unlock()
	if err != nil {
		msg.NACK(reason)
	}
	return err
}

func (c Channel[T]) Messages() <-chan Message[T] {
	if c.state == nil {
		return nil
	}
	return c.state.messages
}

func (c Channel[T]) Close(ctx context.Context) error {
	if c.state == nil {
		return nil
	}
	s := c.state
	s.closeMu.Lock()
	defer s.closeMu.Unlock()
	s.mu.Lock()
	closed := s.closed
	s.mu.Unlock()
	if closed {
		return nil
	}
	if err := s.beforeClose(ctx, c); err != nil {
		return err
	}
	s.mu.Lock()
	close(s.messages)
	s.closed = true
	s.mu.Unlock()
	return nil
}
