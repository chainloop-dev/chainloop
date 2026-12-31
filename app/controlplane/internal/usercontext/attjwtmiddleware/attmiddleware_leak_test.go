//
// Copyright 2026 The Chainloop Authors.
//
// Licensed under the Apache License, Version 2.0 (the "License");
// you may not use this file except in compliance with the License.
// You may obtain a copy of the License at
//
//     http://www.apache.org/licenses/LICENSE-2.0
//
// Unless required by applicable law or agreed to in writing, software
// distributed under the License is distributed on an "AS IS" BASIS,
// WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
// See the License for the specific language governing permissions and
// limitations under the License.

// Regression guard for PFM-8809: the federated-auth outbound HTTP call must not
// leak goroutines (and sockets) against a half-open upstream. Before the fix,
// callFederatedProvider built its request with http.NewRequest (no context) on a
// client with no Timeout, so a verify endpoint that accepts the connection but
// never answers pinned the handler goroutine in (*persistConn).roundTrip forever.
// The fix threads the request context (http.NewRequestWithContext) and uses a
// bounded client; these tests drive the real callFederatedProvider against a
// hanging server and assert that both the context deadline AND the client Timeout
// unblock the call.
package attjwtmiddleware

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"runtime"
	"runtime/pprof"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/chainloop-dev/chainloop/pkg/cache"
	"github.com/golang-jwt/jwt/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// leakParkFrame is the net/http stack frame a stuck client.Do parks in.
const leakParkFrame = "net/http.(*persistConn).roundTrip"

// leakMissCache is a cache.Cache[*jwt.MapClaims] whose Get always misses, so
// callFederatedProvider always proceeds to the outbound HTTP call.
type leakMissCache struct{}

func (leakMissCache) Get(_ context.Context, _ string) (*jwt.MapClaims, bool, error) {
	return nil, false, nil
}
func (leakMissCache) Set(_ context.Context, _ string, _ *jwt.MapClaims) error { return nil }
func (leakMissCache) Delete(_ context.Context, _ string) error                { return nil }
func (leakMissCache) Purge(_ context.Context) error                           { return nil }

// leakHangingServer accepts the request and then blocks without ever answering,
// until either stop is closed (cleanup) or the request context is canceled (the
// client gave up — ctx deadline or client Timeout).
type leakHangingServer struct {
	srv      *httptest.Server
	stop     chan struct{}
	arrivals *atomic.Int64
}

func newLeakHangingServer() *leakHangingServer {
	stop := make(chan struct{})
	arrivals := &atomic.Int64{}
	srv := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		arrivals.Add(1)
		select {
		case <-stop:
		case <-r.Context().Done():
		}
	}))
	return &leakHangingServer{srv: srv, stop: stop, arrivals: arrivals}
}

// Close releases parked handlers BEFORE stopping the server: httptest's Close
// waits for in-flight requests, so draining first avoids hanging the test.
func (s *leakHangingServer) Close() {
	close(s.stop)
	s.srv.Close()
}

// leakCountParked sums, from the aggregated (debug=1) goroutine profile, the
// number of goroutines whose stack contains leakParkFrame.
func leakCountParked() int {
	var b strings.Builder
	_ = pprof.Lookup("goroutine").WriteTo(&b, 1)
	total := 0
	for _, block := range strings.Split(b.String(), "\n\n") {
		if !strings.Contains(block, leakParkFrame) {
			continue
		}
		header := strings.TrimSpace(block)
		if i := strings.IndexByte(header, '\n'); i >= 0 {
			header = header[:i]
		}
		var n int
		if _, err := fmt.Sscanf(header, "%d @", &n); err == nil {
			total += n
		}
	}
	return total
}

// leakWaitParkedBelow polls until fewer than threshold goroutines are parked in
// leakParkFrame, or timeout elapses; it returns the last observed count.
func leakWaitParkedBelow(threshold int, timeout time.Duration) int {
	deadline := time.Now().Add(timeout)
	for {
		n := leakCountParked()
		if n < threshold || time.Now().After(deadline) {
			return n
		}
		time.Sleep(20 * time.Millisecond)
	}
}

// leakWaitWG waits for wg with a timeout; false means it did not complete in time.
func leakWaitWG(wg *sync.WaitGroup, timeout time.Duration) bool {
	done := make(chan struct{})
	go func() { wg.Wait(); close(done) }()
	select {
	case <-done:
		return true
	case <-time.After(timeout):
		return false
	}
}

func TestFederatedProviderCallDoesNotLeak(t *testing.T) {
	// The request context deadline must abort the in-flight call (the fix threads
	// ctx via http.NewRequestWithContext). Previously the call ignored ctx entirely.
	t.Run("context deadline unblocks the call", func(t *testing.T) {
		server := newLeakHangingServer()
		defer server.Close()

		runtime.GC()
		baseline := leakCountParked()

		const K = 30
		var wg sync.WaitGroup
		for i := 0; i < K; i++ {
			wg.Add(1)
			go func() {
				defer wg.Done()
				ctx, cancel := context.WithTimeout(context.Background(), 300*time.Millisecond)
				defer cancel()
				// Real production entrypoint.
				_, err := callFederatedProvider(ctx, server.srv.URL, "faketoken", "orgName", leakMissCache{})
				assert.Error(t, err, "expected an error from callFederatedProvider against a hanging upstream")
			}()
		}

		// 3s budget sits well under the client Timeout, so a dropped request
		// context (calls would then fall back to the much longer client Timeout)
		// is caught here rather than masked by the backstop.
		require.True(t, leakWaitWG(&wg, 3*time.Second), "callFederatedProvider calls did not return within 3s against a hanging upstream => context not threaded / leak regression (baseline parked=%d)", baseline)
		n := leakWaitParkedBelow(K, 5*time.Second)
		assert.Less(t, n, K, "goroutines still parked in %s after context cancellation (baseline %d)", leakParkFrame, baseline)
	})

	// With a context that carries no deadline, the bounded client Timeout must
	// still abort the call. The shared client's Timeout is shrunk so the backstop
	// fires fast; tests in a package run sequentially, so the override is safe.
	t.Run("client timeout backstops a deadline-less context", func(t *testing.T) {
		restore := federatedAuthClient
		federatedAuthClient = &http.Client{Timeout: 300 * time.Millisecond}
		defer func() { federatedAuthClient = restore }()

		server := newLeakHangingServer()
		defer server.Close()

		done := make(chan error, 1)
		go func() {
			_, err := callFederatedProvider(context.Background(), server.srv.URL, "faketoken", "orgName", leakMissCache{})
			done <- err
		}()
		select {
		case err := <-done:
			assert.Error(t, err, "expected a timeout error from callFederatedProvider")
		case <-time.After(5 * time.Second):
			require.Fail(t, "callFederatedProvider with context.Background() did not return => client Timeout backstop missing (leak regression)")
		}
	})
}

var _ cache.Cache[*jwt.MapClaims] = leakMissCache{}
