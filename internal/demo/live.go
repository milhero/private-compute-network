package demo

import (
	"context"
	"math/rand/v2"
	"slices"
	"sync"
	"time"

	"github.com/milhero/private-compute-network/api"
	"github.com/milhero/private-compute-network/internal/client"
)

const beatEvery = 2 * time.Second

// submit keeps a few jobs going, the way somebody at work would.
func (n *Network) submit(ctx context.Context) {
	first := []string{"build", "test", "render"}
	for ctx.Err() == nil {
		jobs, err := n.Client.Jobs(ctx, client.JobQuery{Limit: 20})
		if err == nil && open(jobs) < 6 {
			w := works[rand.IntN(len(works))]
			if len(first) > 0 {
				w = works[slices.IndexFunc(works, func(w work) bool { return w.name == first[0] })]
				first = first[1:]
			}
			_, _ = n.Client.Submit(ctx, api.SubmitRequest{Spec: w.spec(), SnapshotBlob: n.snapshot})
		}
		if len(first) == 0 {
			wait(ctx, time.Duration(10+rand.IntN(40))*time.Second)
		}
	}
}

func wait(ctx context.Context, d time.Duration) {
	select {
	case <-ctx.Done():
	case <-time.After(d):
	}
}

// worker is a device of the demo: it takes jobs and lets the time pass.
type worker struct {
	machine
	hub *client.Client

	mu      sync.Mutex
	running map[string]*run
	jobs    sync.WaitGroup
}

// begun is a job a device has.
type begun struct {
	id, device string
	work       work
	since      time.Time
}

type run struct {
	work   work
	gen    int64
	cancel context.CancelFunc
}

func (w *worker) beat(ctx context.Context) {
	for ctx.Err() == nil {
		w.mu.Lock()
		busy, gens := map[string]work{}, map[string]int64{}
		for id, r := range w.running {
			busy[id], gens[id] = r.work, r.gen
		}
		w.mu.Unlock()
		hb := w.heartbeat(w.load(busy, rand.Float64()))
		hb.Running = gens
		resp, err := w.hub.Heartbeat(ctx, hb)
		if client.IsCode(err, api.ErrCodeUnauthorized) {
			return // removed from the network
		}
		w.mu.Lock()
		for _, id := range resp.Cancel {
			if r := w.running[id]; r != nil {
				r.cancel()
			}
		}
		w.mu.Unlock()
		wait(ctx, beatEvery)
	}
}

func (w *worker) lease(ctx context.Context) {
	defer w.jobs.Wait()
	for ctx.Err() == nil {
		l, err := w.hub.Lease(ctx)
		if client.IsCode(err, api.ErrCodeUnauthorized) {
			return
		}
		if err != nil {
			wait(ctx, beatEvery)
			continue
		}
		if l == nil {
			continue
		}
		job, ok := find(l.Job.Spec.Project, l.Job.Spec.Name)
		if !ok {
			// Sent by somebody who tries pcn run with the demo.
			job = work{takes: 20 * time.Second, cpus: 1, mem: api.GiB, log: []string{"The demo only pretends to run jobs."}}
		}
		if w.hub.Start(ctx, l.Job.ID, l.LeaseGen) == nil {
			w.run(ctx, begun{l.Job.ID, w.name, job, time.Now()}, l.LeaseGen)
		}
	}
}

// take goes on with a job that was under way when the demo began.
func (w *worker) take(ctx context.Context, b begun) { w.run(ctx, b, 1) }

func (w *worker) run(ctx context.Context, b begun, gen int64) {
	job, cancel := context.WithCancel(ctx)
	w.mu.Lock()
	w.running[b.id] = &run{b.work, gen, cancel}
	w.mu.Unlock()
	w.jobs.Go(func() {
		defer cancel()
		w.pretend(job, ctx, b, gen)
		w.mu.Lock()
		delete(w.running, b.id)
		w.mu.Unlock()
	})
}

// pretend writes the log of a job over the time it would take. job ends when the job is cancelled, ctx
// with the demo.
func (w *worker) pretend(job, ctx context.Context, b begun, gen int64) {
	took := time.Duration(float64(b.work.takes) * w.slow * (0.85 + 0.3*rand.Float64()))
	fails := b.work.fails != "" && rand.IntN(12) == 0
	seq, written := int64(1), 0
	say := func(text string) {
		if len(text) > written && w.hub.AppendLogs(ctx, b.id, gen, seq, []byte(text[written:])) == nil {
			seq, written = seq+1, len(text)
		}
	}
	state, exit := api.JobSucceeded, 0
	for {
		share := float64(time.Since(b.since)) / float64(took)
		say(b.work.output(share))
		if fails && share > 0.7 {
			state, exit = api.JobFailed, 1
			say(b.work.output(share) + b.work.fails)
			break
		}
		if share >= 1 {
			break
		}
		wait(job, time.Second)
		if job.Err() != nil {
			state = api.JobCancelled
			break
		}
	}
	_ = w.hub.Finish(ctx, b.id, api.FinishReport{LeaseGen: gen, State: state, ExitCode: &exit, Timings: api.Timings{Run: api.Duration(time.Since(b.since))}})
}
