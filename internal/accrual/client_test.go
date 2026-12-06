package accrual

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/Kusaykin/go-musthave-diploma-tpl/internal/model"
)

const number = "12345678903"

func respond(status int, body string, headers ...string) http.HandlerFunc {
	return func(w http.ResponseWriter, _ *http.Request) {
		for i := 0; i+1 < len(headers); i += 2 {
			w.Header().Set(headers[i], headers[i+1])
		}

		w.WriteHeader(status)
		_, _ = w.Write([]byte(body))
	}
}

func newTestClient(t *testing.T, h http.Handler) *Client {
	t.Helper()

	srv := httptest.NewServer(h)
	t.Cleanup(srv.Close)

	c := NewClient(srv.URL, time.Second)
	c.backoff = time.Millisecond

	return c
}

func sequence(calls *atomic.Int32, codes ...int) http.HandlerFunc {
	return func(w http.ResponseWriter, _ *http.Request) {
		n := int(calls.Add(1))
		code := codes[min(n, len(codes))-1]

		if code == http.StatusOK {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(code)
			_, _ = w.Write([]byte(`{"order": "12345678903", "status": "PROCESSED", "accrual": 500}`))

			return
		}

		w.WriteHeader(code)
	}
}

func money(v model.Money) *model.Money {
	return &v
}

func TestStatusValid(t *testing.T) {
	for _, s := range []Status{StatusRegistered, StatusInvalid, StatusProcessing, StatusProcessed} {
		assert.True(t, s.Valid(), s)
	}

	for _, s := range []Status{"", "NEW", "processed", "DONE"} {
		assert.False(t, s.Valid(), s)
	}
}

func TestNewClient(t *testing.T) {
	assert.Equal(t, DefaultTimeout, NewClient("http://accrual", 0).http.Timeout)
	assert.Equal(t, DefaultTimeout, NewClient("http://accrual", -time.Second).http.Timeout)
	assert.Equal(t, 2*time.Second, NewClient("http://accrual", 2*time.Second).http.Timeout)
	assert.Equal(t, DefaultAttempts, NewClient("http://accrual", 0).attempts)
	assert.Equal(t, DefaultBackoff, NewClient("http://accrual", 0).backoff)
	assert.Equal(t, "http://accrual", NewClient("http://accrual/", time.Second).baseURL)
}

func TestOrderOK(t *testing.T) {
	tests := []struct {
		name string
		body string
		want Result
	}{
		{"REGISTERED", `{"order": "12345678903", "status": "REGISTERED"}`, Result{Status: StatusRegistered}},
		{"INVALID", `{"order": "12345678903", "status": "INVALID"}`, Result{Status: StatusInvalid}},
		{"PROCESSING", `{"order": "12345678903", "status": "PROCESSING"}`, Result{Status: StatusProcessing}},
		{
			"PROCESSED с целым начислением",
			`{"order": "12345678903", "status": "PROCESSED", "accrual": 500}`,
			Result{Status: StatusProcessed, Accrual: money(50000)},
		},
		{
			"PROCESSED с дробным начислением",
			`{"order": "12345678903", "status": "PROCESSED", "accrual": 729.98}`,
			Result{Status: StatusProcessed, Accrual: money(72998)},
		},
		{
			"PROCESSED с нулевым начислением",
			`{"order": "12345678903", "status": "PROCESSED", "accrual": 0}`,
			Result{Status: StatusProcessed, Accrual: money(0)},
		},
		{"PROCESSED без начисления", `{"order": "12345678903", "status": "PROCESSED"}`, Result{Status: StatusProcessed}},
		{"PROCESSED с null", `{"order": "12345678903", "status": "PROCESSED", "accrual": null}`, Result{Status: StatusProcessed}},
		{
			"начисление у незавершённого заказа отбрасывается",
			`{"order": "12345678903", "status": "PROCESSING", "accrual": 10}`,
			Result{Status: StatusProcessing},
		},
		{"без номера в ответе", `{"status": "REGISTERED"}`, Result{Status: StatusRegistered}},
		{"лишние поля", `{"order": "12345678903", "status": "INVALID", "extra": true}`, Result{Status: StatusInvalid}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c := newTestClient(t, respond(http.StatusOK, tt.body, "Content-Type", "application/json"))

			got, err := c.Order(t.Context(), number)

			require.NoError(t, err)
			assert.Equal(t, tt.want, got)
		})
	}
}

func TestOrderRequest(t *testing.T) {
	var (
		method, path, accept string
		calls                atomic.Int32
	)

	c := newTestClient(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)

		method, path, accept = r.Method, r.URL.EscapedPath(), r.Header.Get("Accept")

		w.WriteHeader(http.StatusNoContent)
	}))

	_, err := c.Order(t.Context(), "0012345678903")

	require.ErrorIs(t, err, ErrNotRegistered)
	assert.Equal(t, http.MethodGet, method)
	assert.Equal(t, "/api/orders/0012345678903", path, "номер попадает в путь без изменений")
	assert.Equal(t, "application/json", accept)
	assert.EqualValues(t, 1, calls.Load(), "клиент не повторяет запрос сам")
}

func TestOrderEscapesNumber(t *testing.T) {
	var path string

	c := newTestClient(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		path = r.URL.EscapedPath()

		w.WriteHeader(http.StatusNoContent)
	}))

	_, err := c.Order(t.Context(), "1/../2?x=1")

	require.ErrorIs(t, err, ErrNotRegistered)
	assert.Equal(t, "/api/orders/1%2F..%2F2%3Fx=1", path)
}

func TestOrderNotRegistered(t *testing.T) {
	c := newTestClient(t, respond(http.StatusNoContent, ""))

	got, err := c.Order(t.Context(), number)

	require.ErrorIs(t, err, ErrNotRegistered)
	assert.Equal(t, Result{}, got)
}

func TestOrderTooManyRequests(t *testing.T) {
	tests := []struct {
		name          string
		header        []string
		want          time.Duration
		wantDefaulted bool
	}{
		{"секунды", []string{"Retry-After", "3"}, 3 * time.Second, false},
		{"как у accrual", []string{"Retry-After", "60"}, time.Minute, false},
		{"пробелы", []string{"Retry-After", " 7 "}, 7 * time.Second, false},
		{"нет заголовка", nil, DefaultRetryAfter, true},
		{"мусор", []string{"Retry-After", "soon"}, DefaultRetryAfter, true},
		{"дробное число", []string{"Retry-After", "1.5"}, DefaultRetryAfter, true},
		{"дата", []string{"Retry-After", "Wed, 21 Oct 2015 07:28:00 GMT"}, DefaultRetryAfter, true},
		{"ноль", []string{"Retry-After", "0"}, DefaultRetryAfter, true},
		{"отрицательное", []string{"Retry-After", "-5"}, DefaultRetryAfter, true},
		{"верхняя граница", []string{"Retry-After", "300"}, MaxRetryAfter, false},
		{"больше границы", []string{"Retry-After", "301"}, MaxRetryAfter, false},
		{"огромное", []string{"Retry-After", "9223372036854775807"}, MaxRetryAfter, false},
		{"вне int64", []string{"Retry-After", "99999999999999999999"}, DefaultRetryAfter, true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c := newTestClient(t, respond(http.StatusTooManyRequests,
				"No more than 10 requests per minute allowed", tt.header...))

			got, err := c.Order(t.Context(), number)

			var tooMany *TooManyRequestsError

			require.ErrorAs(t, err, &tooMany)
			assert.Equal(t, tt.want, tooMany.RetryAfter)
			assert.Equal(t, tt.wantDefaulted, tooMany.Defaulted)

			if len(tt.header) == 2 {
				// net/http сам обрезает пробелы по краям значения заголовка.
				assert.Equal(t, strings.TrimSpace(tt.header[1]), tooMany.Header)
			} else {
				assert.Empty(t, tooMany.Header)
			}
			assert.Equal(t, Result{}, got)
			assert.Contains(t, err.Error(), tt.want.String())
		})
	}
}

func TestOrderTooManyRequestsTruncatesHeader(t *testing.T) {
	long := strings.Repeat("x", maxRetryAfterHeader+10)
	c := newTestClient(t, respond(http.StatusTooManyRequests, "", "Retry-After", long))

	_, err := c.Order(t.Context(), number)

	var tooMany *TooManyRequestsError

	require.ErrorAs(t, err, &tooMany)
	assert.True(t, tooMany.Defaulted)
	assert.Equal(t, long[:maxRetryAfterHeader], tooMany.Header)
}

func TestOrderUnexpectedStatus(t *testing.T) {
	for _, code := range []int{
		http.StatusInternalServerError, http.StatusBadGateway, http.StatusNotFound,
		http.StatusBadRequest, http.StatusAccepted,
	} {
		t.Run(http.StatusText(code), func(t *testing.T) {
			c := newTestClient(t, respond(code, `{"order": "12345678903", "status": "PROCESSED", "accrual": 500}`))

			got, err := c.Order(t.Context(), number)

			var statusErr *StatusError

			require.ErrorAs(t, err, &statusErr)
			assert.Equal(t, code, statusErr.Code)
			assert.Equal(t, Result{}, got)
			assert.NotErrorIs(t, err, ErrNotRegistered)
		})
	}
}

func TestOrderRetriesTransientStatus(t *testing.T) {
	for _, code := range []int{
		http.StatusInternalServerError, http.StatusBadGateway,
		http.StatusServiceUnavailable, http.StatusGatewayTimeout,
	} {
		t.Run(http.StatusText(code), func(t *testing.T) {
			var calls atomic.Int32

			c := newTestClient(t, sequence(&calls, code, code, http.StatusOK))

			got, err := c.Order(t.Context(), number)

			require.NoError(t, err)
			assert.Equal(t, Result{Status: StatusProcessed, Accrual: money(50000)}, got)
			assert.EqualValues(t, 3, calls.Load())
		})
	}
}

func TestOrderGivesUpAfterAttempts(t *testing.T) {
	var calls atomic.Int32

	c := newTestClient(t, sequence(&calls, http.StatusServiceUnavailable))

	_, err := c.Order(t.Context(), number)

	var statusErr *StatusError

	require.ErrorAs(t, err, &statusErr)
	assert.Equal(t, http.StatusServiceUnavailable, statusErr.Code)
	assert.EqualValues(t, DefaultAttempts, calls.Load())
}

func TestOrderDoesNotRetryPermanentResponses(t *testing.T) {
	for _, code := range []int{
		http.StatusNoContent, http.StatusTooManyRequests, http.StatusNotFound,
		http.StatusBadRequest, http.StatusNotImplemented,
	} {
		t.Run(http.StatusText(code), func(t *testing.T) {
			var calls atomic.Int32

			c := newTestClient(t, sequence(&calls, code, http.StatusOK))

			_, err := c.Order(t.Context(), number)

			require.Error(t, err)
			assert.EqualValues(t, 1, calls.Load())
		})
	}
}

func TestOrderDoesNotRetryBadBody(t *testing.T) {
	var calls atomic.Int32

	c := newTestClient(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		respond(http.StatusOK, `<html>`)(w, r)
	}))

	_, err := c.Order(t.Context(), number)

	require.ErrorIs(t, err, ErrBadResponse)
	assert.EqualValues(t, 1, calls.Load())
}

func TestOrderBackoffInterruptedByContext(t *testing.T) {
	var calls atomic.Int32

	ctx, cancel := context.WithTimeout(t.Context(), 200*time.Millisecond)
	defer cancel()

	c := newTestClient(t, sequence(&calls, http.StatusServiceUnavailable))
	c.backoff = time.Hour

	start := time.Now()
	_, err := c.Order(ctx, number)

	var statusErr *StatusError

	require.ErrorAs(t, err, &statusErr)
	assert.EqualValues(t, 1, calls.Load())
	assert.Less(t, time.Since(start), 5*time.Second)
}

func TestJitter(t *testing.T) {
	for _, d := range []time.Duration{2, time.Millisecond, DefaultBackoff, time.Hour} {
		for range 1000 {
			got := jitter(d)

			assert.GreaterOrEqual(t, got, d/2)
			assert.Less(t, got, d)
		}
	}

	assert.Equal(t, time.Duration(0), jitter(0))
	assert.Equal(t, time.Duration(1), jitter(1))
}

func TestOrderBadResponse(t *testing.T) {
	tests := []struct {
		name    string
		body    string
		wantErr error
	}{
		{name: "пустое тело", body: ``},
		{name: "не JSON", body: `<html>`},
		{name: "обрезанный JSON", body: `{"order": "12345678903", "status": "PROC`},
		{name: "массив", body: `[]`},
		{name: "неизвестный статус", body: `{"order": "12345678903", "status": "DONE"}`},
		{name: "статус в другом регистре", body: `{"order": "12345678903", "status": "processed"}`},
		{name: "нет статуса", body: `{"order": "12345678903"}`},
		{name: "статус не строка", body: `{"order": "12345678903", "status": 1}`},
		{name: "чужой номер", body: `{"order": "9278923470", "status": "PROCESSED", "accrual": 500}`},
		{name: "начисление строкой", body: `{"order": "12345678903", "status": "PROCESSED", "accrual": "500"}`},
		{
			name:    "отрицательное начисление",
			body:    `{"order": "12345678903", "status": "PROCESSED", "accrual": -1}`,
			wantErr: model.ErrMoneyNegative,
		},
		{
			name:    "начисление больше предела",
			body:    `{"order": "12345678903", "status": "PROCESSED", "accrual": 10000000000000}`,
			wantErr: model.ErrMoneyTooLarge,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c := newTestClient(t, respond(http.StatusOK, tt.body))

			got, err := c.Order(t.Context(), number)

			require.ErrorIs(t, err, ErrBadResponse)
			assert.Equal(t, Result{}, got)

			if tt.wantErr != nil {
				assert.ErrorIs(t, err, tt.wantErr)
			}
		})
	}
}

func TestOrderLimitsResponseSize(t *testing.T) {
	huge := `{"order": "12345678903", "status": "INVALID", "pad": "` + strings.Repeat("a", maxResponseSize) + `"}`
	c := newTestClient(t, respond(http.StatusOK, huge))

	_, err := c.Order(t.Context(), number)

	require.ErrorIs(t, err, ErrBadResponse)
}

func TestOrderContextCancelled(t *testing.T) {
	c := newTestClient(t, respond(http.StatusNoContent, ""))

	ctx, cancel := context.WithCancel(t.Context())
	cancel()

	_, err := c.Order(ctx, number)

	require.ErrorIs(t, err, context.Canceled)
	assert.NotErrorIs(t, err, ErrNotRegistered)
}

func TestOrderTimeout(t *testing.T) {
	release := make(chan struct{})

	srv := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		<-release
	}))

	defer srv.Close()
	defer close(release)

	c := NewClient(srv.URL, 50*time.Millisecond)

	start := time.Now()
	_, err := c.Order(t.Context(), number)

	require.Error(t, err)
	assert.Less(t, time.Since(start), 5*time.Second)

	var netErr interface{ Timeout() bool }

	require.True(t, errors.As(err, &netErr))
	assert.True(t, netErr.Timeout())
}

func TestOrderServerUnavailable(t *testing.T) {
	srv := httptest.NewServer(http.NotFoundHandler())
	c := NewClient(srv.URL, time.Second)
	c.backoff = time.Millisecond
	srv.Close()

	_, err := c.Order(t.Context(), number)

	require.Error(t, err)

	var statusErr *StatusError

	assert.False(t, errors.As(err, &statusErr))
	assert.NotErrorIs(t, err, ErrBadResponse)
}

func TestOrderBadBaseURL(t *testing.T) {
	_, err := NewClient("http://bad host", time.Second).Order(t.Context(), number)

	require.Error(t, err)
	assert.ErrorContains(t, err, "build request")
}
