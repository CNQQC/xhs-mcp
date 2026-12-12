package browserpool

import (
	"context"
	"sync"
	"time"

	"github.com/go-rod/rod"
	"github.com/sirupsen/logrus"
)

// OpenPage returns an exclusive tab and its idempotent cleanup. Scan sessions
// can transfer cleanup to a background owner. A positive hold can only shorten
// the watchdog, and starts after launch, before the first CDP call.
func (p *Pool) OpenPage(ctx context.Context, hold time.Duration) (*rod.Page, func(), error) {
	b, err := p.acquire(ctx, hold)
	if err != nil {
		return nil, nil, err
	}
	handedOff := false
	defer func() {
		if !handedOff {
			b.Close()
		}
	}()
	page, err := b.NewPage(ctx)
	if err != nil {
		return nil, nil, err
	}
	cleanup := sync.OnceFunc(func() {
		defer b.Close()
		ClosePage(page)
	})
	handedOff = true
	return page, cleanup, nil
}

// WithPage runs a request with an isolated browser. No page survives the call.
func WithPage[T any](ctx context.Context, p *Pool, run func(*rod.Page) (T, error)) (T, error) {
	page, closePage, err := p.OpenPage(ctx, 0)
	if err != nil {
		var zero T
		return zero, err
	}
	defer closePage()
	return run(page)
}

// ClosePage bounds the wait for TargetDestroyed. A broken tab must not mask
// the original error or prevent the owning browser from closing.
func ClosePage(page *rod.Page) {
	defer func() {
		if r := recover(); r != nil {
			logrus.Warnf("关闭页面出错: %v", r)
		}
	}()
	if err := page.Timeout(pageCloseTimeout).Close(); err != nil {
		logrus.Debugf("关闭页面失败: %v", err)
	}
}
