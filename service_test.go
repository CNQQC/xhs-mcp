package main

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"github.com/xpzouying/xiaohongshu-mcp/internal/browserpool"
	"github.com/xpzouying/xiaohongshu-mcp/xiaohongshu"
)

func TestBrowserConcurrency(t *testing.T) {
	for value, want := range map[string]int{"": 2, "1": 1, "3": 3, "0": 2, "-1": 2, "invalid": 2} {
		t.Run("limit="+value, func(t *testing.T) {
			t.Setenv("XHS_BROWSER_CONCURRENCY", value)
			require.Equal(t, want, browserConcurrency())
		})
	}
	require.Same(t, NewXiaohongshuService().browsers, NewXiaohongshuService().browsers)
}

func TestCanceledServiceCallsDoNotLaunchOrReplaceScan(t *testing.T) {
	s := &XiaohongshuService{browsers: browserpool.New(1, func() browserpool.Browser { panic("unexpected launch") })}
	canceled := false
	s.scans.start(func() { canceled = true }, releasedNow())
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	_, err := s.GetLoginQrcode(ctx)
	require.ErrorIs(t, err, context.Canceled)
	_, err = s.GetVerificationQrcode(ctx)
	require.ErrorIs(t, err, context.Canceled)
	require.False(t, canceled)
	_, err = s.GetFeedDetail(ctx, "id", "token", false)
	require.ErrorIs(t, err, context.Canceled)
	_, err = s.LikeFeed(ctx, "id", "token")
	require.ErrorIs(t, err, context.Canceled)
	_, err = s.GetUnreadCount(ctx)
	require.ErrorIs(t, err, context.Canceled)

	batch := s.GetFeedDetails(ctx, []feedTarget{{FeedID: "one"}, {FeedID: "two"}}, xiaohongshu.DefaultFeedDetailConfig())
	require.Len(t, batch, 2)
	for _, item := range batch {
		require.ErrorIs(t, item.err, context.Canceled)
	}
	server := &AppServer{xiaohongshuService: s}
	result := server.handleSearchFeeds(ctx, SearchFeedsArgs{Keyword: "test"})
	require.True(t, result.IsError)
	info := result.StructuredContent["error"].(*MCPError)
	require.Equal(t, "CANCELLED", info.Code)
	require.False(t, info.Retryable)
}

func TestScanWaitRespectsCancellation(t *testing.T) {
	var scans loginSessions
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	scans.start(cancel, make(chan struct{}))
	start := time.Now()
	require.ErrorIs(t, scans.cancelPending(ctx), context.Canceled)
	require.Less(t, time.Since(start), time.Second)
}

func TestBrowserBusyErrorCompatibility(t *testing.T) {
	for _, err := range []error{fmt.Errorf("wrapped: %w", browserpool.ErrBusy), fmt.Errorf("浏览器繁忙：等待超时")} {
		info := classifyMCPError(err, "")
		require.Equal(t, "BROWSER_BUSY", info.Code)
		require.True(t, info.Retryable)
	}
}

func TestPublishSchedule(t *testing.T) {
	now := time.Date(2026, 12, 12, 9, 0, 0, 0, time.FixedZone("UTC+8", 8*3600))
	got, err := publishSchedule("", now)
	require.NoError(t, err)
	require.Nil(t, got)
	_, err = publishSchedule("invalid", now)
	require.ErrorContains(t, err, "ISO8601")
	for _, offset := range []time.Duration{time.Hour, 14 * 24 * time.Hour} {
		want := now.Add(offset)
		got, err := publishSchedule(want.UTC().Format(time.RFC3339), now)
		require.NoError(t, err)
		require.True(t, want.Equal(*got))
	}
	for _, offset := range []time.Duration{time.Hour - time.Second, 14*24*time.Hour + time.Second} {
		_, err := publishSchedule(now.Add(offset).Format(time.RFC3339), now)
		require.Error(t, err)
	}
}
