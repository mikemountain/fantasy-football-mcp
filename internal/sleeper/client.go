package sleeper

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	DefaultBaseURL         = "https://api.sleeper.app/v1"
	DefaultRateLimitPerSec = 8.0
	DefaultMaxRetries      = 4
	DefaultInitialBackoff  = 300 * time.Millisecond
	DefaultMaxBackoff      = 10 * time.Second
	DefaultHTTPTimeout     = 90 * time.Second
	DefaultUserAgent       = "ffmcp/1.0"
)

// HTTPStatusError is returned when the Sleeper API responds with a non-2xx HTTP status.
type HTTPStatusError struct {
	Endpoint   string
	StatusCode int
	Body       string
}

func (e *HTTPStatusError) Error() string {
	if e.Body != "" {
		return fmt.Sprintf("sleeper API %s returned HTTP %d: %s", e.Endpoint, e.StatusCode, e.Body)
	}
	return fmt.Sprintf("sleeper API %s returned HTTP %d", e.Endpoint, e.StatusCode)
}

// NFLState holds lightweight discovery fields from GET /state/nfl.
type NFLState struct {
	Season      string `json:"season"`
	SeasonType  string `json:"season_type"`
	Week        int    `json:"week"`
	Leg         int    `json:"leg"`
	DisplayWeek int    `json:"display_week"`
}

// LeagueSettings holds lightweight discovery settings from GET /league/{id}.
type LeagueSettings struct {
	StartWeek int `json:"start_week"`
	Leg       int `json:"leg"`
}

// LeagueSummary holds lightweight discovery fields from GET /league/{id}.
type LeagueSummary struct {
	LeagueID         string         `json:"league_id"`
	PreviousLeagueID string         `json:"previous_league_id"`
	Season           string         `json:"season"`
	Status           string         `json:"status"`
	Name             string         `json:"name"`
	Settings         LeagueSettings `json:"settings"`
}

// DraftSummary holds lightweight discovery fields from GET /league/{id}/drafts.
type DraftSummary struct {
	DraftID  string `json:"draft_id"`
	LeagueID string `json:"league_id"`
	Season   string `json:"season"`
	Status   string `json:"status"`
}

// Client is a rate-limited, retrying HTTP client for the Sleeper API.
type Client struct {
	baseURL        string
	httpClient     *http.Client
	maxRetries     int
	initialBackoff time.Duration
	maxBackoff     time.Duration
	userAgent      string
	sleepFunc      func(ctx context.Context, d time.Duration) error
	limiter        *intervalLimiter
}

// ClientOption configures a Sleeper Client.
type ClientOption func(*Client)

// WithBaseURL overrides the Sleeper API base URL (useful for httptest servers).
func WithBaseURL(baseURL string) ClientOption {
	return func(c *Client) {
		if trimmed := strings.TrimRight(strings.TrimSpace(baseURL), "/"); trimmed != "" {
			c.baseURL = trimmed
		}
	}
}

// WithHTTPClient overrides the underlying *http.Client.
func WithHTTPClient(httpClient *http.Client) ClientOption {
	return func(c *Client) {
		if httpClient != nil {
			c.httpClient = httpClient
		}
	}
}

// WithRateLimit sets the maximum requests per second. Values <= 0 disable rate limiting.
func WithRateLimit(reqPerSec float64) ClientOption {
	return func(c *Client) {
		if reqPerSec <= 0 {
			c.limiter = nil
			return
		}
		interval := time.Duration(float64(time.Second) / reqPerSec)
		c.limiter = newIntervalLimiter(interval)
	}
}

// WithMaxRetries sets the maximum number of retry attempts after an initial failure.
func WithMaxRetries(n int) ClientOption {
	return func(c *Client) {
		if n >= 0 {
			c.maxRetries = n
		}
	}
}

// WithBackoff configures the initial and maximum exponential backoff durations.
func WithBackoff(initial, max time.Duration) ClientOption {
	return func(c *Client) {
		if initial >= 0 {
			c.initialBackoff = initial
		}
		if max >= 0 {
			c.maxBackoff = max
		}
	}
}

// WithUserAgent sets the User-Agent header sent on Sleeper API requests.
func WithUserAgent(ua string) ClientOption {
	return func(c *Client) {
		if strings.TrimSpace(ua) != "" {
			c.userAgent = ua
		}
	}
}

// WithSleepFunc overrides the sleep implementation used for backoff waits (useful in unit tests).
func WithSleepFunc(fn func(ctx context.Context, d time.Duration) error) ClientOption {
	return func(c *Client) {
		if fn != nil {
			c.sleepFunc = fn
		}
	}
}

// NewClient creates a configured Sleeper API client with polite rate limiting and retries.
func NewClient(opts ...ClientOption) *Client {
	c := &Client{
		baseURL: DefaultBaseURL,
		httpClient: &http.Client{
			Timeout: DefaultHTTPTimeout,
		},
		maxRetries:     DefaultMaxRetries,
		initialBackoff: DefaultInitialBackoff,
		maxBackoff:     DefaultMaxBackoff,
		userAgent:      DefaultUserAgent,
		sleepFunc:      sleepWithContext,
		limiter:        newIntervalLimiter(time.Duration(float64(time.Second) / DefaultRateLimitPerSec)),
	}
	for _, opt := range opts {
		if opt != nil {
			opt(c)
		}
	}
	return c
}

// Get fetches a Sleeper API endpoint (e.g. "/league/123") and returns the raw JSON bytes.
// It applies polite rate limiting and retries with exponential backoff on HTTP 429,
// HTTP 5xx, and transient network errors.
func (c *Client) Get(ctx context.Context, endpoint string) ([]byte, error) {
	ep := normalizeEndpoint(endpoint)
	url := c.baseURL + ep

	var lastErr error
	for attempt := 0; attempt <= c.maxRetries; attempt++ {
		if err := ctx.Err(); err != nil {
			return nil, err
		}

		if c.limiter != nil {
			if err := c.limiter.Wait(ctx); err != nil {
				return nil, err
			}
		}

		req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
		if err != nil {
			return nil, fmt.Errorf("create request for %s: %w", ep, err)
		}
		req.Header.Set("Accept", "application/json")
		if c.userAgent != "" {
			req.Header.Set("User-Agent", c.userAgent)
		}

		resp, err := c.httpClient.Do(req)
		if err != nil {
			if ctx.Err() != nil {
				return nil, ctx.Err()
			}
			lastErr = fmt.Errorf("sleeper GET %s: %w", ep, err)
			if attempt < c.maxRetries {
				if sleepErr := c.sleepFunc(ctx, c.backoffDuration(attempt, "")); sleepErr != nil {
					return nil, sleepErr
				}
				continue
			}
			return nil, lastErr
		}

		body, readErr := io.ReadAll(resp.Body)
		_ = resp.Body.Close()

		if readErr != nil {
			if ctx.Err() != nil {
				return nil, ctx.Err()
			}
			lastErr = fmt.Errorf("read response body for %s: %w", ep, readErr)
			if attempt < c.maxRetries {
				if sleepErr := c.sleepFunc(ctx, c.backoffDuration(attempt, "")); sleepErr != nil {
					return nil, sleepErr
				}
				continue
			}
			return nil, lastErr
		}

		if resp.StatusCode >= 200 && resp.StatusCode < 300 {
			return body, nil
		}

		snippet := strings.TrimSpace(string(body))
		if len(snippet) > 256 {
			snippet = snippet[:256] + "..."
		}
		statusErr := &HTTPStatusError{
			Endpoint:   ep,
			StatusCode: resp.StatusCode,
			Body:       snippet,
		}

		if isRetryableStatus(resp.StatusCode) && attempt < c.maxRetries {
			lastErr = statusErr
			wait := c.backoffDuration(attempt, resp.Header.Get("Retry-After"))
			if sleepErr := c.sleepFunc(ctx, wait); sleepErr != nil {
				return nil, sleepErr
			}
			continue
		}

		return nil, statusErr
	}

	return nil, lastErr
}

// GetNFLState fetches GET /state/nfl and returns both raw JSON bytes and parsed NFLState.
func (c *Client) GetNFLState(ctx context.Context) ([]byte, *NFLState, error) {
	raw, err := c.Get(ctx, "/state/nfl")
	if err != nil {
		return nil, nil, err
	}
	state, err := UnmarshalNFLState(raw)
	if err != nil {
		return raw, nil, err
	}
	return raw, state, nil
}

// GetLeague fetches GET /league/{id} and returns both raw JSON bytes and parsed LeagueSummary.
func (c *Client) GetLeague(ctx context.Context, leagueID string) ([]byte, *LeagueSummary, error) {
	ep := fmt.Sprintf("/league/%s", leagueID)
	raw, err := c.Get(ctx, ep)
	if err != nil {
		return nil, nil, err
	}
	summary, err := UnmarshalLeagueSummary(raw)
	if err != nil {
		return raw, nil, fmt.Errorf("parse %s: %w", ep, err)
	}
	return raw, summary, nil
}

// GetLeagueDrafts fetches GET /league/{id}/drafts and returns raw JSON bytes and parsed DraftSummary slice.
func (c *Client) GetLeagueDrafts(ctx context.Context, leagueID string) ([]byte, []DraftSummary, error) {
	ep := fmt.Sprintf("/league/%s/drafts", leagueID)
	raw, err := c.Get(ctx, ep)
	if err != nil {
		return nil, nil, err
	}
	drafts, err := UnmarshalDraftSummaries(raw)
	if err != nil {
		return raw, nil, fmt.Errorf("parse %s: %w", ep, err)
	}
	return raw, drafts, nil
}

// UnmarshalNFLState extracts lightweight discovery fields from a /state/nfl payload.
func UnmarshalNFLState(raw []byte) (*NFLState, error) {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		return nil, errors.New("nfl state payload is empty or null")
	}
	var state NFLState
	if err := json.Unmarshal(trimmed, &state); err != nil {
		return nil, fmt.Errorf("unmarshal nfl state: %w", err)
	}
	state.Season = strings.TrimSpace(state.Season)
	state.SeasonType = strings.TrimSpace(state.SeasonType)
	return &state, nil
}

// UnmarshalLeagueSummary extracts lightweight discovery fields from a /league/{id} payload.
func UnmarshalLeagueSummary(raw []byte) (*LeagueSummary, error) {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		return nil, errors.New("league payload is empty or null")
	}
	var summary LeagueSummary
	if err := json.Unmarshal(trimmed, &summary); err != nil {
		return nil, fmt.Errorf("unmarshal league summary: %w", err)
	}
	summary.LeagueID = strings.TrimSpace(summary.LeagueID)
	summary.PreviousLeagueID = strings.TrimSpace(summary.PreviousLeagueID)
	summary.Season = strings.TrimSpace(summary.Season)
	summary.Status = strings.TrimSpace(summary.Status)
	if summary.LeagueID == "" {
		return nil, errors.New("league payload missing league_id")
	}
	return &summary, nil
}

// UnmarshalDraftSummaries extracts lightweight draft discovery fields from a /league/{id}/drafts payload.
// Null or empty JSON arrays return an empty slice without error.
func UnmarshalDraftSummaries(raw []byte) ([]DraftSummary, error) {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		return []DraftSummary{}, nil
	}
	var drafts []DraftSummary
	if err := json.Unmarshal(trimmed, &drafts); err != nil {
		return nil, fmt.Errorf("unmarshal draft summaries: %w", err)
	}
	out := make([]DraftSummary, 0, len(drafts))
	for _, d := range drafts {
		d.DraftID = strings.TrimSpace(d.DraftID)
		d.LeagueID = strings.TrimSpace(d.LeagueID)
		d.Season = strings.TrimSpace(d.Season)
		d.Status = strings.TrimSpace(d.Status)
		if d.DraftID != "" {
			out = append(out, d)
		}
	}
	return out, nil
}

func normalizeEndpoint(endpoint string) string {
	ep := strings.TrimSpace(endpoint)
	if ep == "" {
		return "/"
	}
	if !strings.HasPrefix(ep, "/") {
		return "/" + ep
	}
	return ep
}

func isRetryableStatus(statusCode int) bool {
	return statusCode == http.StatusTooManyRequests || (statusCode >= 500 && statusCode <= 599)
}

func (c *Client) backoffDuration(attempt int, retryAfterHeader string) time.Duration {
	if retryAfterHeader != "" {
		if d, ok := parseRetryAfter(retryAfterHeader); ok {
			if c.maxBackoff > 0 && d > c.maxBackoff {
				return c.maxBackoff
			}
			if d > 0 {
				return d
			}
		}
	}

	if c.initialBackoff <= 0 {
		return 0
	}
	mult := math.Pow(2, float64(attempt))
	d := time.Duration(float64(c.initialBackoff) * mult)
	if c.maxBackoff > 0 && d > c.maxBackoff {
		d = c.maxBackoff
	}
	return d
}

func parseRetryAfter(val string) (time.Duration, bool) {
	val = strings.TrimSpace(val)
	if val == "" {
		return 0, false
	}
	if secs, err := strconv.Atoi(val); err == nil {
		if secs < 0 {
			return 0, false
		}
		return time.Duration(secs) * time.Second, true
	}
	if t, err := http.ParseTime(val); err == nil {
		d := time.Until(t)
		if d < 0 {
			return 0, true
		}
		return d, true
	}
	return 0, false
}

func sleepWithContext(ctx context.Context, d time.Duration) error {
	if d <= 0 {
		return ctx.Err()
	}
	timer := time.NewTimer(d)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}

// intervalLimiter enforces a minimum spacing between consecutive requests.
type intervalLimiter struct {
	mu       sync.Mutex
	interval time.Duration
	nextAt   time.Time
}

func newIntervalLimiter(interval time.Duration) *intervalLimiter {
	return &intervalLimiter{interval: interval}
}

func (l *intervalLimiter) Wait(ctx context.Context) error {
	if l == nil || l.interval <= 0 {
		return ctx.Err()
	}

	l.mu.Lock()
	now := time.Now()
	var wait time.Duration
	if now.Before(l.nextAt) {
		wait = l.nextAt.Sub(now)
		l.nextAt = l.nextAt.Add(l.interval)
	} else {
		l.nextAt = now.Add(l.interval)
	}
	l.mu.Unlock()

	if wait <= 0 {
		return ctx.Err()
	}
	return sleepWithContext(ctx, wait)
}
