package pubsubrt

import (
	"context"
	"errors"
	"fmt"
	"iter"
	"sync/atomic"

	cmap "github.com/orcaman/concurrent-map/v2"
	"github.com/telkomindonesia/go-boilerplate/pkg/log"
)

type KeyValSvc interface {
	Start(ctx context.Context) error

	Add(ctx context.Context, key string, value string) error
	Members(ctx context.Context, key string) (value []string, err error)
	Remove(ctx context.Context, key string, value string) error
}

type PubSubSvc[T any] interface {
	Start(ctx context.Context) error

	MessageQueue(ctx context.Context) (iter.Seq2[Message[T], error], error)
	PublishWorkerMessage(ctx context.Context, workerID string, channelID string, content T) error
	WorkerChannel(ctx context.Context) (iter.Seq2[Message[T], error], error)
}

type PubSubRouter[T any] struct {
	workerID string

	keyval KeyValSvc
	pubsub PubSubSvc[T]

	chanmap cmap.ConcurrentMap[string, *[]Channel[T]]

	logger  log.Logger
	started atomic.Bool
}

type OptFunc[T any] func(*PubSubRouter[T]) error

func WithLogger[T any](logger log.Logger) OptFunc[T] {
	return func(p *PubSubRouter[T]) error {
		p.logger = logger
		return nil
	}
}

func New[T any](
	workerID string,
	kvRepo func() KeyValSvc,
	pubsub func(workerID string) PubSubSvc[T],
	opts ...OptFunc[T],
) (*PubSubRouter[T], error) {
	p := &PubSubRouter[T]{
		workerID: workerID,
		keyval:   kvRepo(),
		pubsub:   pubsub(workerID),
		chanmap:  cmap.New[*[]Channel[T]](),
		logger:   log.Global(),
	}

	for _, opt := range opts {
		if err := opt(p); err != nil {
			return nil, fmt.Errorf("failed to apply options: %w", err)
		}
	}

	return p, nil
}

// ErrAlreadyStarted indicates that Start has already been called on the router.
var ErrAlreadyStarted = errors.New("pubsub router already started")

// Start runs the router. A router can only be started once, even after it stops.
func (p *PubSubRouter[T]) Start(ctx context.Context) (err error) {
	if !p.started.CompareAndSwap(false, true) {
		return ErrAlreadyStarted
	}

	ctx, cancel := context.WithCancel(ctx)
	defer cancel()

	errs := make(chan error, 4)
	run := func(name string, fn func(context.Context) error) {
		go func() {
			if err := fn(ctx); err != nil {
				errs <- fmt.Errorf("%s: %w", name, err)
				return
			}
			errs <- nil
		}()
	}
	run("pubsub", p.pubsub.Start)
	run("keyval", p.keyval.Start)
	run("worker channel", p.listenWorkerChannel)
	run("message queue", p.listenMessageQueue)
	for range cap(errs) {
		componentErr := <-errs
		if componentErr != nil {
			cancel()
			err = errors.Join(err, componentErr)
		}
	}
	return
}

func (p *PubSubRouter[T]) listenMessageQueue(ctx context.Context) error {
	chanMessage, err := p.pubsub.MessageQueue(ctx)
	if err != nil {
		return err
	}

	for msg, err := range chanMessage {
		if err != nil {
			p.logger.Warn(ctx, "received error from message queue",
				log.String("worker-id", p.workerID), log.Error("error", err))
			continue
		}

		p.logger.Debug(ctx, "receive message queue",
			log.String("worker-id", p.workerID), log.String("channel-id", msg.ChannelID))

		workers, err := p.keyval.Members(ctx, msg.ChannelID)
		if err != nil {
			msg.NACK(NACKReason{
				Code:    NACKReasonKVError,
				Message: err.Error(),
			})
			continue
		}
		if len(workers) == 0 {
			msg.NACK(NACKReason{
				Code:    NACKReasonNoWorker,
				Message: "no worker",
			})
			continue
		}

		failed := map[string]error{}
		for _, worker := range workers {
			errx := p.pubsub.PublishWorkerMessage(ctx, worker, msg.ChannelID, msg.Content)
			if errx != nil {
				err = errors.Join(err, errx)
				failed[worker] = errx
				continue
			}
		}

		if len(failed) > 0 {
			code := NACKReasonWorkerQueuePartialError
			if len(failed) == len(workers) {
				code = NACKReasonWorkerQueueError
			}
			msg.NACK(NACKReason{Code: code, Message: err.Error()})
			continue
		}

		msg.ACK()
	}

	return nil
}

func (p *PubSubRouter[T]) listenWorkerChannel(ctx context.Context) error {
	chanJob, err := p.pubsub.WorkerChannel(ctx)
	if err != nil {
		return err
	}

	for msg, err := range chanJob {
		if err != nil {
			p.logger.Warn(ctx, "received error from worker queue",
				log.String("worker-id", p.workerID), log.Error("error", err))
			continue
		}

		p.logger.Debug(ctx, "receive worker queue",
			log.String("worker-id", p.workerID), log.String("channel-id", msg.ChannelID))

		var channels []Channel[T]
		// can't use get safely here because we are storing pointer
		// and it might be modified when removing from chanmap
		p.chanmap.RemoveCb(msg.ChannelID, func(key string, v *[]Channel[T], exists bool) bool {
			if exists {
				channels = *v
			}
			return false
		})
		if len(channels) == 0 {
			msg.NACK(NACKReason{
				Code:    NACKReasonNoSubscriber,
				Message: "no subscriber",
			})
			continue
		}

		for _, channel := range channels {
			if err := channel.write(ctx, msg); err != nil {
				continue
			}

			p.logger.Debug(ctx, "channel successfully written",
				log.String("worker-id", p.workerID), log.String("channel-id", msg.ChannelID))
		}

	}

	return nil
}

func (p *PubSubRouter[T]) Subscribe(ctx context.Context, channelID string, buflen int) (channel Channel[T], err error) {
	channel = newChannel(channelID, buflen, p.doneRouting)

	p.chanmap.Upsert(channelID, nil, func(exist bool, valueInMap, _ *[]Channel[T]) *[]Channel[T] {
		if exist && valueInMap != nil && len(*valueInMap) > 0 {
			old := *valueInMap
			new := append(make([]Channel[T], 0, cap(old)+1), old...)
			new = append(new, channel)
			return &new
		}

		err = p.keyval.Add(ctx, channelID, p.workerID)
		if err != nil {
			err = fmt.Errorf("failed to register to key value service")
			return valueInMap
		}

		return &[]Channel[T]{channel}
	})

	return
}

func (p *PubSubRouter[T]) doneRouting(ctx context.Context, channel Channel[T]) (err error) {
	p.chanmap.RemoveCb(channel.id, func(key string, valueInMap *[]Channel[T], exists bool) bool {
		if !exists || valueInMap == nil || len(*valueInMap) == 0 {
			return true
		}

		old := *valueInMap
		for i, v := range *valueInMap {
			if v.equal(channel) {
				new := append(make([]Channel[T], 0, cap(old)-1), (old)[:i]...)
				*valueInMap = append(new, old[i+1:]...)
				break
			}
		}
		if len(*valueInMap) != 0 {
			return false
		}

		err = p.keyval.Remove(ctx, channel.id, p.workerID)
		if err != nil {
			err = fmt.Errorf("failed to unregister from key value service: %w", err)
			*valueInMap = old
			return false
		}

		return true

	})

	return
}
