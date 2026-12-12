package main

import (
	"context"
	"net/http"
)

type mcpHTTPContextKey struct{}

// The SDK detaches JSON-RPC handling from the HTTP request, but propagates
// context values. In stateless JSON mode each POST owns its own responses.
func statelessMCPHandler(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ctx := context.WithValue(r.Context(), mcpHTTPContextKey{}, r.Context())
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}

// Keep the SDK context (including explicit RPC cancellation) and also stop
// reads on disconnect. Writes and background scan sessions must not be
// interrupted just because the HTTP response can no longer be delivered.
func bindReadCancellation(ctx context.Context, tool string) (context.Context, context.CancelFunc) {
	switch tool {
	case "check_login_status", "list_feeds", "search_feeds", "get_feed_detail", "get_feed_details",
		"get_feed_image", "user_profile", "get_my_profile", "get_unread_count":
	default:
		return ctx, func() {}
	}
	request, ok := ctx.Value(mcpHTTPContextKey{}).(context.Context)
	if !ok {
		return ctx, func() {}
	}
	ctx, cancel := context.WithCancel(ctx)
	stop := context.AfterFunc(request, cancel)
	if request.Err() != nil {
		cancel()
	}
	return ctx, func() {
		stop()
		cancel()
	}
}
