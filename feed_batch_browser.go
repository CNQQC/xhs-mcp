package main

import (
	"context"
	"fmt"
	"sync"

	"github.com/go-rod/rod"
	"github.com/xpzouying/xiaohongshu-mcp/xiaohongshu"
)

// feedBatchPool holds one browser lease for overlapping read-only batches.
// The last batch closes the browser and returns the service-wide browser slot.
type feedBatchPool struct {
	mu     sync.Mutex
	active *feedBatchBrowser
}

type feedBatchBrowser struct {
	users int // protected by feedBatchPool.mu
	ready chan struct{}

	// Written during launch and published by closing ready.
	browser   *leasedBrowser
	pages     chan *rod.Page // nil entries reserve slots for tabs opened on demand
	launchErr error
}

func (p *feedBatchPool) acquire(ctx context.Context, skipComments bool, launch func(context.Context) *leasedBrowser) (*feedBatchBrowser, bool, error) {
	if err := ctx.Err(); err != nil {
		return nil, false, err
	}

	p.mu.Lock()
	batch := p.active
	shared := batch != nil
	if !shared {
		batch = &feedBatchBrowser{ready: make(chan struct{})}
		p.active = batch
	}
	batch.users++
	p.mu.Unlock()

	if !shared {
		batch.start(ctx, skipComments, launch)
	}

	select {
	case <-batch.ready:
		if ctx.Err() == nil && batch.launchErr == nil {
			return batch, shared, nil
		}
	case <-ctx.Done():
	}
	p.release(batch)
	if err := ctx.Err(); err != nil {
		return nil, shared, err
	}
	return nil, shared, batch.launchErr
}

func (b *feedBatchBrowser) start(ctx context.Context, skipComments bool, launch func(context.Context) *leasedBrowser) {
	defer close(b.ready)
	defer func() {
		if recovered := recover(); recovered != nil {
			b.launchErr = fmt.Errorf("启动批量详情浏览器: %v", recovered)
		}
	}()

	b.browser = launch(ctx)
	width := feedBatchConcurrency
	if skipComments {
		width = contentBatchConcurrency()
	}
	b.pages = make(chan *rod.Page, width)
	for range width {
		b.pages <- nil
	}
}

func (p *feedBatchPool) release(batch *feedBatchBrowser) {
	p.mu.Lock()
	batch.users--
	last := batch.users == 0
	if last && p.active == batch {
		p.active = nil
	}
	p.mu.Unlock()

	if last && batch.browser != nil {
		batch.browser.Close()
	}
}

// Retire the current browser after a login change. In-flight batches can
// finish with their existing session, and new batches load the new cookies.
func (p *feedBatchPool) invalidate() {
	p.mu.Lock()
	p.active = nil
	p.mu.Unlock()
}

func (b *feedBatchBrowser) withPage(ctx context.Context, read func(*rod.Page) (*xiaohongshu.FeedDetailResponse, error)) (*xiaohongshu.FeedDetailResponse, error) {
	var page *rod.Page
	select {
	case page = <-b.pages:
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	defer func() { b.pages <- page }()
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if page == nil {
		page = b.browser.NewPage()
	}
	// A failed or canceled navigation can leave pending CDP requests in the tab.
	// Recycle the slot with a fresh tab after errors or a panic.
	reuse := false
	defer func() {
		if !reuse {
			failedPage := page
			page = nil
			closePage(failedPage)
		}
	}()
	detail, err := read(page)
	reuse = err == nil && ctx.Err() == nil
	return detail, err
}
