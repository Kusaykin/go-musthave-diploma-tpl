package handler

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/zap"
	"go.uber.org/zap/zaptest/observer"

	"github.com/Kusaykin/go-musthave-diploma-tpl/internal/middleware"
	"github.com/Kusaykin/go-musthave-diploma-tpl/internal/model"
)

const (
	goodToken = "good"

	testTokenTTL = 2 * time.Hour
	testUser     = model.UserID("3f2b8c1e-5d47-4a9b-8e21-0c6f7a9d4b10")
)

type fakeUsers struct {
	err   error
	calls []model.Credentials
}

func (f *fakeUsers) Register(_ context.Context, cred model.Credentials) (string, error) {
	return f.do(cred)
}

func (f *fakeUsers) Login(_ context.Context, cred model.Credentials) (string, error) {
	return f.do(cred)
}

func (f *fakeUsers) do(cred model.Credentials) (string, error) {
	f.calls = append(f.calls, cred)

	if f.err != nil {
		return "", f.err
	}

	return goodToken, nil
}

type fakeParser struct{}

func (fakeParser) Parse(token string) (model.UserID, error) {
	if token != goodToken {
		return "", errors.New("invalid token")
	}

	return testUser, nil
}

func newTestRouter(log *zap.Logger, users UserService) http.Handler {
	return newTestRouterWith(log, Services{Users: users, Orders: &fakeOrders{}, Balances: &fakeBalance{}})
}

func newTestRouterWith(log *zap.Logger, svc Services) http.Handler {
	return NewRouter(New(log, svc, testTokenTTL), fakeParser{})
}

func credBody(login, value string) string {
	return fmt.Sprintf(`{"login": %q, "password": %q}`, login, value)
}

func post(router http.Handler, path, body string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodPost, path, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")

	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)

	return rec
}

func TestAuthEndpoints(t *testing.T) {
	body := credBody("alice", "qwerty")

	tests := []struct {
		name      string
		body      string
		err       error
		want      int
		wantCalls int
	}{
		{name: "успех", body: body, want: http.StatusOK, wantCalls: 1},
		{name: "не JSON", body: `login=alice`, want: http.StatusBadRequest},
		{name: "пустое тело", body: ``, want: http.StatusBadRequest},
		{name: "неверный тип поля", body: `{"login": 1}`, want: http.StatusBadRequest},
		{name: "лишнее поле", body: `{"login": "alice", "extra": 1}`, want: http.StatusBadRequest},
		{name: "пустые поля", body: `{}`, err: model.ErrCredentialsFormat, want: http.StatusBadRequest, wantCalls: 1},
		{name: "null", body: `null`, err: model.ErrCredentialsFormat, want: http.StatusBadRequest, wantCalls: 1},
		{name: "логин занят", body: body, err: model.ErrLoginTaken, want: http.StatusConflict, wantCalls: 1},
		{name: "неверная пара", body: body, err: model.ErrInvalidCredentials, want: http.StatusUnauthorized, wantCalls: 1},
		{name: "внутренняя ошибка", body: body, err: errors.New("boom"), want: http.StatusInternalServerError, wantCalls: 1},
	}

	for _, path := range []string{"/api/user/register", "/api/user/login"} {
		for _, tt := range tests {
			t.Run(path+" "+tt.name, func(t *testing.T) {
				users := &fakeUsers{err: tt.err}

				rec := post(newTestRouter(zap.NewNop(), users), path, tt.body)

				assert.Equal(t, tt.want, rec.Code)
				assert.Len(t, users.calls, tt.wantCalls)
				assert.Empty(t, rec.Body.String())

				if tt.want != http.StatusOK {
					assert.Empty(t, rec.Header().Get("Authorization"))
					assert.Empty(t, rec.Result().Cookies())
				}
			})
		}
	}
}

func TestAuthEndpointsRequireJSONContentType(t *testing.T) {
	users := &fakeUsers{}
	router := newTestRouter(zap.NewNop(), users)

	req := httptest.NewRequest(http.MethodPost, "/api/user/register", strings.NewReader(credBody("alice", "qwerty")))
	req.Header.Set("Content-Type", "text/plain")

	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)

	assert.Equal(t, http.StatusBadRequest, rec.Code)
	assert.Empty(t, users.calls)
}

func TestAuthResponseCarriesToken(t *testing.T) {
	for _, path := range []string{"/api/user/register", "/api/user/login"} {
		t.Run(path, func(t *testing.T) {
			users := &fakeUsers{}

			rec := post(newTestRouter(zap.NewNop(), users), path, credBody("alice", "qwerty"))

			require.Equal(t, http.StatusOK, rec.Code)
			assert.Equal(t, []model.Credentials{{Login: "alice", Password: "qwerty"}}, users.calls)
			assert.Equal(t, "Bearer "+goodToken, rec.Header().Get("Authorization"))

			cookies := rec.Result().Cookies()
			require.Len(t, cookies, 1)
			assert.Equal(t, middleware.AuthCookieName, cookies[0].Name)
			assert.Equal(t, goodToken, cookies[0].Value)
			assert.Equal(t, "/", cookies[0].Path)
			assert.Equal(t, 7200, cookies[0].MaxAge)
			assert.True(t, cookies[0].HttpOnly)
			assert.Equal(t, http.SameSiteLaxMode, cookies[0].SameSite)
		})
	}
}

func TestIssuedTokenOpensProtectedRoutes(t *testing.T) {
	router := newTestRouter(zap.NewNop(), &fakeUsers{})

	issued := post(router, "/api/user/register", credBody("alice", "qwerty"))
	require.Equal(t, http.StatusOK, issued.Code)

	t.Run("заголовок", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "/api/user/balance", nil)
		req.Header.Set("Authorization", issued.Header().Get("Authorization"))

		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)

		assert.Equal(t, http.StatusOK, rec.Code)
	})

	t.Run("cookie", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "/api/user/balance", nil)
		req.AddCookie(issued.Result().Cookies()[0])

		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)

		assert.Equal(t, http.StatusOK, rec.Code)
	})
}

func TestAuthDoesNotLogCredentials(t *testing.T) {
	const marker = "MARKER"

	core, logs := observer.New(zap.DebugLevel)
	log := zap.New(core)

	post(newTestRouter(log, &fakeUsers{err: errors.New("boom")}), "/api/user/login", credBody("alice", marker))
	post(newTestRouter(log, &fakeUsers{}), "/api/user/login", credBody("alice", marker))

	require.NotZero(t, logs.Len())

	for _, e := range logs.All() {
		assert.NotContains(t, e.Message, marker)

		for name, v := range e.ContextMap() {
			if s, ok := v.(string); ok {
				assert.NotContains(t, s, marker, "поле %s", name)
				assert.NotContains(t, s, goodToken, "поле %s", name)
			}
		}
	}
}
