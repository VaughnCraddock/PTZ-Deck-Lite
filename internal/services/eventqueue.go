package services

import "sync"

// eventQueue preserves event order while keeping device I/O off the HID read
// loop. Independent queues let a slow device leave other controls responsive.
type eventQueue[T any] struct {
	mu      sync.Mutex
	ready   *sync.Cond
	pending []T
	closed  bool
	done    chan struct{}
}

func newEventQueue[T any](handle func(T)) *eventQueue[T] {
	q := &eventQueue[T]{done: make(chan struct{})}
	q.ready = sync.NewCond(&q.mu)
	go func() {
		defer close(q.done)
		for {
			q.mu.Lock()
			for len(q.pending) == 0 && !q.closed {
				q.ready.Wait()
			}
			if len(q.pending) == 0 && q.closed {
				q.mu.Unlock()
				return
			}
			ev := q.pending[0]
			var zero T
			q.pending[0] = zero
			q.pending = q.pending[1:]
			if len(q.pending) == 0 {
				q.pending = nil
			}
			q.mu.Unlock()
			handle(ev)
		}
	}()
	return q
}

func (q *eventQueue[T]) push(ev T) {
	q.mu.Lock()
	if !q.closed {
		q.pending = append(q.pending, ev)
		q.ready.Signal()
	}
	q.mu.Unlock()
}

func (q *eventQueue[T]) close() {
	q.mu.Lock()
	q.closed = true
	q.ready.Signal()
	q.mu.Unlock()
	<-q.done
}
