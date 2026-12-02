package repository

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/Kusaykin/go-musthave-diploma-tpl/internal/model"
)

func TestCreateUser(t *testing.T) {
	s := newTestStorage(t)
	ctx := testContext(t)

	id, err := s.CreateUser(ctx, "alice", "hash-a")
	require.NoError(t, err)
	assert.Len(t, string(id), 36)

	var current, withdrawn string

	err = s.pool.QueryRow(ctx,
		`SELECT current::text, withdrawn::text FROM balances WHERE user_id = $1::uuid`, string(id)).
		Scan(&current, &withdrawn)
	require.NoError(t, err, "вместе с пользователем создаётся строка баланса")
	assert.Equal(t, "0.00", current)
	assert.Equal(t, "0.00", withdrawn)
}

func TestCreateUserLoginTaken(t *testing.T) {
	s := newTestStorage(t)
	ctx := testContext(t)

	_, err := s.CreateUser(ctx, "alice", "hash-a")
	require.NoError(t, err)

	_, err = s.CreateUser(ctx, "alice", "hash-b")
	require.ErrorIs(t, err, model.ErrLoginTaken)

	var users, balances int

	require.NoError(t, s.pool.QueryRow(ctx, `SELECT count(*) FROM users`).Scan(&users))
	require.NoError(t, s.pool.QueryRow(ctx, `SELECT count(*) FROM balances`).Scan(&balances))
	assert.Equal(t, 1, users)
	assert.Equal(t, 1, balances)
}

func TestCreateUserLoginIsCaseSensitive(t *testing.T) {
	s := newTestStorage(t)
	ctx := testContext(t)

	first, err := s.CreateUser(ctx, "alice", "hash-a")
	require.NoError(t, err)

	second, err := s.CreateUser(ctx, "Alice", "hash-b")
	require.NoError(t, err)

	assert.NotEqual(t, first, second)
}

func TestUserByLogin(t *testing.T) {
	s := newTestStorage(t)
	ctx := testContext(t)

	id, err := s.CreateUser(ctx, "alice", "hash-a")
	require.NoError(t, err)

	user, err := s.UserByLogin(ctx, "alice")
	require.NoError(t, err)
	assert.Equal(t, model.User{ID: id, Login: "alice", PasswordHash: "hash-a"}, user)

	_, err = s.UserByLogin(ctx, "bob")
	require.ErrorIs(t, err, model.ErrUserNotFound)
}

func TestUserQueriesOnCancelledContext(t *testing.T) {
	s := newTestStorage(t)

	ctx, cancel := context.WithCancel(testContext(t))
	cancel()

	_, err := s.CreateUser(ctx, "alice", "hash-a")
	require.Error(t, err)
	assert.NotErrorIs(t, err, model.ErrLoginTaken)

	_, err = s.UserByLogin(ctx, "alice")
	require.Error(t, err)
	assert.NotErrorIs(t, err, model.ErrUserNotFound)
}
