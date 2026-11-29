package llmtest

import (
	"context"
	"testing"
	"time"
)

// Within runs call and fails the test at once if it has not returned after limit.
//
// Several tests use a client or a server that waits until its context ends, to prove
// that a deadline ends the call. Without this guard, a lost deadline would make such a
// test wait until go test's own timeout, which names no cause. With it, the test fails
// in seconds and says which deadline was missing (what). The context passed to call is
// cancelled afterwards either way, so a blocked call returns and its goroutine ends.
func Within(t testing.TB, limit time.Duration, what string, call func(ctx context.Context)) {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		defer close(done)
		call(ctx)
	}()
	select {
	case <-done:
		cancel()
	case <-time.After(limit):
		cancel()
		t.Fatalf("the call did not return within %v: %s", limit, what)
	}
}
