// Package browserpool limits live Chromium instances. Each lease owns one
// browser. Sharing a lease between requests is a decision for the caller.
package browserpool

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"time"

	"github.com/go-rod/rod"
	"github.com/sirupsen/logrus"
)

const (
	// Video publishing can spend 5 minutes uploading and 10 waiting to publish.
	maxHold          = 20 * time.Minute
	pageCloseTimeout = 5 * time.Second
)

var (
	ErrBusy   = errors.New("浏览器繁忙")
	ErrClosed = errors.New("浏览器租约已结束")
)

// Browser is the subset of the headless driver needed by the service.
type Browser interface {
	NewPage() *rod.Page
	Close()
}

type Pool struct {
	slots        chan struct{}
	launch       func() Browser
	waitTimeout  time.Duration
	closeTimeout time.Duration
}

func New(limit int, launch func() Browser) *Pool {
	if limit < 1 || launch == nil {
		panic("browserpool: positive limit and launch function required")
	}
	return &Pool{
		slots:        make(chan struct{}, limit),
		launch:       launch,
		waitTimeout:  time.Minute,
		closeTimeout: 10 * time.Second,
	}
}

func (p *Pool) reserve(ctx context.Context) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	select {
	case p.slots <- struct{}{}:
		return nil
	default:
	}

	logrus.Warnf("浏览器名额已满（上限 %d），排队中", cap(p.slots))
	start := time.Now()
	timer := time.NewTimer(p.waitTimeout)
	defer timer.Stop()
	select {
	case p.slots <- struct{}{}:
		logrus.Infof("排队 %s 后取得浏览器名额", time.Since(start).Round(time.Millisecond))
		return nil
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		if err := ctx.Err(); err != nil {
			return err
		}
		return fmt.Errorf("%w：等待 %s 仍未取得名额（并发上限 %d），请稍后重试", ErrBusy, p.waitTimeout, cap(p.slots))
	}
}

// Acquire reserves a browser for a caller managing multiple tabs.
func (p *Pool) Acquire(ctx context.Context) (*Lease, error) {
	return p.acquire(ctx, maxHold)
}

func (p *Pool) acquire(ctx context.Context, hold time.Duration) (*Lease, error) {
	if err := p.reserve(ctx); err != nil {
		return nil, err
	}
	// Cancellation and a free slot can win the same select. The driver can
	// also panic during launch. Until handoff both paths must return the slot.
	handedOff := false
	defer func() {
		if !handedOff {
			<-p.slots
		}
	}()
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	driver := p.launch()
	if hold <= 0 || hold > maxHold {
		hold = maxHold
	}
	b := &Lease{pool: p, driver: driver, done: make(chan struct{})}
	b.timer = time.AfterFunc(hold, func() { b.finish(true) })
	handedOff = true
	if err := ctx.Err(); err != nil {
		b.Close()
		return nil, err
	}
	return b, nil
}

// Lease closes the driver and returns its slot exactly once, including when
// the watchdog fires while a CDP call (even the first NewPage) is stuck.
type Lease struct {
	pool   *Pool
	driver Browser
	done   chan struct{}
	once   sync.Once
	timer  *time.Timer
}

// Done closes when shutdown begins. A shared lease must stop taking work then.
func (b *Lease) Done() <-chan struct{} { return b.done }

func (b *Lease) check(ctx context.Context) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	select {
	case <-b.done:
		return ErrClosed
	default:
		return nil
	}
}

func (b *Lease) NewPage(ctx context.Context) (*rod.Page, error) {
	if err := b.check(ctx); err != nil {
		return nil, err
	}
	page := b.driver.NewPage()
	if err := b.check(ctx); err != nil {
		ClosePage(page)
		return nil, err
	}
	return page, nil
}

func (b *Lease) Close() { b.finish(false) }

func (b *Lease) finish(expired bool) {
	b.once.Do(func() {
		close(b.done)
		defer func() { <-b.pool.slots }()
		if expired {
			logrus.Error("浏览器占用超时，强制关闭 Chromium 并收回名额")
		} else {
			b.timer.Stop()
		}

		// The headless driver's MustClose uses a background context. It may
		// panic after a crash or hang while waiting for Chromium to exit.
		closed := make(chan struct{})
		go func() {
			defer close(closed)
			defer func() {
				if r := recover(); r != nil {
					logrus.Warnf("关闭浏览器出错: %v", r)
				}
			}()
			b.driver.Close()
		}()
		timer := time.NewTimer(b.pool.closeTimeout)
		defer timer.Stop()
		select {
		case <-closed:
		case <-timer.C:
			logrus.Errorf("关闭浏览器超过 %s 仍未完成，先归还名额", b.pool.closeTimeout)
		}
	})
}
