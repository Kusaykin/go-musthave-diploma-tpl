package service

import (
	"context"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/Kusaykin/go-musthave-diploma-tpl/internal/model"
)

type withdrawCall struct {
	userID model.UserID
	order  string
	sum    model.Money
}

type fakeBalanceStore struct {
	balance model.Balance
	err     error
	calls   []model.UserID

	withdrawErr error
	withdrawals []withdrawCall

	list      []model.Withdrawal
	listErr   error
	listCalls []model.UserID
}

func (f *fakeBalanceStore) WithdrawalsByUser(_ context.Context, userID model.UserID) ([]model.Withdrawal, error) {
	f.listCalls = append(f.listCalls, userID)

	return f.list, f.listErr
}

func (f *fakeBalanceStore) Withdraw(_ context.Context, userID model.UserID, order string, sum model.Money) error {
	f.withdrawals = append(f.withdrawals, withdrawCall{userID, order, sum})

	return f.withdrawErr
}

func (f *fakeBalanceStore) Balance(_ context.Context, userID model.UserID) (model.Balance, error) {
	f.calls = append(f.calls, userID)

	return f.balance, f.err
}

func TestGetBalance(t *testing.T) {
	want := model.Balance{Current: 50050, Withdrawn: 4200}
	store := &fakeBalanceStore{balance: want}

	got, err := NewBalances(store).Get(t.Context(), aliceID)

	require.NoError(t, err)
	assert.Equal(t, want, got)
	assert.Equal(t, []model.UserID{aliceID}, store.calls)
}

func TestGetBalanceUserNotFound(t *testing.T) {
	_, err := NewBalances(&fakeBalanceStore{err: model.ErrUserNotFound}).Get(t.Context(), aliceID)

	assert.Equal(t, model.ErrUserNotFound, err, "доменная ошибка возвращается как есть")
}

func TestGetBalanceStoreError(t *testing.T) {
	got, err := NewBalances(&fakeBalanceStore{err: errBoom, balance: model.Balance{Current: 1}}).Get(t.Context(), aliceID)

	require.ErrorIs(t, err, errBoom)
	assert.ErrorContains(t, err, "get balance")
	assert.Equal(t, model.Balance{}, got)
}

func withdrawal(order string, sum model.Money) model.WithdrawRequest {
	return model.WithdrawRequest{Order: order, Sum: sum}
}

func TestWithdraw(t *testing.T) {
	store := &fakeBalanceStore{}

	err := NewBalances(store).Withdraw(t.Context(), aliceID, withdrawal("2377225624", 75100))

	require.NoError(t, err)
	assert.Equal(t, []withdrawCall{{aliceID, "2377225624", 75100}}, store.withdrawals)
}

func TestWithdrawSmallestSum(t *testing.T) {
	store := &fakeBalanceStore{}

	require.NoError(t, NewBalances(store).Withdraw(t.Context(), aliceID, withdrawal("2377225624", 1)))
	assert.Len(t, store.withdrawals, 1)
}

func TestWithdrawRejectsBeforeStore(t *testing.T) {
	tests := []struct {
		name    string
		req     model.WithdrawRequest
		wantErr error
	}{
		{"нулевая сумма", withdrawal("2377225624", 0), model.ErrWithdrawalFormat},
		{"отрицательная сумма", withdrawal("2377225624", -1), model.ErrWithdrawalFormat},
		{"пустой номер", withdrawal("", 75100), model.ErrWithdrawalFormat},
		{"пустой запрос", model.WithdrawRequest{}, model.ErrWithdrawalFormat},
		{"нулевая сумма и неверный номер", withdrawal("2377225625", 0), model.ErrWithdrawalFormat},
		{"неверная контрольная цифра", withdrawal("2377225625", 75100), model.ErrInvalidOrderNumber},
		{"буквы в номере", withdrawal("23772256a4", 75100), model.ErrInvalidOrderNumber},
		{"пробел в номере", withdrawal("2377225624 ", 75100), model.ErrInvalidOrderNumber},
		{"номер длиннее предела", withdrawal(strings.Repeat("0", maxOrderNumberLen+1), 75100), model.ErrInvalidOrderNumber},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			store := &fakeBalanceStore{}

			err := NewBalances(store).Withdraw(t.Context(), aliceID, tt.req)

			require.ErrorIs(t, err, tt.wantErr)
			assert.Empty(t, store.withdrawals, "некорректный запрос не доходит до хранилища")
		})
	}
}

func TestWithdrawStoreErrors(t *testing.T) {
	for _, domain := range []error{model.ErrInsufficientFunds, model.ErrWithdrawalExists, model.ErrUserNotFound} {
		t.Run(domain.Error(), func(t *testing.T) {
			err := NewBalances(&fakeBalanceStore{withdrawErr: domain}).
				Withdraw(t.Context(), aliceID, withdrawal("2377225624", 75100))

			assert.Equal(t, domain, err, "доменная ошибка возвращается как есть")
		})
	}

	t.Run("внутренняя ошибка", func(t *testing.T) {
		err := NewBalances(&fakeBalanceStore{withdrawErr: errBoom}).
			Withdraw(t.Context(), aliceID, withdrawal("2377225624", 75100))

		require.ErrorIs(t, err, errBoom)
		assert.ErrorContains(t, err, "withdraw")
	})
}

func TestWithdrawals(t *testing.T) {
	want := []model.Withdrawal{{Order: "2377225624", Sum: 50000}, {Order: "12345678903", Sum: 1}}
	store := &fakeBalanceStore{list: want}

	got, err := NewBalances(store).Withdrawals(t.Context(), aliceID)

	require.NoError(t, err)
	assert.Equal(t, want, got, "состав и порядок не меняются")
	assert.Equal(t, []model.UserID{aliceID}, store.listCalls)
}

func TestWithdrawalsEmpty(t *testing.T) {
	got, err := NewBalances(&fakeBalanceStore{}).Withdrawals(t.Context(), aliceID)

	require.NoError(t, err)
	assert.Empty(t, got)
}

func TestWithdrawalsStoreError(t *testing.T) {
	got, err := NewBalances(&fakeBalanceStore{listErr: errBoom}).Withdrawals(t.Context(), aliceID)

	require.ErrorIs(t, err, errBoom)
	assert.ErrorContains(t, err, "list withdrawals")
	assert.Nil(t, got)
}
