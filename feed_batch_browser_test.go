package main

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/go-rod/rod"
	"github.com/stretchr/testify/require"
	"github.com/xpzouying/xiaohongshu-mcp/xiaohongshu"
)

func TestFeedBatchPoolSharesBrowserUntilLastBatchEnds(t *testing.T) {
	var pool feedBatchPool
	launches, closes := 0, 0
	launch := func(context.Context) *leasedBrowser {
		launches++
		return newLease(nil, func() { closes++ }, func() {}, time.Minute)
	}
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
		batch, _, err := pool.acquire(context.Background(), false, func(context.Context) *leasedBrowser {
			close(launchStarted)
			<-allowLaunch
			return newLease(nil, func() {}, func() {}, time.Minute)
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
	_, _, err := pool.acquire(ctx, false, func(context.Context) *leasedBrowser {
		panic("failed to launch")
	})
	require.ErrorContains(t, err, "failed to launch")
	require.Nil(t, pool.active)

	batch, shared, err := pool.acquire(ctx, false, func(context.Context) *leasedBrowser {
		return newLease(nil, func() {}, func() {}, time.Minute)
	})
	require.NoError(t, err)
	require.False(t, shared)
	pool.release(batch)
}

func TestDeleteCookiesPreventsNewBatchFromReusingLogin(t *testing.T) {
	path := filepath.Join(t.TempDir(), "cookies.json")
	t.Setenv("COOKIES_PATH", path)
	require.NoError(t, os.WriteFile(path, []byte("[]"), 0600))
	s := &XiaohongshuService{}
	launch := func(context.Context) *leasedBrowser {
		return newLease(nil, func() {}, func() {}, time.Minute)
	}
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
	batch := &feedBatchBrowser{pages: make(chan *rod.Page, 1)}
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
