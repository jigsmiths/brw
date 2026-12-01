package main

import (
	"context"
	"slices"
	"sync"

	"github.com/jigsmiths/brw/internal/api"
	"github.com/jigsmiths/brw/internal/cask"
	"github.com/jigsmiths/brw/internal/progress"
)

type caskPrefetch struct {
	fetches map[string]*prefetch

	mu     sync.Mutex
	states []prefetchState
	sink   func(label string, done int64, total progress.Size)
}

type prefetch struct {
	done chan struct{}
	err  error
}

type prefetchState struct {
	label string
	done  int64
	total progress.Size
}

func startCaskPrefetch(ctx context.Context, dir string, casks []api.Cask) *caskPrefetch {
	p := &caskPrefetch{fetches: map[string]*prefetch{}}
	for _, c := range casks {
		p.fetches[c.Token] = &prefetch{done: make(chan struct{})}
	}
	fetcher := &cask.Fetcher{Dir: dir, Progress: p.update}
	go func() {
		for _, c := range casks {
			f := p.fetches[c.Token]
			_, f.err = fetcher.Fetch(ctx, c)
			close(f.done)
		}
	}()
	return p
}

func (p *caskPrefetch) update(label string, done int64, total progress.Size) {
	p.mu.Lock()
	defer p.mu.Unlock()
	i := slices.IndexFunc(p.states, func(s prefetchState) bool { return s.label == label })
	if i < 0 {
		p.states = append(p.states, prefetchState{label: label})
		i = len(p.states) - 1
	}
	p.states[i].done, p.states[i].total = done, total
	if p.sink != nil {
		p.sink(label, done, total)
	}
}

func (p *caskPrefetch) attach(sink func(label string, done int64, total progress.Size)) {
	if p == nil {
		return
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	p.sink = sink
	for _, s := range p.states {
		sink(s.label, s.done, s.total)
	}
}

func (p *caskPrefetch) wait(token string) error {
	if p == nil {
		return nil
	}
	f, ok := p.fetches[token]
	if !ok {
		return nil
	}
	<-f.done
	return f.err
}
