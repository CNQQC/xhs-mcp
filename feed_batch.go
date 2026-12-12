package main

import (
	"context"
	"errors"
	"runtime/debug"
	"sync"
	"time"

	"github.com/go-rod/rod"
	"github.com/sirupsen/logrus"
	"github.com/xpzouying/xiaohongshu-mcp/humanize"
	"github.com/xpzouying/xiaohongshu-mcp/xiaohongshu"
)

// 批量获取笔记详情。
//
// 重叠的批量请求共用一个 Chromium 和一组可复用的标签页。每批独立返回结果。

const (
	// feedBatchMax 单次最多几条。线上实测（2 核 / 1200MB，含等首屏评论）10 条要 57 秒，
	// 贴着 MCP 客户端常见的 60 秒超时；6 条约 35 秒，留足余量。
	feedBatchMax = 6

	// feedBatchConcurrency 同一浏览器里同时开的标签页数。线上实测 10 条：
	// 3 路 56 秒、峰值 891MB；2 路 57 秒、峰值 751MB——2 核 CPU 是瓶颈，多开不快，只多吃内存。
	feedBatchConcurrency = 2
)

// feedTarget 仅包含读取详情所需的字段，短引用的解析和投影由 MCP 处理。
type feedTarget struct {
	FeedID    string
	XsecToken string
}

// feedDetailResult 批量里的一条，err 非空即这条失败。
type feedDetailResult struct {
	detail *xiaohongshu.FeedDetailResponse
	err    error
}

// GetFeedDetails 批量获取详情，结果与 targets 一一对应。只取首屏评论，不滚动加载。
func (s *XiaohongshuService) GetFeedDetails(ctx context.Context, targets []feedTarget, config xiaohongshu.FeedDetailConfig) []feedDetailResult {
	if len(targets) == 0 {
		return []feedDetailResult{}
	}
	started := time.Now()
	batch, shared, err := s.feedBatches.acquire(ctx, config.SkipComments, s.browsers.Acquire)
	if err != nil {
		results := make([]feedDetailResult, len(targets))
		for i := range results {
			results[i].err = err
		}
		return results
	}
	browserReady := time.Now()
	concurrency := cap(batch.pages)
	defer func() {
		logrus.Infof("批量详情耗时: 笔记=%d 共用标签页上限=%d 复用浏览器=%t 浏览器准备=%s 总计=%s 跳过评论=%t 请求=%s",
			len(targets), concurrency, shared, browserReady.Sub(started), time.Since(started), config.SkipComments, requestIDFromContext(ctx))
	}()
	defer s.feedBatches.release(batch)
	if !config.SkipComments {
		// 保留原有的首屏评论等待预算，即使这一批共用的是单标签页浏览器。
		rounds := (len(targets) + feedBatchConcurrency - 1) / feedBatchConcurrency
		if rounds > 1 {
			config.FirstCommentsTimeout = xiaohongshu.DefaultFeedDetailConfig().FirstCommentsTimeout / time.Duration(rounds)
		}
	}
	return fetchConcurrently(ctx, len(targets), concurrency,
		func(ctx context.Context, i int) (*xiaohongshu.FeedDetailResponse, error) {
			return batch.withPage(ctx, func(page *rod.Page) (*xiaohongshu.FeedDetailResponse, error) {
				return xiaohongshu.NewFeedDetailAction(page).
					GetFeedDetailWithConfig(ctx, targets[i].FeedID, targets[i].XsecToken, false, config)
			})
		})
}

// fetchConcurrently 最多 limit 路并发执行 fetch(0..n-1)，结果按下标返回。
// ctx 取消后不再开新的，没开始的记为 ctx 错误。
func fetchConcurrently(
	ctx context.Context, n, limit int,
	fetch func(ctx context.Context, i int) (*xiaohongshu.FeedDetailResponse, error),
) []feedDetailResult {
	results := make([]feedDetailResult, n)
	sem := make(chan struct{}, limit)
	var wg sync.WaitGroup

	for i := range n {
		if i > 0 {
			// 错开开页时间，别让几个标签页在同一瞬间一起导航
			humanize.Delay(ctx, humanize.BeforeClick)
		}

		select {
		case sem <- struct{}{}:
		case <-ctx.Done():
		}
		// 两个分支可能同时就绪，以 ctx 为准
		if err := ctx.Err(); err != nil {
			for j := i; j < n; j++ {
				results[j].err = err
			}
			break
		}

		wg.Add(1)
		go func() {
			defer wg.Done()
			defer func() { <-sem }()
			results[i] = safeFetch(ctx, i, fetch)
		}()
	}

	wg.Wait()
	return results
}

// safeFetch 把 panic 转成这一条的错误。
// 子 goroutine 里的 panic 没有 withPanicRecovery 兜底，不接住会带崩整个进程。
func safeFetch(
	ctx context.Context, i int,
	fetch func(ctx context.Context, i int) (*xiaohongshu.FeedDetailResponse, error),
) (r feedDetailResult) {
	defer func() {
		if p := recover(); p != nil {
			logrus.Errorf("批量详情第 %d 条 panic: %v\n%s", i+1, p, debug.Stack())
			// Only expose a stable error category. Driver panic text can contain URLs and credentials.
			cause, _ := p.(error)
			err := ctx.Err()
			if err == nil {
				switch {
				case errors.Is(cause, context.Canceled):
					err = context.Canceled
				case errors.Is(cause, context.DeadlineExceeded):
					err = context.DeadlineExceeded
				default:
					err = errors.New("内部错误: 读取笔记详情失败")
				}
			}
			r = feedDetailResult{err: err}
		}
	}()

	detail, err := fetch(ctx, i)
	return feedDetailResult{detail: detail, err: err}
}
