package sleeper

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"
)

func TestClientRetryOn429WithBackoffAndRetryAfter(t *testing.T) {
	var attempts atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n := attempts.Add(1)
		switch n {
		case 1:
			w.Header().Set("Retry-After", "2")
			w.WriteHeader(http.StatusTooManyRequests)
			_, _ = w.Write([]byte(`{"error":"rate limited"}`))
		case 2:
			w.WriteHeader(http.StatusTooManyRequests)
			_, _ = w.Write([]byte(`{"error":"still rate limited"}`))
		default:
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte(`{"season":"2026","leg":5}`))
		}
	}))
	defer srv.Close()

	var sleeps []time.Duration
	client := NewClient(
		WithBaseURL(srv.URL),
		WithRateLimit(0),
		WithMaxRetries(3),
		WithBackoff(100*time.Millisecond, 5*time.Second),
		WithSleepFunc(func(_ context.Context, d time.Duration) error {
			sleeps = append(sleeps, d)
			return nil
		}),
	)

	raw, state, err := client.GetNFLState(context.Background())
	if err != nil {
		t.Fatalf("GetNFLState failed after retries: %v", err)
	}
	if got := attempts.Load(); got != 3 {
		t.Fatalf("attempts = %d, want 3", got)
	}
	if string(raw) != `{"season":"2026","leg":5}` {
		t.Errorf("raw = %q, want expected JSON", string(raw))
	}
	if state.Season != "2026" || state.Leg != 5 {
		t.Errorf("state = %+v, want season=2026 leg=5", state)
	}
	if len(sleeps) != 2 {
		t.Fatalf("sleep calls = %d (%v), want 2", len(sleeps), sleeps)
	}
	if sleeps[0] != 2*time.Second {
		t.Errorf("first sleep (Retry-After) = %v, want 2s", sleeps[0])
	}
	// Attempt index 1 (second failure) with initialBackoff=100ms -> 100ms * 2^1 = 200ms.
	if sleeps[1] != 200*time.Millisecond {
		t.Errorf("second sleep (exponential backoff) = %v, want 200ms", sleeps[1])
	}
}

func TestClientRetryOn5xxAndExhaustion(t *testing.T) {
	t.Run("recovers after 503", func(t *testing.T) {
		var attempts atomic.Int32
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if attempts.Add(1) < 3 {
				w.WriteHeader(http.StatusServiceUnavailable)
				_, _ = w.Write([]byte("upstream busy"))
				return
			}
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte(`[]`))
		}))
		defer srv.Close()

		var sleeps []time.Duration
		client := NewClient(
			WithBaseURL(srv.URL),
			WithRateLimit(0),
			WithMaxRetries(3),
			WithBackoff(50*time.Millisecond, 1*time.Second),
			WithSleepFunc(func(_ context.Context, d time.Duration) error {
				sleeps = append(sleeps, d)
				return nil
			}),
		)

		raw, err := client.Get(context.Background(), "/league/1/users")
		if err != nil {
			t.Fatalf("Get failed: %v", err)
		}
		if string(raw) != "[]" {
			t.Errorf("raw = %q, want []", string(raw))
		}
		if len(sleeps) != 2 || sleeps[0] != 50*time.Millisecond || sleeps[1] != 100*time.Millisecond {
			t.Errorf("sleeps = %v, want [50ms 100ms]", sleeps)
		}
	})

	t.Run("fails after max retries", func(t *testing.T) {
		var attempts atomic.Int32
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			attempts.Add(1)
			w.WriteHeader(http.StatusBadGateway)
			_, _ = w.Write([]byte("bad gateway"))
		}))
		defer srv.Close()

		client := NewClient(
			WithBaseURL(srv.URL),
			WithRateLimit(0),
			WithMaxRetries(2),
			WithBackoff(10*time.Millisecond, 100*time.Millisecond),
			WithSleepFunc(func(_ context.Context, _ time.Duration) error { return nil }),
		)

		_, err := client.Get(context.Background(), "/state/nfl")
		if err == nil {
			t.Fatal("expected error after exhausting retries")
		}
		var statusErr *HTTPStatusError
		if !errors.As(err, &statusErr) {
			t.Fatalf("expected *HTTPStatusError, got %T: %v", err, err)
		}
		if statusErr.StatusCode != http.StatusBadGateway {
			t.Errorf("StatusCode = %d, want 502", statusErr.StatusCode)
		}
		if got := attempts.Load(); got != 3 {
			t.Errorf("attempts = %d, want 3 (1 initial + 2 retries)", got)
		}
	})
}

func TestClientDoesNotRetry404(t *testing.T) {
	var attempts atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		attempts.Add(1)
		w.WriteHeader(http.StatusNotFound)
		_, _ = w.Write([]byte("not found"))
	}))
	defer srv.Close()

	client := NewClient(
		WithBaseURL(srv.URL),
		WithRateLimit(0),
		WithMaxRetries(4),
		WithSleepFunc(func(_ context.Context, _ time.Duration) error {
			t.Error("unexpected sleep on non-retryable 404")
			return nil
		}),
	)

	_, err := client.Get(context.Background(), "/league/missing")
	if err == nil {
		t.Fatal("expected error on 404")
	}
	if got := attempts.Load(); got != 1 {
		t.Errorf("attempts = %d, want 1", got)
	}
}

type flakyRoundTripper struct {
	failCount int
	calls     int
	base      http.RoundTripper
}

func (f *flakyRoundTripper) RoundTrip(req *http.Request) (*http.Response, error) {
	f.calls++
	if f.calls <= f.failCount {
		return nil, errors.New("simulated transient connection reset")
	}
	return f.base.RoundTrip(req)
}

func TestClientRetriesTransientNetworkErrors(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"ok":true}`))
	}))
	defer srv.Close()

	rt := &flakyRoundTripper{failCount: 2, base: srv.Client().Transport}
	client := NewClient(
		WithBaseURL(srv.URL),
		WithHTTPClient(&http.Client{Transport: rt}),
		WithRateLimit(0),
		WithMaxRetries(3),
		WithBackoff(10*time.Millisecond, 100*time.Millisecond),
		WithSleepFunc(func(_ context.Context, _ time.Duration) error { return nil }),
	)

	raw, err := client.Get(context.Background(), "/state/nfl")
	if err != nil {
		t.Fatalf("Get failed: %v", err)
	}
	if string(raw) != `{"ok":true}` {
		t.Errorf("raw = %q, want {\"ok\":true}", string(raw))
	}
	if rt.calls != 3 {
		t.Errorf("transport calls = %d, want 3", rt.calls)
	}
}

func TestClientRateLimiting(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{}`))
	}))
	defer srv.Close()

	// 25 req/sec => 40ms spacing; 3 requests need >= ~80ms elapsed.
	client := NewClient(
		WithBaseURL(srv.URL),
		WithRateLimit(25),
	)

	start := time.Now()
	for i := 0; i < 3; i++ {
		if _, err := client.Get(context.Background(), "/state/nfl"); err != nil {
			t.Fatalf("request %d failed: %v", i, err)
		}
	}
	elapsed := time.Since(start)
	if elapsed < 65*time.Millisecond {
		t.Errorf("elapsed = %v, expected rate limiter to space 3 requests (~80ms)", elapsed)
	}
}

func TestUnmarshalDiscoveryHelpers(t *testing.T) {
	league, err := UnmarshalLeagueSummary([]byte(`{
		"league_id": "1389739526129213440",
		"previous_league_id": "1180000000000000000",
		"season": "2026",
		"status": "in_season",
		"settings": {"start_week": 1, "leg": 14}
	}`))
	if err != nil {
		t.Fatalf("UnmarshalLeagueSummary failed: %v", err)
	}
	if league.LeagueID != "1389739526129213440" ||
		league.PreviousLeagueID != "1180000000000000000" ||
		league.Season != "2026" ||
		league.Status != "in_season" ||
		league.Settings.StartWeek != 1 ||
		league.Settings.Leg != 14 {
		t.Fatalf("unexpected league summary: %+v", league)
	}

	// Null previous_league_id is handled cleanly as empty string.
	leagueNullPrev, err := UnmarshalLeagueSummary([]byte(`{
		"league_id": "598916196800196608",
		"previous_league_id": null,
		"season": "2020",
		"status": "complete",
		"settings": {"start_week": 1, "leg": 16}
	}`))
	if err != nil {
		t.Fatalf("UnmarshalLeagueSummary(null prev) failed: %v", err)
	}
	if leagueNullPrev.PreviousLeagueID != "" {
		t.Errorf("PreviousLeagueID = %q, want empty", leagueNullPrev.PreviousLeagueID)
	}

	if _, err := UnmarshalLeagueSummary([]byte(`null`)); err == nil {
		t.Error("expected error for null league payload")
	}

	drafts, err := UnmarshalDraftSummaries([]byte(`[{"draft_id":"d1","season":"2026"},{"draft_id":""}]`))
	if err != nil {
		t.Fatalf("UnmarshalDraftSummaries failed: %v", err)
	}
	if len(drafts) != 1 || drafts[0].DraftID != "d1" {
		t.Fatalf("drafts = %+v, want [d1]", drafts)
	}

	emptyDrafts, err := UnmarshalDraftSummaries([]byte(`null`))
	if err != nil {
		t.Fatalf("UnmarshalDraftSummaries(null) failed: %v", err)
	}
	if len(emptyDrafts) != 0 {
		t.Errorf("len(emptyDrafts) = %d, want 0", len(emptyDrafts))
	}
}
