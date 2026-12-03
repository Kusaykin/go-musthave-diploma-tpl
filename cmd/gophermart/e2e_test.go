package main

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/zap"
	"go.uber.org/zap/zaptest/observer"

	"github.com/Kusaykin/go-musthave-diploma-tpl/internal/repository"
)

const envTestDSN = "TEST_DATABASE_URI"

func withSearchPath(dsn, schema string) (string, error) {
	if !strings.Contains(dsn, "://") {
		return dsn + " search_path=" + schema, nil
	}

	u, err := url.Parse(dsn)
	if err != nil {
		return "", fmt.Errorf("parse connection string: invalid format")
	}

	q := u.Query()
	q.Set("search_path", schema)
	u.RawQuery = q.Encode()

	return u.String(), nil
}

func isolatedDSN(t *testing.T) string {
	t.Helper()

	dsn := os.Getenv(envTestDSN)
	if dsn == "" {
		t.Skipf("%s не задана: сквозной тест пропущен", envTestDSN)
	}

	suffix := make([]byte, 6)
	_, err := rand.Read(suffix)
	require.NoError(t, err)

	schema := "gophermart_e2e_" + hex.EncodeToString(suffix)

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	conn, err := pgx.Connect(ctx, dsn)
	require.NoError(t, err, "подключение к тестовой базе")

	_, err = conn.Exec(ctx, "CREATE SCHEMA "+schema)
	require.NoError(t, err)
	require.NoError(t, conn.Close(ctx))

	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()

		conn, err := pgx.Connect(ctx, dsn)
		if err != nil {
			t.Logf("схема %s не удалена: нет подключения", schema)
			return
		}

		defer conn.Close(ctx)

		if _, err := conn.Exec(ctx, "DROP SCHEMA "+schema+" CASCADE"); err != nil {
			t.Logf("схема %s не удалена", schema)
		}
	})

	isolated, err := withSearchPath(dsn, schema)
	require.NoError(t, err)

	return isolated
}

type fakeAccrual struct {
	requests atomic.Int64
	ready    atomic.Bool
}

func (f *fakeAccrual) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.requests.Add(1)

	number := strings.TrimPrefix(r.URL.Path, "/api/orders/")

	if !f.ready.Load() {
		w.WriteHeader(http.StatusNoContent)
		return
	}

	w.Header().Set("Content-Type", "application/json")

	switch number {
	case "12345678903":
		fmt.Fprintf(w, `{"order": %q, "status": "PROCESSED", "accrual": 729.98}`, number)
	case "9278923470":
		fmt.Fprintf(w, `{"order": %q, "status": "INVALID"}`, number)
	default:
		w.WriteHeader(http.StatusNoContent)
	}
}

type apiClient struct {
	t     *testing.T
	base  string
	token string
}

func (c *apiClient) fetch(method, path, contentType, body string) (int, []byte, error) {
	req, err := http.NewRequest(method, c.base+path, bytes.NewBufferString(body))
	if err != nil {
		return 0, nil, err
	}

	if contentType != "" {
		req.Header.Set("Content-Type", contentType)
	}

	if c.token != "" {
		req.Header.Set("Authorization", c.token)
	}

	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return 0, nil, err
	}

	defer resp.Body.Close()

	data, err := io.ReadAll(resp.Body)
	if err != nil {
		return 0, nil, err
	}

	if token := resp.Header.Get("Authorization"); token != "" {
		c.token = token
	}

	return resp.StatusCode, data, nil
}

func (c *apiClient) do(method, path, contentType, body string) (int, []byte) {
	c.t.Helper()

	code, data, err := c.fetch(method, path, contentType, body)
	require.NoError(c.t, err)

	return code, data
}

type orderView struct {
	Number  string   `json:"number"`
	Status  string   `json:"status"`
	Accrual *float64 `json:"accrual"`
}

func (c *apiClient) tryOrders() (map[string]orderView, error) {
	code, body, err := c.fetch(http.MethodGet, "/api/user/orders", "", "")
	if err != nil {
		return nil, err
	}

	if code != http.StatusOK {
		return nil, fmt.Errorf("GET /api/user/orders: код %d", code)
	}

	var list []orderView

	if err := json.Unmarshal(body, &list); err != nil {
		return nil, err
	}

	byNumber := make(map[string]orderView, len(list))
	for _, o := range list {
		byNumber[o.Number] = o
	}

	return byNumber, nil
}

func (c *apiClient) orders() map[string]orderView {
	c.t.Helper()

	byNumber, err := c.tryOrders()
	require.NoError(c.t, err)

	return byNumber
}

func TestServiceEndToEnd(t *testing.T) {
	dsn := isolatedDSN(t)

	accrualAPI := &fakeAccrual{}
	accrualSrv := httptest.NewServer(accrualAPI)
	t.Cleanup(accrualSrv.Close)

	cfg := testConfig()
	cfg.DatabaseURI = dsn
	cfg.AccrualAddress = accrualSrv.URL
	cfg.AccrualPollInterval = 50 * time.Millisecond
	cfg.AccrualWorkers = 2

	core, logs := observer.New(zap.InfoLevel)
	log := zap.New(core)

	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()

	store, err := repository.New(ctx, dsn)
	require.NoError(t, err)
	t.Cleanup(store.Close)

	router, err := newRouter(cfg, log, store)
	require.NoError(t, err)

	done := make(chan error, 1)

	go func() { done <- serve(ctx, cfg, log, router, newProcessor(cfg, log, store)) }()

	var addr string

	require.Eventually(t, func() bool {
		started := logs.FilterMessage("gophermart started").All()
		if len(started) == 0 {
			return false
		}

		addr, _ = started[0].ContextMap()["listen"].(string)

		return true
	}, 5*time.Second, 5*time.Millisecond)

	api := &apiClient{t: t, base: "http://" + addr}

	code, _ := api.do(http.MethodPost, "/api/user/register", "application/json", `{"login": "alice", "password": "qwerty"}`)
	require.Equal(t, http.StatusOK, code)
	require.NotEmpty(t, api.token)

	code, _ = api.do(http.MethodGet, "/api/user/orders", "", "")
	assert.Equal(t, http.StatusNoContent, code, "заказов ещё нет")

	code, _ = api.do(http.MethodGet, "/api/user/withdrawals", "", "")
	assert.Equal(t, http.StatusNoContent, code, "списаний ещё нет")

	code, _ = api.do(http.MethodPost, "/api/user/orders", "text/plain", "12345678903")
	require.Equal(t, http.StatusAccepted, code)

	code, _ = api.do(http.MethodPost, "/api/user/orders", "text/plain", "9278923470")
	require.Equal(t, http.StatusAccepted, code)

	code, _ = api.do(http.MethodPost, "/api/user/orders", "text/plain", "346436439")
	require.Equal(t, http.StatusAccepted, code)

	require.Eventually(t, func() bool { return accrualAPI.requests.Load() >= 3 }, 10*time.Second, 10*time.Millisecond,
		"обработчик не опрашивает accrual")

	for number, order := range api.orders() {
		assert.Equal(t, "NEW", order.Status, "пока accrual отвечает 204, заказ %s остаётся NEW", number)
		assert.Nil(t, order.Accrual)
	}

	accrualAPI.ready.Store(true)

	require.Eventually(t, func() bool {
		orders, err := api.tryOrders()
		if err != nil {
			return false
		}

		return orders["12345678903"].Status == "PROCESSED" && orders["9278923470"].Status == "INVALID"
	}, 10*time.Second, 20*time.Millisecond, "заказы не получили конечный статус")

	orders := api.orders()
	require.NotNil(t, orders["12345678903"].Accrual)
	assert.InDelta(t, 729.98, *orders["12345678903"].Accrual, 1e-9)
	assert.Nil(t, orders["9278923470"].Accrual, "у отклонённого заказа начисления нет")
	assert.Equal(t, "NEW", orders["346436439"].Status, "заказ, которого нет в accrual, остаётся NEW")

	code, body := api.do(http.MethodGet, "/api/user/balance", "", "")
	require.Equal(t, http.StatusOK, code)
	assert.JSONEq(t, `{"current": 729.98, "withdrawn": 0}`, string(body))

	code, _ = api.do(http.MethodPost, "/api/user/balance/withdraw", "application/json", `{"order": "2377225624", "sum": 700}`)
	require.Equal(t, http.StatusOK, code)

	code, body = api.do(http.MethodGet, "/api/user/balance", "", "")
	require.Equal(t, http.StatusOK, code)
	assert.JSONEq(t, `{"current": 29.98, "withdrawn": 700}`, string(body))

	code, _ = api.do(http.MethodPost, "/api/user/balance/withdraw", "application/json", `{"order": "2377225624", "sum": 1}`)
	assert.Equal(t, http.StatusUnprocessableEntity, code, "повтор номера списания")

	code, _ = api.do(http.MethodPost, "/api/user/balance/withdraw", "application/json", `{"order": "18", "sum": 29.99}`)
	assert.Equal(t, http.StatusPaymentRequired, code, "на копейку больше остатка")

	code, body = api.do(http.MethodGet, "/api/user/withdrawals", "", "")
	require.Equal(t, http.StatusOK, code)

	var history []struct {
		Order       string    `json:"order"`
		Sum         float64   `json:"sum"`
		ProcessedAt time.Time `json:"processed_at"`
	}

	require.NoError(t, json.Unmarshal(body, &history))
	require.Len(t, history, 1)
	assert.Equal(t, "2377225624", history[0].Order)
	assert.InDelta(t, 700, history[0].Sum, 1e-9)
	assert.WithinDuration(t, time.Now(), history[0].ProcessedAt, time.Minute)

	settled := accrualAPI.requests.Load()

	require.Eventually(t, func() bool { return accrualAPI.requests.Load() >= settled+3 }, 10*time.Second, 10*time.Millisecond)

	code, body = api.do(http.MethodGet, "/api/user/balance", "", "")
	require.Equal(t, http.StatusOK, code)
	assert.JSONEq(t, `{"current": 29.98, "withdrawn": 700}`, string(body), "повторный опрос не начисляет второй раз")

	other := &apiClient{t: t, base: api.base}

	code, _ = other.do(http.MethodPost, "/api/user/register", "application/json", `{"login": "bob", "password": "qwerty"}`)
	require.Equal(t, http.StatusOK, code)

	code, _ = other.do(http.MethodPost, "/api/user/orders", "text/plain", "12345678903")
	assert.Equal(t, http.StatusConflict, code, "номер загружен другим пользователем")

	code, _ = other.do(http.MethodGet, "/api/user/withdrawals", "", "")
	assert.Equal(t, http.StatusNoContent, code, "чужие списания не видны")

	code, body = other.do(http.MethodGet, "/api/user/balance", "", "")
	require.Equal(t, http.StatusOK, code)
	assert.JSONEq(t, `{"current": 0, "withdrawn": 0}`, string(body))

	cancel()

	select {
	case err := <-done:
		require.NoError(t, err)
	case <-time.After(10 * time.Second):
		t.Fatal("сервис не остановился")
	}
}

func TestWithSearchPath(t *testing.T) {
	got, err := withSearchPath("host=localhost dbname=test", "s1")
	require.NoError(t, err)
	assert.Equal(t, "host=localhost dbname=test search_path=s1", got)

	got, err = withSearchPath("postgres://localhost/test?sslmode=disable", "s1")
	require.NoError(t, err)

	u, err := url.Parse(got)
	require.NoError(t, err)
	assert.Equal(t, "s1", u.Query().Get("search_path"))
	assert.Equal(t, "disable", u.Query().Get("sslmode"))
	assert.Equal(t, "/test", u.Path)
}
