package app

import (
	"context"
	"sync"

	"github.com/wailsapp/wails/v2/pkg/runtime"
)

// WailsEmitter bridges backend domain events to the Wails v2 JS runtime safely.
type WailsEmitter struct {
	mu  sync.RWMutex
	ctx context.Context
}

func NewWailsEmitter() *WailsEmitter {
	return &WailsEmitter{}
}

func (e *WailsEmitter) SetContext(ctx context.Context) {
	e.mu.Lock()
	e.ctx = ctx
	e.mu.Unlock()
}

func (e *WailsEmitter) Emit(eventName string, data ...any) {
	e.mu.RLock()
	ctx := e.ctx
	e.mu.RUnlock()
	if ctx == nil {
		return
	}
	runtime.EventsEmit(ctx, eventName, data...)
}

type baseAPI struct {
	ctx context.Context
}

func (a *baseAPI) SetContext(ctx context.Context) {
	a.ctx = ctx
}

func (a *baseAPI) bgCtx() context.Context {
	if a.ctx != nil {
		return a.ctx
	}
	return context.Background()
}
