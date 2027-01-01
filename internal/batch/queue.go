package batch

import (
	"context"
	"sync"
)

type request struct {
	ctx    context.Context
	batch  []Instruction
	guard  Guard
	client bool // the client chose this batch, so it stays together
	answer chan []Answer
}

// Queue is one customer's line. Requests that arrive while a batch is on its
// way form the next one. Nothing waits on purpose.
type Queue struct {
	in   chan *request
	stop context.CancelFunc
	done chan struct{}
}

// NewQueue takes over the writer, and the sealer if there is one. Only the queue
// may use them from now on.
func NewQueue(w *Writer, s *Sealer) *Queue {
	ctx, stop := context.WithCancel(context.Background())
	q := &Queue{in: make(chan *request, 4*MaxInstructions), stop: stop, done: make(chan struct{})}
	go q.run(ctx, w, s)
	return q
}

// Close stops after the batch that is on its way. Everything else is unknown
// to its client and has not been sent.
func (q *Queue) Close() { q.stop(); <-q.done }

// One carries out a single instruction.
func (q *Queue) One(ctx context.Context, e Instruction, g Guard) Answer {
	return q.submit(ctx, []Instruction{e}, g, false)[0]
}

// Batch carries out the client's own batch. Each instruction has its own answer.
func (q *Queue) Batch(ctx context.Context, batch []Instruction, g Guard) []Answer {
	if !fits(batch) {
		return all(len(batch), Invalid)
	}
	return q.submit(ctx, batch, g, true)
}

func (q *Queue) submit(ctx context.Context, batch []Instruction, g Guard, client bool) []Answer {
	if !fits(batch) {
		return all(len(batch), Invalid)
	}
	r := &request{ctx, batch, g, client, make(chan []Answer, 1)}
	select {
	case q.in <- r:
	case <-ctx.Done():
		return all(len(batch), Unknown)
	case <-q.done:
		return all(len(batch), Unknown)
	}
	select {
	case a := <-r.answer:
		return a
	case <-ctx.Done():
	case <-q.done:
		// The last batch may have answered just before the queue stopped.
		select {
		case a := <-r.answer:
			return a
		default:
		}
	}
	return all(len(batch), Unknown)
}

func all(n int, outcome string) []Answer {
	out := make([]Answer, n)
	for i := range out {
		out[i].Outcome = outcome
	}
	return out
}

func (q *Queue) run(ctx context.Context, w *Writer, s *Sealer) {
	defer close(q.done)
	if s != nil {
		var sealing sync.WaitGroup
		sealing.Go(func() { s.run(ctx) })
		defer sealing.Wait()
	}
	var waiting []*request
	for {
		if len(waiting) == 0 {
			select {
			case r := <-q.in:
				waiting = append(waiting, r)
			case <-ctx.Done():
				return
			}
		}
	more:
		for len(waiting) < 4*MaxInstructions {
			select {
			case r := <-q.in:
				waiting = append(waiting, r)
			default:
				break more
			}
		}
		if ctx.Err() != nil {
			return
		}
		// Unchecked history must not grow without limit, and a customer whose books
		// differ is stopped.
		if !s.ready(ctx) {
			for _, r := range waiting {
				r.answer <- all(len(r.batch), Unknown)
			}
			waiting = nil
			continue
		}
		var now []*request
		now, waiting = next(waiting)
		if len(now) == 0 {
			continue
		}
		var batch []Instruction
		var guards []Guard
		for _, r := range now {
			batch = append(batch, r.batch...)
			for range r.batch {
				guards = append(guards, r.guard)
			}
		}
		// A client that gives up does not stop a batch that others share. Closing
		// the queue waits for it.
		work := context.WithoutCancel(ctx)
		var answers []Answer
		err := error(nil)
		if !w.ready {
			if err = w.Open(work); err == nil {
				s.wrote(w.number, 0)
			}
		}
		if err == nil {
			answers, err = w.Submit(work, batch, guards...)
		}
		if err == nil {
			s.wrote(w.number, uint64(len(batch)))
		}
		if err != nil {
			answers = all(len(batch), Unknown)
		}
		for _, r := range now {
			r.answer <- answers[:len(r.batch):len(r.batch)]
			answers = answers[len(r.batch):]
		}
	}
}

// next picks the requests for one batch, in order of arrival. A request that
// depends on another one here, repeats its ID or does not fit waits for the
// next batch. So does everything that depends on a waiting one.
func next(waiting []*request) (now, later []*request) {
	taken, held := map[string]bool{}, map[string]bool{}
	size, count := 512, 0
	for _, r := range waiting {
		if r.ctx.Err() != nil {
			continue // Its client has gone, and nothing was sent.
		}
		alone := r.client || r.batch[0].registration()
		wait := count > 0 && alone || count+len(r.batch) > MaxInstructions
		bytes := 0
		for _, e := range r.batch {
			bytes += len(e.text()) + 1
			wait = wait || taken[e.Request] || taken[e.Pending] || held[e.Request] || e.Pending != "" && held[e.Pending]
		}
		// A registration waits for everything before it, and all after it wait.
		if held["*"] || wait || size+bytes > MaxBytes {
			for _, e := range r.batch {
				held[e.Request] = true
			}
			if alone {
				held["*"] = true
			}
			later = append(later, r)
			continue
		}
		for _, e := range r.batch {
			taken[e.Request] = true
		}
		size, count = size+bytes, count+len(r.batch)
		now = append(now, r)
		if alone {
			held["*"] = true
		}
	}
	return now, later
}
