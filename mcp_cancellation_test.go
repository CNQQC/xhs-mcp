package main

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"github.com/xpzouying/xiaohongshu-mcp/internal/browserpool"
)

// Exercise the actual stateless HTTP transport. Calling the service directly
// would miss the SDK's detached JSON-RPC context.
func TestMCPDisconnectWhileWaitingForBrowser(t *testing.T) {
	svc := &XiaohongshuService{browsers: browserpool.New(1, func() browserpool.Browser { return batchTestBrowser{} })}
	server := NewAppServer(svc, "")
	router := setupRoutes(server)
	blocker, err := svc.browsers.Acquire(t.Context())
	require.NoError(t, err)
	var requests sync.WaitGroup
	defer func() {
		blocker.Close()
		requests.Wait()
	}()

	call := func(path string, id int) context.CancelFunc {
		ctx, cancel := context.WithCancel(t.Context())
		ref := server.refs.put(refTarget{FeedID: fmt.Sprint(id), XsecToken: "test-token"})
		body := fmt.Sprintf(`{"jsonrpc":"2.0","id":%d,"method":"tools/call","params":{"name":"get_feed_details","arguments":{"refs":[%q],"skip_comments":true}}}`, id, ref)
		req := httptest.NewRequestWithContext(ctx, http.MethodPost, path, strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Accept", "application/json, text/event-stream")
		requests.Add(1)
		go func() {
			defer requests.Done()
			router.ServeHTTP(httptest.NewRecorder(), req)
		}()
		return cancel
	}
	waitUsers := func(want int) {
		t.Helper()
		require.Eventually(t, func() bool {
			svc.feedBatches.mu.Lock()
			defer svc.feedBatches.mu.Unlock()
			b := svc.feedBatches.active
			if b == nil {
				return want == 0
			}
			return b.users == want
		}, 2*time.Second, time.Millisecond, "expected %d waiting batches", want)
	}

	cancelFirst := call("/mcp", 1)
	defer cancelFirst()
	waitUsers(1)
	cancelSecond := call("/mcp/", 2)
	defer cancelSecond()
	waitUsers(2)
	cancelFirst()
	waitUsers(1)
	cancelSecond()
	waitUsers(0)
}

func TestMCPDisconnectScope(t *testing.T) {
	httpCtx, disconnect := context.WithCancel(t.Context())
	disconnect()
	rpc, cancelRPC := context.WithCancel(context.WithValue(t.Context(), mcpHTTPContextKey{}, httpCtx))
	defer cancelRPC()
	for _, name := range []string{"search_feeds", "get_feed_detail", "get_feed_details", "check_login_status"} {
		read, stop := bindReadCancellation(rpc, name)
		require.ErrorIs(t, read.Err(), context.Canceled, name)
		stop()
	}
	for _, name := range []string{"publish_content", "post_comment_to_feed", "get_login_qrcode", "get_verification_qrcode", "list_notifications", "unknown"} {
		other, stop := bindReadCancellation(rpc, name)
		require.NoError(t, other.Err(), name)
		stop()
		require.NoError(t, rpc.Err())
	}
	live := context.WithValue(rpc, mcpHTTPContextKey{}, t.Context())
	read, stop := bindReadCancellation(live, "list_feeds")
	defer stop()
	cancelRPC()
	require.ErrorIs(t, read.Err(), context.Canceled)
}
