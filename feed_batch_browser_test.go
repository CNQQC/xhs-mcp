package main

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"github.com/go-rod/rod"
	"github.com/stretchr/testify/require"
	"github.com/xpzouying/xiaohongshu-mcp/internal/browserpool"
	"github.com/xpzouying/xiaohongshu-mcp/xiaohongshu"
)

type batchTestBrowser struct{ onClose func() }

func (batchTestBrowser) NewPage() *rod.Page { return &rod.Page{} }
func (b batchTestBrowser) Close() {
	if b.onClose != nil {
		b.onClose()
	}
}

func testBrowsers() *browserpool.Pool {
	return browserpool.New(2, func() browserpool.Browser { return batchTestBrowser{} })
}

func TestFeedBatchPoolSharesBrowserUntilLastBatchEnds(t *testing.T) {
	var pool feedBatchPool
	launches, closes := 0, 0
	launch := browserpool.New(1, func() browserpool.Browser {
		launches++
		return batchTestBrowser{onClose: func() { closes++ }}
	}).Acquire
	ctx := context.Background()
	first, shared, err := pool.acquire(ctx, false, launch)
	require.NoError(t, err)
	require.False(t, shared)

	second, shared, err := pool.acquire(ctx, false, launch)
	require.NoError(t, err)
	require.True(t, shared)
	require.Same(t, first, second)
	require.Equal(t, 1, launches)
	require.Len(t, first.pages, feedBatchConcurrency)

	pool.release(first)
	require.Zero(t, closes)
	pool.release(second)
	require.Equal(t, 1, closes)
	require.Nil(t, pool.active)
}

func TestFeedBatchPoolWaitForLaunchCanBeCanceled(t *testing.T) {
	var pool feedBatchPool
	launchStarted := make(chan struct{})
	allowLaunch := make(chan struct{})
	finished := make(chan error, 1)
	go func() {
		batch, _, err := pool.acquire(context.Background(), false, func(ctx context.Context) (*browserpool.Lease, error) {
			close(launchStarted)
			<-allowLaunch
			return testBrowsers().Acquire(ctx)
		})
		if err == nil {
			pool.release(batch)
		}
		finished <- err
	}()
	t.Cleanup(func() {
		close(allowLaunch)
		require.NoError(t, <-finished)
		require.Nil(t, pool.active)
	})
	<-launchStarted

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Millisecond)
	defer cancel()
	batch, shared, err := pool.acquire(ctx, false, nil)
	require.ErrorIs(t, err, context.DeadlineExceeded)
	require.True(t, shared)
	require.Nil(t, batch)
}

func TestFeedBatchPoolCanOpenAfterLaunchFails(t *testing.T) {
	var pool feedBatchPool
	ctx := context.Background()
	_, _, err := pool.acquire(ctx, false, func(ctx context.Context) (*browserpool.Lease, error) {
		panic("failed to launch")
	})
	require.ErrorContains(t, err, "启动批量详情浏览器失败")
	require.NotContains(t, err.Error(), "failed to launch")
	require.Nil(t, pool.active)

	batch, shared, err := pool.acquire(ctx, false, testBrowsers().Acquire)
	require.NoError(t, err)
	require.False(t, shared)
	pool.release(batch)
}

func TestDeleteCookiesPreventsNewBatchFromReusingLogin(t *testing.T) {
	path := filepath.Join(t.TempDir(), "cookies.json")
	t.Setenv("COOKIES_PATH", path)
	require.NoError(t, os.WriteFile(path, []byte("[]"), 0600))
	s := &XiaohongshuService{}
	launch := testBrowsers().Acquire
	ctx := context.Background()
	first, _, err := s.feedBatches.acquire(ctx, false, launch)
	require.NoError(t, err)
	require.NoError(t, s.DeleteCookies(ctx))

	second, shared, err := s.feedBatches.acquire(ctx, false, launch)
	require.NoError(t, err)
	require.False(t, shared)
	require.NotSame(t, first, second)
	s.feedBatches.release(first)

	third, shared, err := s.feedBatches.acquire(ctx, false, launch)
	require.NoError(t, err)
	require.True(t, shared)
	require.Same(t, second, third)
	s.feedBatches.release(third)
	s.feedBatches.release(second)
}

func TestFeedBatchReusesSuccessfulTab(t *testing.T) {
	var pool feedBatchPool
	batch, _, err := pool.acquire(t.Context(), false, testBrowsers().Acquire)
	require.NoError(t, err)
	defer pool.release(batch)
	// Use one tab so the next read necessarily receives the same page.
	batch.pages = make(chan *rod.Page, 1)
	page := &rod.Page{}
	batch.pages <- page

	for range 2 {
		_, err := batch.withPage(context.Background(), func(borrowed *rod.Page) (*xiaohongshu.FeedDetailResponse, error) {
			require.Same(t, page, borrowed)
			return &xiaohongshu.FeedDetailResponse{}, nil
		})
		require.NoError(t, err)
	}
}

func TestCancelFirstBatchWhileQueuedKeepsOtherBatchAlive(t *testing.T) {
	var pool feedBatchPool
	var launches atomic.Int32
	browsers := browserpool.New(1, func() browserpool.Browser {
		launches.Add(1)
		return batchTestBrowser{}
	})
	// A different operation owns the sole process slot.
	blocker, err := browsers.Acquire(t.Context())
	require.NoError(t, err)
	defer blocker.Close()
	firstCtx, cancelFirst := context.WithCancel(t.Context())
	defer cancelFirst()
	firstDone := make(chan error, 1)
	queued := make(chan struct{})
	go func() {
		_, _, err := pool.acquire(firstCtx, false, func(ctx context.Context) (*browserpool.Lease, error) {
			close(queued)
			return browsers.Acquire(ctx)
		})
		firstDone <- err
	}()
	<-queued

	type result struct {
		batch  *feedBatchBrowser
		shared bool
		err    error
	}
	secondDone := make(chan result, 1)
	go func() {
		b, shared, err := pool.acquire(t.Context(), true, browsers.Acquire)
		secondDone <- result{b, shared, err}
	}()
	require.Eventually(t, func() bool {
		pool.mu.Lock()
		defer pool.mu.Unlock()
		return pool.active != nil && pool.active.users == 2
	}, time.Second, time.Millisecond)
	cancelFirst()
	select {
	case err := <-firstDone:
		require.ErrorIs(t, err, context.Canceled)
	case <-time.After(time.Second):
		t.Fatal("first caller still waiting")
	}
	blocker.Close()
	select {
	case second := <-secondDone:
		require.NoError(t, second.err)
		require.True(t, second.shared)
		pool.release(second.batch)
	case <-time.After(time.Second):
		t.Fatal("second caller lost the shared launch")
	}
	require.EqualValues(t, 2, launches.Load()) // blocker + one batch browser
	require.Nil(t, pool.active)
}

func TestLastWaiterCancelsLaunchAndLateArrivalIsClosed(t *testing.T) {
	var pool feedBatchPool
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	started := make(chan struct{})
	abandoned := make(chan struct{})
	closed := make(chan struct{})
	finished := make(chan error, 1)
	go func() {
		_, _, err := pool.acquire(ctx, false, func(launchCtx context.Context) (*browserpool.Lease, error) {
			close(started)
			<-launchCtx.Done()
			close(abandoned)
			// A driver which could not be interrupted has finished starting.
			return browserpool.New(1, func() browserpool.Browser {
				return batchTestBrowser{onClose: func() { close(closed) }}
			}).Acquire(t.Context())
		})
		finished <- err
	}()
	<-started
	cancel()
	require.ErrorIs(t, <-finished, context.Canceled)
	require.Nil(t, pool.active)
	for _, signal := range []chan struct{}{abandoned, closed} {
		select {
		case <-signal:
		case <-time.After(time.Second):
			t.Fatal("orphaned browser launch")
		}
	}
}

func TestExpiredBatchLeaseIsReplaced(t *testing.T) {
	var pool feedBatchPool
	browsers := testBrowsers()
	first, _, err := pool.acquire(t.Context(), false, browsers.Acquire)
	require.NoError(t, err)
	first.browser.Close() // watchdog has fired
	_, err = first.withPage(t.Context(), nil)
	require.ErrorIs(t, err, browserpool.ErrClosed)

	second, shared, err := pool.acquire(t.Context(), false, browsers.Acquire)
	require.NoError(t, err)
	require.False(t, shared)
	pool.release(first)
	require.Same(t, second, pool.active)
	pool.release(second)
}

func TestBatchDropsFailedAndPanickedTabs(t *testing.T) {
	var pool feedBatchPool
	batch, _, err := pool.acquire(t.Context(), false, testBrowsers().Acquire)
	require.NoError(t, err)
	defer pool.release(batch)
	batch.pages = make(chan *rod.Page, 1)
	batch.pages <- nil

	var failed *rod.Page
	want := errors.New("navigation failed")
	_, err = batch.withPage(t.Context(), func(page *rod.Page) (*xiaohongshu.FeedDetailResponse, error) {
		failed = page
		return nil, want
	})
	require.ErrorIs(t, err, want)
	require.PanicsWithValue(t, "navigation panic", func() {
		_, _ = batch.withPage(t.Context(), func(page *rod.Page) (*xiaohongshu.FeedDetailResponse, error) {
			require.NotSame(t, failed, page)
			panic("navigation panic")
		})
	})
	require.Len(t, batch.pages, 1)
	require.Nil(t, <-batch.pages)
}
