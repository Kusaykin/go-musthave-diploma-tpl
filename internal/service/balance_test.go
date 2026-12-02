package service

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/Kusaykin/go-musthave-diploma-tpl/internal/model"
)

type fakeBalanceStore struct {
	balance model.Balance
	err     error
	calls   []model.UserID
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
