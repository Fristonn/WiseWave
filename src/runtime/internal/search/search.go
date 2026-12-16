package search

import (
	"context"
	"errors"
	"strings"
	"sync"
	"time"
	"wisewave-runtime/internal/models"
)

type Retrieve func(context.Context, string) ([]models.Track, error)

type Engine struct {
	retrieve Retrieve
	mu       sync.Mutex
	cache    map[string]entry
	pending  map[string]*flight
}

func New(retrieve Retrieve) *Engine {
	return &Engine{retrieve: retrieve, cache: make(map[string]entry), pending: make(map[string]*flight)}
}

func (e *Engine) Search(ctx context.Context, query string) ([]models.Track, error) {
	return e.SearchWithRanker(ctx, query, Ranker{})
}

func (e *Engine) SearchWithRanker(ctx context.Context, query string, ranker Ranker) ([]models.Track, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	query = strings.TrimSpace(query)
	if len(query) > 512 {
		return nil, errors.New("search: query exceeds 512 bytes")
	}
	key := Normalize(query)
	if key == "" {
		return []models.Track{}, nil
	}
	e.mu.Lock()
	if cached, ok := e.cache[key]; ok && time.Now().Before(cached.expires) {
		tracks := append([]models.Track{}, cached.tracks...)
		e.mu.Unlock()
		return ranker.Tracks(query, tracks), nil
	}
	if e.retrieve == nil {
		e.mu.Unlock()
		return nil, errors.New("search: retrieval unavailable")
	}
	f := e.pending[key]
	if f == nil {
		shared, cancel := context.WithCancel(context.WithoutCancel(ctx))
		f = &flight{done: make(chan struct{}), cancel: cancel}
		e.pending[key] = f
		go e.fetch(shared, key, query, f)
	}
	f.waiters++
	e.mu.Unlock()
	select {
	case <-ctx.Done():
		e.mu.Lock()
		f.waiters--
		if f.waiters == 0 && e.pending[key] == f {
			delete(e.pending, key)
			f.cancel()
		}
		e.mu.Unlock()
		return nil, ctx.Err()
	case <-f.done:
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if f.err != nil {
			return nil, f.err
		}
		return ranker.Tracks(query, f.tracks), nil
	}
}

func (e *Engine) fetch(ctx context.Context, key, query string, f *flight) {
	defer f.cancel()
	tracks, err := e.retrieve(ctx, query)
	e.mu.Lock()
	defer e.mu.Unlock()
	defer close(f.done)
	if e.pending[key] != f {
		return
	}
	f.tracks, f.err = append([]models.Track{}, tracks...), err
	if err == nil {
		if len(e.cache) >= 128 {
			var oldest string
			var expiry time.Time
			for k, v := range e.cache {
				if expiry.IsZero() || v.expires.Before(expiry) || (v.expires.Equal(expiry) && k < oldest) {
					oldest, expiry = k, v.expires
				}
			}
			delete(e.cache, oldest)
		}
		e.cache[key] = entry{f.tracks, time.Now().Add(5 * time.Minute)}
	}
	delete(e.pending, key)
}
