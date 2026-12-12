package main

import (
	"context"
	"errors"
	"sync"

	"github.com/go-rod/rod"
	"github.com/sirupsen/logrus"
	"github.com/xpzouying/xiaohongshu-mcp/internal/browserpool"
	"github.com/xpzouying/xiaohongshu-mcp/xiaohongshu"
)

// Overlapping read-only batches share a lease. The final user returns it.
// Never wait for browser startup, shutdown or a free tab under mu.
type feedBatchPool struct {
	mu     sync.Mutex
	active *feedBatchBrowser
}

type feedBatchBrowser struct {
	users  int // protected by feedBatchPool.mu, including callers waiting for launch
	cancel context.CancelFunc
	ready  chan struct{}

	// Written during launch and published by closing ready.
	browser   *browserpool.Lease
	pages     chan *rod.Page // nil entries reserve slots for tabs opened on demand
	launchErr error
}

type batchLaunch func(context.Context) (*browserpool.Lease, error)

func (p *feedBatchPool) acquire(ctx context.Context, skipComments bool, launch batchLaunch) (*feedBatchBrowser, bool, error) {
	if err := ctx.Err(); err != nil {
		return nil, false, err
	}

	p.mu.Lock()
	batch := p.active
	shared := batch != nil && batch.reusable()
	if !shared {
		// Launch belongs to the group, not the first caller. Each caller
		// still observes its own deadline, including while queued for a slot.
		launchCtx, cancel := context.WithCancel(context.Background())
		batch = &feedBatchBrowser{ready: make(chan struct{}), cancel: cancel}
		p.active = batch
		go batch.start(launchCtx, skipComments, launch)
	}
	batch.users++
	p.mu.Unlock()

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

// Join launches in progress, but never a failed launch or a reclaimed lease.
func (b *feedBatchBrowser) reusable() bool {
	select {
	case <-b.ready:
		if b.launchErr != nil {
			return false
		}
		select {
		case <-b.browser.Done():
			return false
		default:
		}
	default:
	}
	return true
}

func (b *feedBatchBrowser) start(ctx context.Context, skipComments bool, launch batchLaunch) {
	defer func() {
		if recovered := recover(); recovered != nil {
			logrus.Errorf("启动批量详情浏览器失败: %v", recovered)
			b.launchErr = errors.New("内部错误: 启动批量详情浏览器失败")
		}
		close(b.ready)
		// The last caller may have left while the driver was still starting.
		// Close is idempotent if release also observes ready.
		if ctx.Err() != nil && b.browser != nil {
			b.browser.Close()
		}
	}()

	b.browser, b.launchErr = launch(ctx)
	if b.launchErr != nil {
		return
	}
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

	if !last {
		return
	}
	batch.cancel()
	select {
	case <-batch.ready:
		if batch.browser != nil {
			batch.browser.Close()
		}
	default: // start closes the browser if it eventually comes up.
	}
}

// 登录态变更只影响后来者，在途批次继续用原来的会话。
func (p *feedBatchPool) invalidate() {
	p.mu.Lock()
	p.active = nil
	p.mu.Unlock()
}

func (b *feedBatchBrowser) withPage(ctx context.Context, read func(*rod.Page) (*xiaohongshu.FeedDetailResponse, error)) (*xiaohongshu.FeedDetailResponse, error) {
	var page *rod.Page
	select {
	case page = <-b.pages:
	case <-b.browser.Done():
		return nil, browserpool.ErrClosed
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	defer func() { b.pages <- page }()
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if !b.reusable() {
		return nil, browserpool.ErrClosed
	}
	if page == nil {
		var err error
		page, err = b.browser.NewPage(ctx)
		if err != nil {
			return nil, err
		}
	}
	// A failed or canceled navigation can leave pending CDP requests in the tab.
	// Recycle the slot with a fresh tab after errors or a panic.
	reuse := false
	defer func() {
		if !reuse {
			browserpool.ClosePage(page)
			page = nil
		}
	}()
	detail, err := read(page)
	reuse = err == nil && ctx.Err() == nil
	return detail, err
}
