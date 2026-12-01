package repository

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/golang-migrate/migrate/v4"
	"github.com/jackc/pgerrcode"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestNewFailsOnInvalidDSN(t *testing.T) {
	const marker = "MARKER-VALUE"

	_, err := New(t.Context(), "host=localhost port=abc password="+marker)

	require.ErrorIs(t, err, errInvalidDSN)
	assert.NotContains(t, err.Error(), marker)
}

func TestNewFailsWithoutDatabase(t *testing.T) {
	_, err := New(t.Context(), unreachableDSN)

	assert.ErrorContains(t, err, "connect postgres")
}

func TestOpenPoolDoesNotConnect(t *testing.T) {
	pool, err := openPool(t.Context(), unreachableDSN)
	require.NoError(t, err)
	t.Cleanup(pool.Close)

	assert.Zero(t, pool.Stat().TotalConns())
}

func TestApplyMigrationsFailsOnExpiredContext(t *testing.T) {
	pool, err := openPool(t.Context(), unreachableDSN)
	require.NoError(t, err)
	t.Cleanup(pool.Close)

	ctx, cancel := context.WithTimeout(t.Context(), -time.Second)
	defer cancel()

	assert.ErrorIs(t, applyMigrations(ctx, pool, (*migrate.Migrate).Up), context.DeadlineExceeded)
}

func TestApplyMigrationsFailsWithoutDatabase(t *testing.T) {
	pool, err := openPool(t.Context(), unreachableDSN)
	require.NoError(t, err)
	t.Cleanup(pool.Close)

	assert.Error(t, applyMigrations(testContext(t), pool, (*migrate.Migrate).Up))
}

func tableNames(t *testing.T, pool *pgxpool.Pool) []string {
	t.Helper()

	rows, err := pool.Query(testContext(t), `
		SELECT table_name FROM information_schema.tables
		 WHERE table_schema = current_schema() AND table_name = ANY($1)
		 ORDER BY table_name`, []string{"balances", "orders", "users", "withdrawals"})
	require.NoError(t, err)

	defer rows.Close()

	var names []string

	for rows.Next() {
		var name string
		require.NoError(t, rows.Scan(&name))
		names = append(names, name)
	}

	require.NoError(t, rows.Err())

	return names
}

func TestMigrationsUpDownUp(t *testing.T) {
	s := newTestStorage(t)

	want := []string{"balances", "orders", "users", "withdrawals"}
	assert.Equal(t, want, tableNames(t, s.pool))

	require.NoError(t, applyMigrations(testContext(t), s.pool, (*migrate.Migrate).Up), "повторное применение")
	assert.Equal(t, want, tableNames(t, s.pool))

	require.NoError(t, applyMigrations(testContext(t), s.pool, (*migrate.Migrate).Down))
	assert.Empty(t, tableNames(t, s.pool))

	require.NoError(t, applyMigrations(testContext(t), s.pool, (*migrate.Migrate).Up))
	assert.Equal(t, want, tableNames(t, s.pool))
}

func TestNewIsIdempotent(t *testing.T) {
	newTestStorage(t)

	second, err := New(testContext(t), testDSN(t))
	require.NoError(t, err)
	second.Close()
}

func TestUserIDIsGeneratedUUID(t *testing.T) {
	s := newTestStorage(t)

	first := addUser(t, s, "alice")
	second := addUser(t, s, "bob")

	assert.Regexp(t, `^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`, first)
	assert.NotEqual(t, first, second)

	var typ string

	err := s.pool.QueryRow(testContext(t), `
		SELECT data_type FROM information_schema.columns
		 WHERE table_schema = current_schema() AND table_name = 'users' AND column_name = 'id'`).Scan(&typ)
	require.NoError(t, err)
	assert.Equal(t, "uuid", typ)
}

func TestSchemaConstraints(t *testing.T) {
	s := newTestStorage(t)
	user := addUser(t, s, "alice")

	_, err := s.pool.Exec(testContext(t), `INSERT INTO orders (number, user_id) VALUES ('12345678903', $1)`, user)
	require.NoError(t, err)

	_, err = s.pool.Exec(testContext(t),
		`INSERT INTO withdrawals (user_id, order_number, sum) VALUES ($1, '2377225624', 10)`, user)
	require.NoError(t, err)

	tests := []struct {
		name string
		sql  string
		code string
	}{
		{"отрицательный баланс", `UPDATE balances SET current = -0.01 WHERE user_id = $1`, pgerrcode.CheckViolation},
		{"отрицательная сумма списаний", `UPDATE balances SET withdrawn = -1 WHERE user_id = $1`, pgerrcode.CheckViolation},
		{"неизвестный статус", `INSERT INTO orders (number, user_id, status) VALUES ('1', $1, 'DONE')`, pgerrcode.CheckViolation},
		{"номер заказа не из цифр", `INSERT INTO orders (number, user_id) VALUES ('12a', $1)`, pgerrcode.CheckViolation},
		{"пустой номер заказа", `INSERT INTO orders (number, user_id) VALUES ('', $1)`, pgerrcode.CheckViolation},
		{"начисление у заказа не в PROCESSED", `INSERT INTO orders (number, user_id, status, accrual) VALUES ('2', $1, 'NEW', 10)`, pgerrcode.CheckViolation},
		{"отрицательное начисление", `INSERT INTO orders (number, user_id, status, accrual) VALUES ('3', $1, 'PROCESSED', -1)`, pgerrcode.CheckViolation},
		{"повтор номера заказа", `INSERT INTO orders (number, user_id) VALUES ('12345678903', $1)`, pgerrcode.UniqueViolation},
		{"повтор логина", `INSERT INTO users (login, password_hash) VALUES ('alice', $1::text)`, pgerrcode.UniqueViolation},
		{"нулевая сумма списания", `INSERT INTO withdrawals (user_id, order_number, sum) VALUES ($1, '4', 0)`, pgerrcode.CheckViolation},
		{"номер списания не из цифр", `INSERT INTO withdrawals (user_id, order_number, sum) VALUES ($1, 'x', 1)`, pgerrcode.CheckViolation},
		{"повтор номера списания", `INSERT INTO withdrawals (user_id, order_number, sum) VALUES ($1, '2377225624', 1)`, pgerrcode.UniqueViolation},
		{"заказ несуществующего пользователя", `INSERT INTO orders (number, user_id) VALUES ('5', gen_random_uuid()) RETURNING $1::text`, pgerrcode.ForeignKeyViolation},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := s.pool.Exec(testContext(t), tt.sql, user)

			var pgErr *pgconn.PgError
			require.True(t, errors.As(err, &pgErr), "ожидалась ошибка PostgreSQL, получено: %v", err)
			assert.Equal(t, tt.code, pgErr.Code)
		})
	}
}

func TestSchemaStoresFractionalMoney(t *testing.T) {
	s := newTestStorage(t)
	user := addUser(t, s, "alice")

	_, err := s.pool.Exec(testContext(t),
		`INSERT INTO orders (number, user_id, status, accrual) VALUES ('12345678903', $1, 'PROCESSED', 729.98)`, user)
	require.NoError(t, err)

	var accrual string

	err = s.pool.QueryRow(testContext(t), `SELECT accrual::text FROM orders WHERE number = '12345678903'`).Scan(&accrual)
	require.NoError(t, err)
	assert.Equal(t, "729.98", accrual)
}
