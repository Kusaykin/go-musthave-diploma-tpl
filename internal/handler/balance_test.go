package handler

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/zap"
	"go.uber.org/zap/zaptest/observer"

	"github.com/Kusaykin/go-musthave-diploma-tpl/internal/model"
)

type withdrawCall struct {
	userID model.UserID
	req    model.WithdrawRequest
}

type fakeBalance struct {
	balance model.Balance
	err     error
	calls   []model.UserID

	withdrawErr error
	withdrawals []withdrawCall

	list      []model.Withdrawal
	listErr   error
	listCalls []model.UserID
}

func (f *fakeBalance) Withdrawals(_ context.Context, userID model.UserID) ([]model.Withdrawal, error) {
	f.listCalls = append(f.listCalls, userID)

	return f.list, f.listErr
}

func (f *fakeBalance) Withdraw(_ context.Context, userID model.UserID, req model.WithdrawRequest) error {
	f.withdrawals = append(f.withdrawals, withdrawCall{userID, req})

	return f.withdrawErr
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

func withdrawRequest(body, contentType string) *http.Request {
	req := httptest.NewRequest(http.MethodPost, "/api/user/balance/withdraw", strings.NewReader(body))
	req.Header.Set("Authorization", "Bearer "+goodToken)

	if contentType != "" {
		req.Header.Set("Content-Type", contentType)
	}

	return req
}

func TestWithdraw(t *testing.T) {
	tests := []struct {
		name string
		body string
		err  error
		want int
		req  *model.WithdrawRequest
	}{
		{
			name: "пример из спецификации", body: `{"order": "2377225624", "sum": 751}`,
			want: http.StatusOK, req: &model.WithdrawRequest{Order: "2377225624", Sum: 75100},
		},
		{
			name: "одна копейка", body: `{"order": "2377225624", "sum": 0.01}`,
			want: http.StatusOK, req: &model.WithdrawRequest{Order: "2377225624", Sum: 1},
		},
		{
			name: "дробная сумма", body: `{"order": "2377225624", "sum": 100.55}`,
			want: http.StatusOK, req: &model.WithdrawRequest{Order: "2377225624", Sum: 10055},
		},
		{
			name: "недостаточно средств", body: `{"order": "2377225624", "sum": 751}`,
			err: model.ErrInsufficientFunds, want: http.StatusPaymentRequired,
			req: &model.WithdrawRequest{Order: "2377225624", Sum: 75100},
		},
		{
			name: "номер не проходит проверку", body: `{"order": "2377225625", "sum": 751}`,
			err: model.ErrInvalidOrderNumber, want: http.StatusUnprocessableEntity,
			req: &model.WithdrawRequest{Order: "2377225625", Sum: 75100},
		},
		{
			name: "списание на этот номер уже было", body: `{"order": "2377225624", "sum": 751}`,
			err: model.ErrWithdrawalExists, want: http.StatusUnprocessableEntity,
			req: &model.WithdrawRequest{Order: "2377225624", Sum: 75100},
		},
		{
			name: "пользователя нет в базе", body: `{"order": "2377225624", "sum": 751}`,
			err: model.ErrUserNotFound, want: http.StatusUnauthorized,
			req: &model.WithdrawRequest{Order: "2377225624", Sum: 75100},
		},
		{
			name: "нулевая сумма", body: `{"order": "2377225624", "sum": 0}`,
			err: model.ErrWithdrawalFormat, want: http.StatusBadRequest,
			req: &model.WithdrawRequest{Order: "2377225624"},
		},
		{
			name: "нет поля sum", body: `{"order": "2377225624"}`,
			err: model.ErrWithdrawalFormat, want: http.StatusBadRequest,
			req: &model.WithdrawRequest{Order: "2377225624"},
		},
		{
			name: "сумма меньше полкопейки", body: `{"order": "2377225624", "sum": 0.004}`,
			err: model.ErrWithdrawalFormat, want: http.StatusBadRequest,
			req: &model.WithdrawRequest{Order: "2377225624"},
		},
		{
			name: "нет поля order", body: `{"sum": 751}`,
			err: model.ErrWithdrawalFormat, want: http.StatusBadRequest,
			req: &model.WithdrawRequest{Sum: 75100},
		},
		{
			name: "пустой объект", body: `{}`,
			err: model.ErrWithdrawalFormat, want: http.StatusBadRequest, req: &model.WithdrawRequest{},
		},
		{
			name: "внутренняя ошибка", body: `{"order": "2377225624", "sum": 751}`,
			err: errors.New("boom"), want: http.StatusInternalServerError,
			req: &model.WithdrawRequest{Order: "2377225624", Sum: 75100},
		},
		{name: "сумма больше предела", body: `{"order": "2377225624", "sum": 10000000000000}`, want: http.StatusBadRequest},
		{name: "отрицательная сумма", body: `{"order": "2377225624", "sum": -1}`, want: http.StatusBadRequest},
		{name: "сумма строкой", body: `{"order": "2377225624", "sum": "751"}`, want: http.StatusBadRequest},
		{name: "номер числом", body: `{"order": 2377225624, "sum": 751}`, want: http.StatusBadRequest},
		{name: "лишнее поле", body: `{"order": "2377225624", "sum": 751, "extra": 1}`, want: http.StatusBadRequest},
		{name: "не JSON", body: `order=2377225624`, want: http.StatusBadRequest},
		{name: "пустое тело", body: ``, want: http.StatusBadRequest},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			balance := &fakeBalance{withdrawErr: tt.err}
			router := newTestRouterWith(zap.NewNop(), Services{Balances: balance})

			rec := httptest.NewRecorder()
			router.ServeHTTP(rec, withdrawRequest(tt.body, "application/json"))

			assert.Equal(t, tt.want, rec.Code)
			assert.Empty(t, rec.Body.String())

			if tt.req == nil {
				assert.Empty(t, balance.withdrawals, "некорректный запрос не доходит до сервиса")
				return
			}

			assert.Equal(t, []withdrawCall{{testUser, *tt.req}}, balance.withdrawals)
		})
	}
}

func TestWithdrawRequiresJSONContentType(t *testing.T) {
	balance := &fakeBalance{}
	router := newTestRouterWith(zap.NewNop(), Services{Balances: balance})

	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, withdrawRequest(`{"order": "2377225624", "sum": 751}`, "text/plain"))

	assert.Equal(t, http.StatusBadRequest, rec.Code)
	assert.Empty(t, balance.withdrawals)
}

func TestWithdrawRequiresToken(t *testing.T) {
	balance := &fakeBalance{}
	router := newTestRouterWith(zap.NewNop(), Services{Balances: balance})

	req := httptest.NewRequest(http.MethodPost, "/api/user/balance/withdraw",
		strings.NewReader(`{"order": "2377225624", "sum": 751}`))
	req.Header.Set("Content-Type", "application/json")

	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)

	assert.Equal(t, http.StatusUnauthorized, rec.Code)
	assert.Empty(t, balance.withdrawals)
}

func TestWithdrawWithoutUserInContext(t *testing.T) {
	balance := &fakeBalance{}
	h := New(zap.NewNop(), Services{Balances: balance}, testTokenTTL)

	rec := httptest.NewRecorder()
	h.withdraw(rec, withdrawRequest(`{"order": "2377225624", "sum": 751}`, "application/json"))

	assert.Equal(t, http.StatusUnauthorized, rec.Code)
	assert.Empty(t, balance.withdrawals)
}

func TestWithdrawLogsInternalError(t *testing.T) {
	core, logs := observer.New(zap.ErrorLevel)
	router := newTestRouterWith(zap.New(core), Services{Balances: &fakeBalance{withdrawErr: errors.New("boom")}})

	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, withdrawRequest(`{"order": "2377225624", "sum": 751}`, "application/json"))

	require.Equal(t, http.StatusInternalServerError, rec.Code)
	require.Equal(t, 1, logs.Len())
	assert.Equal(t, "withdraw", logs.All()[0].Message)
}

func withdrawalsRequest() *http.Request {
	req := httptest.NewRequest(http.MethodGet, "/api/user/withdrawals", nil)
	req.Header.Set("Authorization", "Bearer "+goodToken)

	return req
}

func TestListWithdrawals(t *testing.T) {
	msk := time.FixedZone("MSK", 3*60*60)

	balance := &fakeBalance{list: []model.Withdrawal{
		{Order: "2377225624", Sum: 50000, ProcessedAt: time.Date(2020, 12, 9, 16, 9, 57, 0, msk)},
		{Order: "12345678903", Sum: 10055, ProcessedAt: time.Date(2020, 12, 8, 10, 0, 0, 0, msk)},
		{Order: "0000", Sum: 1, ProcessedAt: time.Date(2020, 12, 7, 10, 0, 0, 0, msk)},
	}}
	router := newTestRouterWith(zap.NewNop(), Services{Balances: balance})

	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, withdrawalsRequest())

	require.Equal(t, http.StatusOK, rec.Code)
	assert.Equal(t, "application/json", rec.Header().Get("Content-Type"))
	assert.Equal(t, []model.UserID{testUser}, balance.listCalls, "списания запрашиваются для пользователя из токена")

	assert.JSONEq(t, `[
		{"order": "2377225624", "sum": 500, "processed_at": "2020-12-09T16:09:57+03:00"},
		{"order": "12345678903", "sum": 100.55, "processed_at": "2020-12-08T10:00:00+03:00"},
		{"order": "0000", "sum": 0.01, "processed_at": "2020-12-07T10:00:00+03:00"}
	]`, rec.Body.String())

	var got []map[string]any

	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &got))
	require.Len(t, got, 3)

	orders := make([]string, len(got))

	for i, item := range got {
		orders[i], _ = item["order"].(string)

		processed, _ := item["processed_at"].(string)
		_, err := time.Parse(time.RFC3339, processed)
		assert.NoError(t, err, "дата в RFC3339")

		assert.IsType(t, float64(0), item["sum"], "сумма — JSON-число")
	}

	assert.Equal(t, []string{"2377225624", "12345678903", "0000"}, orders, "порядок от сервиса сохраняется")
}

func TestListWithdrawalsEmpty(t *testing.T) {
	for name, list := range map[string][]model.Withdrawal{"nil": nil, "пустой срез": {}} {
		t.Run(name, func(t *testing.T) {
			router := newTestRouterWith(zap.NewNop(), Services{Balances: &fakeBalance{list: list}})

			rec := httptest.NewRecorder()
			router.ServeHTTP(rec, withdrawalsRequest())

			assert.Equal(t, http.StatusNoContent, rec.Code)
			assert.Empty(t, rec.Body.String())
			assert.Empty(t, rec.Header().Get("Content-Type"))
		})
	}
}

func TestListWithdrawalsInternalError(t *testing.T) {
	core, logs := observer.New(zap.ErrorLevel)
	router := newTestRouterWith(zap.New(core), Services{Balances: &fakeBalance{listErr: errors.New("boom")}})

	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, withdrawalsRequest())

	assert.Equal(t, http.StatusInternalServerError, rec.Code)
	assert.Empty(t, rec.Body.String())
	require.Equal(t, 1, logs.Len())
	assert.Equal(t, "list withdrawals", logs.All()[0].Message)
}

func TestListWithdrawalsRequiresToken(t *testing.T) {
	balance := &fakeBalance{}
	router := newTestRouterWith(zap.NewNop(), Services{Balances: balance})

	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/user/withdrawals", nil))

	assert.Equal(t, http.StatusUnauthorized, rec.Code)
	assert.Empty(t, balance.listCalls)
}

func TestListWithdrawalsWithoutUserInContext(t *testing.T) {
	balance := &fakeBalance{}
	h := New(zap.NewNop(), Services{Balances: balance}, testTokenTTL)

	rec := httptest.NewRecorder()
	h.listWithdrawals(rec, withdrawalsRequest())

	assert.Equal(t, http.StatusUnauthorized, rec.Code)
	assert.Empty(t, balance.listCalls)
}
