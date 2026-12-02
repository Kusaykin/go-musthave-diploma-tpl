package handler

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/zap"
	"go.uber.org/zap/zaptest/observer"
)

func TestRouterRoutes(t *testing.T) {
	router := newTestRouter(zap.NewNop(), &fakeUsers{})

	tests := []struct {
		method string
		path   string
		want   int
	}{
		{http.MethodPost, "/api/user/register", http.StatusBadRequest},
		{http.MethodPost, "/api/user/login", http.StatusBadRequest},
		{http.MethodPost, "/api/user/orders", http.StatusNotImplemented},
		{http.MethodGet, "/api/user/orders", http.StatusNotImplemented},
		{http.MethodGet, "/api/user/balance", http.StatusNotImplemented},
		{http.MethodPost, "/api/user/balance/withdraw", http.StatusNotImplemented},
		{http.MethodGet, "/api/user/withdrawals", http.StatusNotImplemented},

		{http.MethodGet, "/api/user/register", http.StatusMethodNotAllowed},
		{http.MethodPut, "/api/user/orders", http.StatusMethodNotAllowed},
		{http.MethodPost, "/api/user/balance", http.StatusMethodNotAllowed},
		{http.MethodGet, "/api/user/balance/withdraw", http.StatusMethodNotAllowed},
		{http.MethodDelete, "/api/user/withdrawals", http.StatusMethodNotAllowed},

		{http.MethodGet, "/", http.StatusNotFound},
		{http.MethodGet, "/api/user", http.StatusNotFound},
		{http.MethodGet, "/api/user/unknown", http.StatusNotFound},
		{http.MethodGet, "/api/orders/12345678903", http.StatusNotFound},
	}

	for _, tt := range tests {
		t.Run(tt.method+" "+tt.path, func(t *testing.T) {
			req := httptest.NewRequest(tt.method, tt.path, nil)
			req.Header.Set("Authorization", "Bearer "+goodToken)

			rec := httptest.NewRecorder()
			router.ServeHTTP(rec, req)

			assert.Equal(t, tt.want, rec.Code)
		})
	}
}

func TestRouterProtectedRoutesRequireToken(t *testing.T) {
	router := newTestRouter(zap.NewNop(), &fakeUsers{})

	protected := []struct {
		method string
		path   string
	}{
		{http.MethodPost, "/api/user/orders"},
		{http.MethodGet, "/api/user/orders"},
		{http.MethodGet, "/api/user/balance"},
		{http.MethodPost, "/api/user/balance/withdraw"},
		{http.MethodGet, "/api/user/withdrawals"},
	}

	for _, tt := range protected {
		t.Run(tt.method+" "+tt.path, func(t *testing.T) {
			rec := httptest.NewRecorder()
			router.ServeHTTP(rec, httptest.NewRequest(tt.method, tt.path, nil))

			assert.Equal(t, http.StatusUnauthorized, rec.Code)

			req := httptest.NewRequest(tt.method, tt.path, nil)
			req.Header.Set("Authorization", "Bearer junk")

			rec = httptest.NewRecorder()
			router.ServeHTTP(rec, req)

			assert.Equal(t, http.StatusUnauthorized, rec.Code)
		})
	}
}

func TestRouterLogsRequests(t *testing.T) {
	core, logs := observer.New(zap.InfoLevel)
	router := newTestRouter(zap.New(core), &fakeUsers{})

	router.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/api/user/balance", nil))

	require.Equal(t, 1, logs.Len())

	fields := logs.All()[0].ContextMap()
	assert.Equal(t, "/api/user/balance", fields["path"])
	assert.EqualValues(t, http.StatusUnauthorized, fields["status"])
}
