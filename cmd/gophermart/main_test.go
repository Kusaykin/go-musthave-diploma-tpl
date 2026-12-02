package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/cookiejar"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/zap"
	"go.uber.org/zap/zaptest/observer"

	"github.com/Kusaykin/go-musthave-diploma-tpl/internal/config"
)

const unreachableDSN = "host=127.0.0.1 port=1 dbname=gophermart sslmode=disable connect_timeout=1"

func testConfig() config.Config {
	cfg := config.Default()
	cfg.RunAddress = "127.0.0.1:0"
	cfg.DatabaseURI = "DATABASE-URI-MARKER"
	cfg.AccrualAddress = "http://accrual-host:8081"
	cfg.AuthSecret = "SIGNING-MARKER"

	return cfg
}

type running struct {
	addr   string
	store  *memoryStore
	logs   *observer.ObservedLogs
	cancel context.CancelFunc
	done   chan error
}

func startServe(t *testing.T) *running {
	t.Helper()

	return startServeWith(t, testConfig())
}

func startServeWith(t *testing.T, cfg config.Config) *running {
	t.Helper()

	core, logs := observer.New(zap.InfoLevel)
	log := zap.New(core)
	ctx, cancel := context.WithCancel(t.Context())

	r := &running{store: &memoryStore{}, logs: logs, cancel: cancel, done: make(chan error, 1)}
	t.Cleanup(cancel)

	router, err := newRouter(cfg, log, r.store)
	require.NoError(t, err)

	go func() { r.done <- serve(ctx, cfg, log, router, nil) }()

	require.Eventually(t, func() bool {
		started := logs.FilterMessage("gophermart started").All()
		if len(started) == 0 {
			return false
		}

		r.addr, _ = started[0].ContextMap()["listen"].(string)

		return true
	}, 5*time.Second, 5*time.Millisecond)

	return r
}

func (r *running) stop(t *testing.T) error {
	t.Helper()

	r.cancel()

	select {
	case err := <-r.done:
		return err
	case <-time.After(10 * time.Second):
		t.Fatal("serve не завершился после отмены контекста")
		return nil
	}
}

func TestServeHandlesRequestsAndStops(t *testing.T) {
	r := startServe(t)

	resp, err := http.Get("http://" + r.addr + "/api/user/balance")
	require.NoError(t, err)
	require.NoError(t, resp.Body.Close())
	assert.Equal(t, http.StatusUnauthorized, resp.StatusCode)

	require.NoError(t, r.stop(t))

	assert.Len(t, r.logs.FilterMessage("request").All(), 1)
	assert.Len(t, r.logs.FilterMessage("gophermart shutting down").All(), 1)

	_, err = net.DialTimeout("tcp", r.addr, time.Second)
	assert.Error(t, err, "после остановки порт должен быть закрыт")
}

func TestServeLogsConfigWithoutSecrets(t *testing.T) {
	r := startServe(t)
	require.NoError(t, r.stop(t))

	started := r.logs.FilterMessage("gophermart started").All()[0].ContextMap()
	assert.Equal(t, "127.0.0.1:0", started["run_address"])
	assert.Equal(t, true, started["accrual_configured"])
	assert.Equal(t, "http://accrual-host:8081", started["accrual_address"])
	assert.Equal(t, true, started["auth_secret_configured"])
	assert.Empty(t, r.logs.FilterMessageSnippet("AUTH_SECRET is not set").All())

	for _, e := range r.logs.All() {
		for name, v := range e.ContextMap() {
			if s, ok := v.(string); ok {
				assert.NotContains(t, s, "MARKER", "поле %s не должно содержать секрет", name)
			}
		}
	}
}

func TestServeFailsWhenAddressIsBusy(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)

	defer ln.Close()

	cfg := testConfig()
	cfg.RunAddress = ln.Addr().String()

	assert.ErrorContains(t, serve(t.Context(), cfg, zap.NewNop(), http.NotFoundHandler(), nil), "listen")
}

func TestShutdownWaitsForActiveRequest(t *testing.T) {
	started := make(chan struct{})
	release := make(chan struct{})

	srv := newServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		close(started)
		<-release
		w.WriteHeader(http.StatusOK)
	}))

	ln, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)

	go func() { _ = srv.Serve(ln) }()

	status := make(chan int, 1)

	go func() {
		resp, err := http.Get("http://" + ln.Addr().String())
		if err != nil {
			status <- 0
			return
		}

		_ = resp.Body.Close()
		status <- resp.StatusCode
	}()

	<-started

	stopped := make(chan error, 1)

	go func() { stopped <- shutdown(srv, 5*time.Second, zap.NewNop()) }()

	select {
	case <-stopped:
		t.Fatal("shutdown завершился, не дождавшись активного запроса")
	case <-time.After(100 * time.Millisecond):
	}

	close(release)

	require.NoError(t, <-stopped)
	assert.Equal(t, http.StatusOK, <-status)
}

func TestShutdownTimeoutClosesConnections(t *testing.T) {
	started := make(chan struct{})
	release := make(chan struct{})

	defer close(release)

	srv := newServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		close(started)
		<-release
	}))

	ln, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)

	go func() { _ = srv.Serve(ln) }()

	go func() {
		resp, err := http.Get("http://" + ln.Addr().String())
		if err == nil {
			_ = resp.Body.Close()
		}
	}()

	<-started

	core, logs := observer.New(zap.WarnLevel)

	err = shutdown(srv, 50*time.Millisecond, zap.New(core))

	require.ErrorIs(t, err, context.DeadlineExceeded)
	assert.Equal(t, 1, logs.Len())
}

func TestStartupFieldsNotConfigured(t *testing.T) {
	core, logs := observer.New(zap.InfoLevel)

	zap.New(core).Info("test", startupFields(config.Default())...)

	fields := logs.All()[0].ContextMap()
	assert.Equal(t, false, fields["accrual_configured"])
	assert.Equal(t, "", fields["accrual_address"])
	assert.Equal(t, false, fields["auth_secret_configured"])
	assert.Equal(t, time.Second, fields["accrual_poll_interval"])
	assert.EqualValues(t, 4, fields["accrual_workers"])
}

type fakeRunner struct {
	started chan struct{}
	stopped chan struct{}
	err     error
}

func newFakeRunner() *fakeRunner {
	return &fakeRunner{started: make(chan struct{}), stopped: make(chan struct{})}
}

func (f *fakeRunner) Run(ctx context.Context) error {
	close(f.started)

	if f.err != nil {
		return f.err
	}

	<-ctx.Done()
	close(f.stopped)

	return nil
}

func freeConfig() config.Config {
	cfg := testConfig()
	cfg.RunAddress = "127.0.0.1:0"

	return cfg
}

func TestServeStopsBackgroundAfterHTTP(t *testing.T) {
	core, logs := observer.New(zap.InfoLevel)
	bg := newFakeRunner()

	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan error, 1)

	go func() { done <- serve(ctx, freeConfig(), zap.New(core), http.NotFoundHandler(), bg) }()

	<-bg.started

	select {
	case <-bg.stopped:
		t.Fatal("фоновый обработчик остановлен до завершения сервиса")
	case <-time.After(30 * time.Millisecond):
	}

	cancel()

	select {
	case err := <-done:
		require.NoError(t, err)
	case <-time.After(10 * time.Second):
		t.Fatal("serve не завершился")
	}

	select {
	case <-bg.stopped:
	default:
		t.Fatal("serve завершился, не остановив фоновый обработчик")
	}

	assert.Len(t, logs.FilterMessage("gophermart shutting down").All(), 1)
}

func TestServeStopsWhenBackgroundFails(t *testing.T) {
	bg := newFakeRunner()
	bg.err = errors.New("boom")

	done := make(chan error, 1)

	go func() { done <- serve(t.Context(), freeConfig(), zap.NewNop(), http.NotFoundHandler(), bg) }()

	select {
	case err := <-done:
		require.ErrorIs(t, err, bg.err)
		assert.ErrorContains(t, err, "accrual processor")
	case <-time.After(10 * time.Second):
		t.Fatal("serve не завершился после ошибки фонового обработчика")
	}
}

func TestNewProcessor(t *testing.T) {
	core, logs := observer.New(zap.WarnLevel)

	cfg := testConfig()
	assert.NotNil(t, newProcessor(cfg, zap.New(core), nil))
	assert.Zero(t, logs.Len())

	cfg.AccrualAddress = ""
	assert.Nil(t, newProcessor(cfg, zap.New(core), nil), "без адреса accrual обработчик не создаётся")
	assert.Len(t, logs.FilterMessageSnippet("accrual polling is disabled").All(), 1)
}

func TestNewRouterWarnsAboutRandomSigning(t *testing.T) {
	core, logs := observer.New(zap.WarnLevel)

	cfg := testConfig()
	cfg.AuthSecret = ""

	_, err := newRouter(cfg, zap.New(core), &memoryStore{})

	require.NoError(t, err)
	assert.Len(t, logs.FilterMessageSnippet("AUTH_SECRET is not set").All(), 1)
}

func credBody(login, value string) *strings.Reader {
	return strings.NewReader(fmt.Sprintf(`{"login": %q, "password": %q}`, login, value))
}

func status(t *testing.T, client *http.Client, req *http.Request) int {
	t.Helper()

	resp, err := client.Do(req)
	require.NoError(t, err)
	require.NoError(t, resp.Body.Close())

	return resp.StatusCode
}

func TestRegisterLoginAndProtectedRoute(t *testing.T) {
	const marker = "USER-VALUE-MARKER"

	r := startServe(t)
	base := "http://" + r.addr

	jar, err := cookiejar.New(nil)
	require.NoError(t, err)

	withCookies := &http.Client{Jar: jar}

	resp, err := withCookies.Post(base+"/api/user/register", "application/json", credBody("alice", marker))
	require.NoError(t, err)
	require.NoError(t, resp.Body.Close())
	require.Equal(t, http.StatusOK, resp.StatusCode)

	header := resp.Header.Get("Authorization")
	require.NotEmpty(t, header)

	stored, err := r.store.UserByLogin(t.Context(), "alice")
	require.NoError(t, err)
	assert.NotEmpty(t, stored.PasswordHash)
	assert.NotContains(t, stored.PasswordHash, marker, "в хранилище лежит хеш")

	balance := func() *http.Request {
		req, err := http.NewRequest(http.MethodGet, base+"/api/user/balance", nil)
		require.NoError(t, err)

		return req
	}

	assert.Equal(t, http.StatusOK, status(t, withCookies, balance()), "токен из cookie")

	withHeader := balance()
	withHeader.Header.Set("Authorization", header)
	withHeader.Header.Set("Accept-Encoding", "identity")

	resp, err = http.DefaultClient.Do(withHeader)
	require.NoError(t, err)

	body, err := io.ReadAll(resp.Body)
	require.NoError(t, err)
	require.NoError(t, resp.Body.Close())

	assert.Equal(t, http.StatusOK, resp.StatusCode, "токен из заголовка")
	assert.JSONEq(t, `{"current": 0, "withdrawn": 0}`, string(body), "у нового пользователя нулевой баланс")

	assert.Equal(t, http.StatusUnauthorized, status(t, http.DefaultClient, balance()), "без токена")

	post := func(path, value string) int {
		req, err := http.NewRequest(http.MethodPost, base+path, credBody("alice", value))
		require.NoError(t, err)
		req.Header.Set("Content-Type", "application/json")

		return status(t, http.DefaultClient, req)
	}

	assert.Equal(t, http.StatusConflict, post("/api/user/register", marker))
	assert.Equal(t, http.StatusOK, post("/api/user/login", marker))
	assert.Equal(t, http.StatusUnauthorized, post("/api/user/login", "other"))

	require.NoError(t, r.stop(t))

	for _, e := range r.logs.All() {
		for name, v := range e.ContextMap() {
			if s, ok := v.(string); ok {
				assert.NotContains(t, s, "MARKER", "поле %s не должно содержать секрет", name)
				assert.NotContains(t, s, strings.TrimPrefix(header, "Bearer "), "поле %s не должно содержать токен", name)
			}
		}
	}
}

func TestUploadOrderEndToEnd(t *testing.T) {
	r := startServe(t)
	base := "http://" + r.addr

	register := func(login string) string {
		resp, err := http.Post(base+"/api/user/register", "application/json", credBody(login, "qwerty"))
		require.NoError(t, err)
		require.NoError(t, resp.Body.Close())
		require.Equal(t, http.StatusOK, resp.StatusCode)

		return resp.Header.Get("Authorization")
	}

	upload := func(token, contentType, body string) int {
		req, err := http.NewRequest(http.MethodPost, base+"/api/user/orders", strings.NewReader(body))
		require.NoError(t, err)

		if token != "" {
			req.Header.Set("Authorization", token)
		}

		if contentType != "" {
			req.Header.Set("Content-Type", contentType)
		}

		return status(t, http.DefaultClient, req)
	}

	alice := register("alice")
	bob := register("bob")

	assert.Equal(t, http.StatusAccepted, upload(alice, "text/plain", "12345678903"), "новый номер")
	assert.Equal(t, http.StatusOK, upload(alice, "text/plain", "12345678903\n"), "повтор тем же пользователем")
	assert.Equal(t, http.StatusConflict, upload(bob, "text/plain", "12345678903"), "номер другого пользователя")
	assert.Equal(t, http.StatusUnprocessableEntity, upload(alice, "text/plain", "12345678904"), "не проходит Луна")
	assert.Equal(t, http.StatusBadRequest, upload(alice, "text/plain", ""), "пустое тело")
	assert.Equal(t, http.StatusBadRequest, upload(alice, "application/json", "12345678903"), "другой тип содержимого")
	assert.Equal(t, http.StatusUnauthorized, upload("", "text/plain", "12345678903"), "без токена")

	list := func(token string) (int, string) {
		req, err := http.NewRequest(http.MethodGet, base+"/api/user/orders", nil)
		require.NoError(t, err)

		if token != "" {
			req.Header.Set("Authorization", token)
		}

		resp, err := http.DefaultClient.Do(req)
		require.NoError(t, err)

		defer resp.Body.Close()

		body, err := io.ReadAll(resp.Body)
		require.NoError(t, err)

		return resp.StatusCode, string(body)
	}

	assert.Equal(t, http.StatusAccepted, upload(alice, "text/plain", "9278923470"))

	code, body := list(alice)
	require.Equal(t, http.StatusOK, code)

	var orders []struct {
		Number     string    `json:"number"`
		Status     string    `json:"status"`
		Accrual    *float64  `json:"accrual"`
		UploadedAt time.Time `json:"uploaded_at"`
	}

	require.NoError(t, json.Unmarshal([]byte(body), &orders))
	require.Len(t, orders, 2, "только свои заказы")
	assert.Equal(t, "9278923470", orders[0].Number, "от новых к старым")
	assert.Equal(t, "12345678903", orders[1].Number)
	assert.Equal(t, "NEW", orders[0].Status)
	assert.Nil(t, orders[0].Accrual)
	assert.False(t, orders[0].UploadedAt.IsZero())

	code, body = list(bob)
	assert.Equal(t, http.StatusNoContent, code, "у пользователя без заказов — 204")
	assert.Empty(t, body)

	code, _ = list("")
	assert.Equal(t, http.StatusUnauthorized, code)
}

func TestWithdrawEndToEnd(t *testing.T) {
	r := startServe(t)
	base := "http://" + r.addr

	resp, err := http.Post(base+"/api/user/register", "application/json", credBody("alice", "qwerty"))
	require.NoError(t, err)
	require.NoError(t, resp.Body.Close())

	token := resp.Header.Get("Authorization")
	require.NotEmpty(t, token)

	withdraw := func(auth, body string) int {
		req, err := http.NewRequest(http.MethodPost, base+"/api/user/balance/withdraw", strings.NewReader(body))
		require.NoError(t, err)
		req.Header.Set("Content-Type", "application/json")

		if auth != "" {
			req.Header.Set("Authorization", auth)
		}

		return status(t, http.DefaultClient, req)
	}

	balance := func() string {
		req, err := http.NewRequest(http.MethodGet, base+"/api/user/balance", nil)
		require.NoError(t, err)
		req.Header.Set("Authorization", token)

		resp, err := http.DefaultClient.Do(req)
		require.NoError(t, err)

		defer resp.Body.Close()

		body, err := io.ReadAll(resp.Body)
		require.NoError(t, err)

		return string(body)
	}

	assert.Equal(t, http.StatusPaymentRequired, withdraw(token, `{"order": "2377225624", "sum": 751}`), "баланс пуст")

	r.store.credit("alice", 100050)

	assert.Equal(t, http.StatusOK, withdraw(token, `{"order": "2377225624", "sum": 751}`))
	assert.JSONEq(t, `{"current": 249.5, "withdrawn": 751}`, balance())

	assert.Equal(t, http.StatusUnprocessableEntity, withdraw(token, `{"order": "2377225624", "sum": 1}`), "повтор номера")
	assert.Equal(t, http.StatusUnprocessableEntity, withdraw(token, `{"order": "2377225625", "sum": 1}`), "не проходит Луна")
	assert.Equal(t, http.StatusPaymentRequired, withdraw(token, `{"order": "12345678903", "sum": 249.51}`), "на копейку больше остатка")
	assert.Equal(t, http.StatusBadRequest, withdraw(token, `{"order": "12345678903", "sum": 0}`), "нулевая сумма")
	assert.Equal(t, http.StatusBadRequest, withdraw(token, `{"order": "12345678903"}`), "нет суммы")
	assert.Equal(t, http.StatusUnauthorized, withdraw("", `{"order": "12345678903", "sum": 1}`), "без токена")

	assert.Equal(t, http.StatusOK, withdraw(token, `{"order": "12345678903", "sum": 249.5}`), "весь остаток")
	assert.JSONEq(t, `{"current": 0, "withdrawn": 1000.5}`, balance())

	assert.Equal(t, http.StatusUnprocessableEntity, withdraw(token, `{"order": "12345678903", "sum": 249.5}`),
		"повтор успешного списания при пустом балансе — 422, а не 402")

	req, err := http.NewRequest(http.MethodGet, base+"/api/user/withdrawals", nil)
	require.NoError(t, err)
	req.Header.Set("Authorization", token)

	resp, err = http.DefaultClient.Do(req)
	require.NoError(t, err)

	body, err := io.ReadAll(resp.Body)
	require.NoError(t, err)
	require.NoError(t, resp.Body.Close())
	require.Equal(t, http.StatusOK, resp.StatusCode)

	var history []struct {
		Order       string    `json:"order"`
		Sum         float64   `json:"sum"`
		ProcessedAt time.Time `json:"processed_at"`
	}

	require.NoError(t, json.Unmarshal(body, &history))
	require.Len(t, history, 2, "в истории только успешные списания")
	assert.Equal(t, "12345678903", history[0].Order, "от новых к старым")
	assert.InDelta(t, 249.5, history[0].Sum, 1e-9)
	assert.Equal(t, "2377225624", history[1].Order)
	assert.InDelta(t, 751, history[1].Sum, 1e-9)
	assert.False(t, history[0].ProcessedAt.IsZero())
}

func TestTokenSurvivesRestartWithSameSigning(t *testing.T) {
	first := startServe(t)

	resp, err := http.Post("http://"+first.addr+"/api/user/register", "application/json", credBody("alice", "qwerty"))
	require.NoError(t, err)
	require.NoError(t, resp.Body.Close())

	header := resp.Header.Get("Authorization")
	require.NotEmpty(t, header)
	require.NoError(t, first.stop(t))

	check := func(r *running) int {
		req, err := http.NewRequest(http.MethodGet, "http://"+r.addr+"/api/user/orders", nil)
		require.NoError(t, err)
		req.Header.Set("Authorization", header)

		return status(t, http.DefaultClient, req)
	}

	assert.Equal(t, http.StatusNoContent, check(startServe(t)), "тот же ключ — токен принят")

	random := testConfig()
	random.AuthSecret = ""
	assert.Equal(t, http.StatusUnauthorized, check(startServeWith(t, random)), "случайный ключ — токен отклонён")
}

func TestRunFailsOnInvalidDatabaseURI(t *testing.T) {
	core, logs := observer.New(zap.InfoLevel)

	err := run(t.Context(), testConfig(), zap.New(core))

	require.Error(t, err)
	assert.NotContains(t, err.Error(), "MARKER")
	assert.Empty(t, logs.All(), "сервис не должен стартовать без базы данных")
}

func TestRunFailsWithoutDatabase(t *testing.T) {
	cfg := config.Default()
	cfg.DatabaseURI = unreachableDSN

	err := run(t.Context(), cfg, zap.NewNop())

	assert.ErrorContains(t, err, "connect postgres")
}
