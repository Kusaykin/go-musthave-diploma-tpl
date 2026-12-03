package repository

import (
	"context"
	"os"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

const (
	envTestDSN = "TEST_DATABASE_URI"

	unreachableDSN = "host=127.0.0.1 port=1 dbname=gophermart sslmode=disable connect_timeout=1"
)

func testContext(t *testing.T) context.Context {
	t.Helper()

	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	t.Cleanup(cancel)

	return ctx
}

func testDSN(t *testing.T) string {
	t.Helper()

	dsn := os.Getenv(envTestDSN)
	if dsn == "" {
		t.Skipf("%s не задана: интеграционный тест пропущен", envTestDSN)
	}

	return dsn
}

func newTestStorage(t *testing.T) *Storage {
	t.Helper()

	ctx := testContext(t)

	s, err := New(ctx, testDSN(t))
	require.NoError(t, err)
	t.Cleanup(s.Close)

	truncate(t, s)

	return s
}

func truncate(t *testing.T, s *Storage) {
	t.Helper()

	_, err := s.pool.Exec(testContext(t), `TRUNCATE withdrawals, orders, balances, users RESTART IDENTITY`)
	require.NoError(t, err)
}

func addUser(t *testing.T, s *Storage, login string) string {
	t.Helper()

	var id string

	err := s.pool.QueryRow(testContext(t),
		`INSERT INTO users (login, password_hash) VALUES ($1, 'hash') RETURNING id::text`, login).Scan(&id)
	require.NoError(t, err)

	_, err = s.pool.Exec(testContext(t), `INSERT INTO balances (user_id) VALUES ($1)`, id)
	require.NoError(t, err)

	return id
}
