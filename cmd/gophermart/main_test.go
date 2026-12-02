package main

import (
	"context"
	"net"
	"net/http"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/zap"
	"go.uber.org/zap/zaptest/observer"

	"github.com/DBoyev/go-musthave-diploma-tpl/internal/config"
)

const unreachableDSN = "host=127.0.0.1 port=1 dbname=gophermart sslmode=disable connect_timeout=1"

func testConfig() config.Config {
	cfg := config.Default()
	cfg.RunAddress = "127.0.0.1:0"
	cfg.DatabaseURI = "DATABASE-URI-MARKER"
	cfg.AccrualAddress = "http://accrual-host-marker:8081"

	return cfg
}

type running struct {
	addr   string
	logs   *observer.ObservedLogs
	cancel context.CancelFunc
	done   chan error
}

func startServe(t *testing.T) *running {
	t.Helper()

	core, logs := observer.New(zap.InfoLevel)
	ctx, cancel := context.WithCancel(t.Context())

	r := &running{logs: logs, cancel: cancel, done: make(chan error, 1)}
	t.Cleanup(cancel)

	go func() { r.done <- serve(ctx, testConfig(), zap.New(core)) }()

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
	assert.Equal(t, http.StatusNotImplemented, resp.StatusCode)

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

	assert.ErrorContains(t, serve(t.Context(), cfg, zap.NewNop()), "listen")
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
