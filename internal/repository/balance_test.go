package repository

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/Kusaykin/go-musthave-diploma-tpl/internal/model"
)

func setBalance(t *testing.T, s *Storage, userID model.UserID, current, withdrawn string) {
	t.Helper()

	_, err := s.pool.Exec(testContext(t),
		`UPDATE balances SET current = $2::numeric, withdrawn = $3::numeric WHERE user_id = $1::uuid`,
		string(userID), current, withdrawn)
	require.NoError(t, err)
}

func TestBalanceOfNewUser(t *testing.T) {
	s := newTestStorage(t)
	ctx := testContext(t)

	id, err := s.CreateUser(ctx, "alice", "hash-a")
	require.NoError(t, err)

	balance, err := s.Balance(ctx, id)
	require.NoError(t, err)
	assert.Equal(t, model.Balance{}, balance)
}

func TestBalance(t *testing.T) {
	s := newTestStorage(t)
	ctx := testContext(t)
	alice := model.UserID(addUser(t, s, "alice"))
	bob := model.UserID(addUser(t, s, "bob"))

	setBalance(t, s, alice, "729.98", "42")
	setBalance(t, s, bob, "0.01", "9999999999999.99")

	balance, err := s.Balance(ctx, alice)
	require.NoError(t, err)
	assert.Equal(t, model.Balance{Current: 72998, Withdrawn: 4200}, balance, "копейки читаются без потерь")

	balance, err = s.Balance(ctx, bob)
	require.NoError(t, err)
	assert.Equal(t, model.Balance{Current: 1, Withdrawn: model.MaxMoney}, balance, "у каждого пользователя свой баланс")
}

func TestBalanceUnknownUser(t *testing.T) {
	s := newTestStorage(t)

	_, err := s.Balance(testContext(t), missingUser)

	require.ErrorIs(t, err, model.ErrUserNotFound)
}

func TestBalanceOnCancelledContext(t *testing.T) {
	s := newTestStorage(t)
	alice := model.UserID(addUser(t, s, "alice"))

	ctx, cancel := context.WithCancel(testContext(t))
	cancel()

	_, err := s.Balance(ctx, alice)

	require.Error(t, err)
	assert.NotErrorIs(t, err, model.ErrUserNotFound)
}
