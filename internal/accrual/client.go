package accrual

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math/rand/v2"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/Kusaykin/go-musthave-diploma-tpl/internal/model"
)

const (
	DefaultTimeout = 5 * time.Second

	DefaultRetryAfter = 60 * time.Second
	MaxRetryAfter     = 5 * time.Minute

	DefaultAttempts = 3
	DefaultBackoff  = 100 * time.Millisecond

	maxResponseSize = 1 << 20

	maxRetryAfterHeader = 64
)

type Status string

const (
	StatusRegistered Status = "REGISTERED"
	StatusInvalid    Status = "INVALID"
	StatusProcessing Status = "PROCESSING"
	StatusProcessed  Status = "PROCESSED"
)

func (s Status) Valid() bool {
	switch s {
	case StatusRegistered, StatusInvalid, StatusProcessing, StatusProcessed:
		return true
	default:
		return false
	}
}

var (
	ErrNotRegistered = errors.New("accrual: order is not registered")
	ErrBadResponse   = errors.New("accrual: unexpected response")
)

type TooManyRequestsError struct {
	RetryAfter time.Duration
	Defaulted  bool
	Header     string
}

func (e *TooManyRequestsError) Error() string {
	return fmt.Sprintf("accrual: too many requests, retry after %s", e.RetryAfter)
}

type StatusError struct {
	Code int
}

func (e *StatusError) Error() string {
	return fmt.Sprintf("accrual: unexpected status %d", e.Code)
}

type Result struct {
	Status  Status
	Accrual *model.Money
}

type Client struct {
	baseURL  string
	http     *http.Client
	attempts int
	backoff  time.Duration
}

func NewClient(baseURL string, timeout time.Duration) *Client {
	if timeout <= 0 {
		timeout = DefaultTimeout
	}

	return &Client{
		baseURL:  strings.TrimRight(baseURL, "/"),
		http:     &http.Client{Timeout: timeout},
		attempts: DefaultAttempts,
		backoff:  DefaultBackoff,
	}
}

func (c *Client) Order(ctx context.Context, number string) (Result, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet,
		c.baseURL+"/api/orders/"+url.PathEscape(number), nil)
	if err != nil {
		return Result{}, fmt.Errorf("accrual: build request: %w", err)
	}

	req.Header.Set("Accept", "application/json")

	delay := c.backoff

	for attempt := 1; ; attempt++ {
		result, err := c.do(req, number)
		if err == nil || attempt >= c.attempts || !retryable(ctx, err) {
			return result, err
		}

		if sleepErr := sleep(ctx, jitter(delay)); sleepErr != nil {
			return Result{}, sleepErr
		}

		delay *= 2
	}
}

func (c *Client) do(req *http.Request, number string) (Result, error) {
	resp, err := c.http.Do(req)
	if err != nil {
		return Result{}, fmt.Errorf("accrual: request: %w", err)
	}

	defer func() {
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, maxResponseSize))
		_ = resp.Body.Close()
	}()

	switch resp.StatusCode {
	case http.StatusOK:
		return decodeResult(resp.Body, number)
	case http.StatusNoContent:
		return Result{}, ErrNotRegistered
	case http.StatusTooManyRequests:
		header := resp.Header.Get("Retry-After")
		pause, defaulted := retryAfter(header)

		return Result{}, &TooManyRequestsError{RetryAfter: pause, Defaulted: defaulted, Header: truncate(header)}
	default:
		return Result{}, &StatusError{Code: resp.StatusCode}
	}
}

func retryable(ctx context.Context, err error) bool {
	if ctx.Err() != nil {
		return false
	}

	var statusErr *StatusError
	if errors.As(err, &statusErr) {
		switch statusErr.Code {
		case http.StatusInternalServerError, http.StatusBadGateway,
			http.StatusServiceUnavailable, http.StatusGatewayTimeout:
			return true
		default:
			return false
		}
	}

	var urlErr *url.Error

	return errors.As(err, &urlErr)
}

func jitter(d time.Duration) time.Duration {
	half := d / 2
	if half <= 0 {
		return d
	}

	return half + rand.N(d-half)
}

func sleep(ctx context.Context, d time.Duration) error {
	t := time.NewTimer(d)
	defer t.Stop()

	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-t.C:
		return nil
	}
}

func decodeResult(body io.Reader, number string) (Result, error) {
	var payload struct {
		Order   string       `json:"order"`
		Status  Status       `json:"status"`
		Accrual *model.Money `json:"accrual"`
	}

	if err := json.NewDecoder(io.LimitReader(body, maxResponseSize)).Decode(&payload); err != nil {
		return Result{}, fmt.Errorf("%w: decode body: %w", ErrBadResponse, err)
	}

	if !payload.Status.Valid() {
		return Result{}, fmt.Errorf("%w: unknown status %q", ErrBadResponse, payload.Status)
	}

	if payload.Order != "" && payload.Order != number {
		return Result{}, fmt.Errorf("%w: response is for another order", ErrBadResponse)
	}

	result := Result{Status: payload.Status}

	if payload.Status == StatusProcessed {
		result.Accrual = payload.Accrual
	}

	return result, nil
}

func retryAfter(header string) (time.Duration, bool) {
	seconds, err := strconv.ParseInt(strings.TrimSpace(header), 10, 64)
	if err != nil || seconds <= 0 {
		return DefaultRetryAfter, true
	}

	if seconds > int64(MaxRetryAfter/time.Second) {
		return MaxRetryAfter, false
	}

	return time.Duration(seconds) * time.Second, false
}

func truncate(s string) string {
	if len(s) <= maxRetryAfterHeader {
		return s
	}

	return strings.ToValidUTF8(s[:maxRetryAfterHeader], "")
}
