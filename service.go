package main

import (
	"os"
	"strconv"
	"sync"

	"github.com/sirupsen/logrus"
	"github.com/xpzouying/xiaohongshu-mcp/browser"
	"github.com/xpzouying/xiaohongshu-mcp/configs"
	"github.com/xpzouying/xiaohongshu-mcp/internal/browserpool"
)

// XiaohongshuService is shared by REST and MCP. Only overlapping read-only
// batches share a browser. Login and verification share one pending scan.
type XiaohongshuService struct {
	browsers    *browserpool.Pool
	feedBatches feedBatchPool
	scans       loginSessions
	links       verifyLinks
}

// Keep the process-wide limit even if more than one server is constructed.
// Each new browser reads the current cookies through browser.NewBrowser.
var processBrowsers = sync.OnceValue(func() *browserpool.Pool {
	n := browserConcurrency()
	logrus.Infof("浏览器并发上限: %d", n)
	return browserpool.New(n, func() browserpool.Browser {
		return browser.NewBrowser(configs.IsHeadless(),
			browser.WithFingerprintSeed(configs.FingerprintSeed()),
			browser.WithProxy(configs.Proxy()),
		)
	})
})

func NewXiaohongshuService() *XiaohongshuService {
	return &XiaohongshuService{browsers: processBrowsers()}
}

func browserConcurrency() int {
	const fallback = 2
	if v := os.Getenv("XHS_BROWSER_CONCURRENCY"); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n > 0 {
			return n
		}
		logrus.Warnf("XHS_BROWSER_CONCURRENCY=%q 不是正整数，回退到 %d", v, fallback)
	}
	return fallback
}
