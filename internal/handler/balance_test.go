package handler

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/zap"
	"go.uber.org/zap/zaptest/observer"

	"github.com/Kusaykin/go-musthave-diploma-tpl/internal/model"
)

type fakeBalance struct {
	balance model.Balance
	err     error
	calls   []model.UserID
}

func (f *fakeBalance) Get(_ context.Context, userID model.UserID) (model.Balance, error) {
	f.calls = append(f.calls, userID)

	return f.balance, f.err
}

func balanceRequest() *http.Request {
	req := httptest.NewRequest(http.MethodGet, "/api/user/balance", nil)
	req.Header.Set("Authorization", "Bearer "+goodToken)

	return req
}

func TestGetBalance(t *testing.T) {
	tests := []struct {
		name    string
		balance model.Balance
		want    string
	}{
		{"новый пользователь", model.Balance{}, `{"current":0,"withdrawn":0}`},
		{"пример из спецификации", model.Balance{Current: 50050, Withdrawn: 4200}, `{"current":500.5,"withdrawn":42}`},
		{"копейки", model.Balance{Current: 72998, Withdrawn: 1}, `{"current":729.98,"withdrawn":0.01}`},
		{"целые значения без дробной части", model.Balance{Current: 100000, Withdrawn: 75100}, `{"current":1000,"withdrawn":751}`},
		{"всё списано", model.Balance{Current: 0, Withdrawn: 50050}, `{"current":0,"withdrawn":500.5}`},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			balance := &fakeBalance{balance: tt.balance}
			router := newTestRouterWith(zap.NewNop(), Services{Balances: balance})

			rec := httptest.NewRecorder()
			router.ServeHTTP(rec, balanceRequest())

			require.Equal(t, http.StatusOK, rec.Code)
			assert.Equal(t, "application/json", rec.Header().Get("Content-Type"))
			assert.Equal(t, tt.want, rec.Body.String(), "поля — JSON-числа без лишних нулей")
			assert.Equal(t, []model.UserID{testUser}, balance.calls, "баланс запрашивается для пользователя из токена")
		})
	}
}

func TestGetBalanceErrors(t *testing.T) {
	tests := []struct {
		name     string
		err      error
		want     int
		wantLogs int
	}{
		{"пользователя нет в базе", model.ErrUserNotFound, http.StatusUnauthorized, 0},
		{"внутренняя ошибка", errors.New("boom"), http.StatusInternalServerError, 1},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			core, logs := observer.New(zap.ErrorLevel)
			router := newTestRouterWith(zap.New(core), Services{Balances: &fakeBalance{err: tt.err}})

			rec := httptest.NewRecorder()
			router.ServeHTTP(rec, balanceRequest())

			assert.Equal(t, tt.want, rec.Code)
			assert.Empty(t, rec.Body.String())
			assert.Equal(t, tt.wantLogs, logs.Len())
		})
	}
}

func TestGetBalanceRequiresToken(t *testing.T) {
	balance := &fakeBalance{}
	router := newTestRouterWith(zap.NewNop(), Services{Balances: balance})

	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/user/balance", nil))

	assert.Equal(t, http.StatusUnauthorized, rec.Code)
	assert.Empty(t, balance.calls)
}

func TestGetBalanceWithoutUserInContext(t *testing.T) {
	balance := &fakeBalance{}
	h := New(zap.NewNop(), Services{Balances: balance}, testTokenTTL)

	rec := httptest.NewRecorder()
	h.getBalance(rec, balanceRequest())

	assert.Equal(t, http.StatusUnauthorized, rec.Code)
	assert.Empty(t, balance.calls)
}
