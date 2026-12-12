//go:build integration

package browserpool

import (
	"context"
	"os"
	"testing"
	"time"

	"github.com/go-rod/rod"
	"github.com/stretchr/testify/require"
	"github.com/xpzouying/headless_browser"
)

// Use a temporary profile, no cookies, and only local pages.
func TestBrowserPoolWithChrome(t *testing.T) {
	bin := os.Getenv("XHS_FIXTURE_CHROME")
	if bin == "" {
		t.Skip("set XHS_FIXTURE_CHROME to run the Chrome fixture")
	}
	p := New(1, func() Browser {
		return headless_browser.New(headless_browser.WithChromeBinPath(bin), headless_browser.WithHeadless(true), headless_browser.WithStealthJS(false))
	})
	ctx, cancel := context.WithCancel(t.Context())
	page, cleanup, err := p.OpenPage(ctx, 0)
	cancel()
	require.NoError(t, err)
	defer cleanup()
	// A scan still owns its page after the request returns.
	page.Timeout(5 * time.Second).MustSetDocumentContent("<title>scan</title>")
	require.Equal(t, "scan", page.Timeout(5*time.Second).MustEval("() => document.title").String())
	cleanup()
	require.Empty(t, p.slots)

	title, err := WithPage(t.Context(), p, func(page *rod.Page) (string, error) {
		pg := page.Timeout(5 * time.Second)
		pg.MustSetDocumentContent("<title>next</title>")
		return pg.MustEval("() => document.title").String(), nil
	})
	require.NoError(t, err)
	require.Equal(t, "next", title)
	require.Empty(t, p.slots)
}
