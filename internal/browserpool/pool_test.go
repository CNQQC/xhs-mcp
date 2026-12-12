package browserpool

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/go-rod/rod"
	"github.com/stretchr/testify/require"
)

type fakeBrowser struct {
	open  func() *rod.Page
	close func()
}

func (b fakeBrowser) NewPage() *rod.Page { return b.open() }
func (b fakeBrowser) Close() {
	if b.close != nil {
		b.close()
	}
}

func TestAcquireSkipsCanceledCallEvenWithFreeSlot(t *testing.T) {
	p := New(1, func() Browser { panic("unexpected launch") })
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	b, err := p.Acquire(ctx)
	require.ErrorIs(t, err, context.Canceled)
	require.Nil(t, b)
	require.Empty(t, p.slots)
}

func TestAcquireWhileBusy(t *testing.T) {
	p := New(1, func() Browser { return fakeBrowser{} })
	b, err := p.Acquire(t.Context())
	require.NoError(t, err)
	defer b.Close()
	require.Len(t, p.slots, 1)

	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	done := make(chan error, 1)
	go func() {
		_, err := p.Acquire(ctx)
		done <- err
	}()
	select {
	case err := <-done:
		t.Fatalf("acquired a busy slot: %v", err)
	case <-time.After(20 * time.Millisecond):
	}
	cancel()
	select {
	case err := <-done:
		require.ErrorIs(t, err, context.Canceled)
	case <-time.After(time.Second):
		t.Fatal("canceled request still waiting")
	}

	p.waitTimeout = 10 * time.Millisecond
	_, err = p.Acquire(t.Context())
	require.ErrorIs(t, err, ErrBusy)
	ctx, cancelDeadline := context.WithDeadline(t.Context(), time.Now().Add(-time.Second))
	defer cancelDeadline()
	_, err = p.Acquire(ctx)
	require.ErrorIs(t, err, context.DeadlineExceeded)
	require.Len(t, p.slots, 1)
}

func TestLaunchAndPageCreationPanicsReleaseSlot(t *testing.T) {
	p := New(1, func() Browser { panic("launch") })
	require.PanicsWithValue(t, "launch", func() { _, _ = p.Acquire(t.Context()) })
	require.Empty(t, p.slots)

	var closed atomic.Int32
	p.launch = func() Browser {
		return fakeBrowser{open: func() *rod.Page { panic("page") }, close: func() { closed.Add(1) }}
	}
	require.PanicsWithValue(t, "page", func() { _, _, _ = p.OpenPage(t.Context(), 0) })
	require.Empty(t, p.slots)
	require.EqualValues(t, 1, closed.Load())
}

func TestCancelDuringDriverLaunchDiscardsBrowser(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	var closed atomic.Bool
	p := New(1, func() Browser {
		cancel()
		return fakeBrowser{close: func() { closed.Store(true) }}
	})
	b, err := p.Acquire(ctx)
	require.ErrorIs(t, err, context.Canceled)
	require.Nil(t, b)
	require.True(t, closed.Load())
	require.Empty(t, p.slots)
}

func TestWithPageProtectsActionResultAndPanic(t *testing.T) {
	// A zero rod.Page panics on close, simulating a broken driver during cleanup.
	var closed atomic.Int32
	p := New(1, func() Browser {
		return fakeBrowser{open: func() *rod.Page { return &rod.Page{} }, close: func() { closed.Add(1) }}
	})
	want := errors.New("business error")
	value, err := WithPage(t.Context(), p, func(page *rod.Page) (int, error) { return 42, want })
	require.Equal(t, 42, value)
	require.ErrorIs(t, err, want)
	require.Empty(t, p.slots)
	require.PanicsWithValue(t, "action", func() {
		_, _ = WithPage(t.Context(), p, func(page *rod.Page) (int, error) { panic("action") })
	})
	require.EqualValues(t, 2, closed.Load())
	require.Empty(t, p.slots)
}

func TestOpenPageCleanupCanBeHandedOff(t *testing.T) {
	var closed atomic.Int32
	p := New(1, func() Browser {
		return fakeBrowser{open: func() *rod.Page { return &rod.Page{} }, close: func() { closed.Add(1) }}
	})
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	_, cleanup, err := p.OpenPage(ctx, 0)
	require.NoError(t, err)
	cancel() // The request may end before the scan completes.
	require.Len(t, p.slots, 1)
	var wg sync.WaitGroup
	for range 12 {
		wg.Add(1)
		go func() { defer wg.Done(); cleanup() }()
	}
	wg.Wait()
	require.Empty(t, p.slots)
	require.EqualValues(t, 1, closed.Load())
}

func TestWatchdogClosesEvenBeforeFirstTabAndLateCloseIsSafe(t *testing.T) {
	var closed atomic.Int32
	p := New(1, func() Browser { return fakeBrowser{close: func() { closed.Add(1) }} })
	b, err := p.acquire(t.Context(), 15*time.Millisecond)
	require.NoError(t, err)
	select {
	case <-b.Done():
	case <-time.After(time.Second):
		t.Fatal("watchdog missed lease")
	}
	_, err = b.NewPage(t.Context())
	require.ErrorIs(t, err, ErrClosed)
	next, err := p.Acquire(t.Context())
	require.NoError(t, err)
	defer next.Close()
	b.Close()
	require.Len(t, p.slots, 1)
	require.EqualValues(t, 1, closed.Load())
}

func TestCloseBoundedAndIdempotent(t *testing.T) {
	for _, mode := range []string{"panic", "blocked", "normal"} {
		t.Run(mode, func(t *testing.T) {
			var closed atomic.Int32
			block := make(chan struct{})
			defer close(block)
			p := New(1, func() Browser {
				return fakeBrowser{close: func() {
					closed.Add(1)
					switch mode {
					case "panic":
						panic("close")
					case "blocked":
						<-block
					}
				}}
			})
			p.closeTimeout = 30 * time.Millisecond
			b, err := p.acquire(t.Context(), 20*time.Millisecond)
			require.NoError(t, err)
			start := time.Now()
			b.Close()
			b.Close()
			require.Less(t, time.Since(start), time.Second)
			require.Empty(t, p.slots)
			time.Sleep(30 * time.Millisecond)
			require.EqualValues(t, 1, closed.Load())
		})
	}
}

func TestLatePageCannotEscapeAfterLeaseEnds(t *testing.T) {
	started := make(chan struct{})
	closed := make(chan struct{})
	p := New(1, func() Browser {
		return fakeBrowser{
			open: func() *rod.Page {
				close(started)
				<-closed
				return &rod.Page{}
			},
			close: func() { close(closed) },
		}
	})
	b, err := p.Acquire(t.Context())
	require.NoError(t, err)
	done := make(chan error, 1)
	go func() {
		_, err := b.NewPage(t.Context())
		done <- err
	}()
	<-started
	b.Close()
	require.ErrorIs(t, <-done, ErrClosed)
	require.Empty(t, p.slots)
}
