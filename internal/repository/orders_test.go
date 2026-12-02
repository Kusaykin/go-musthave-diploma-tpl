package repository

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/Kusaykin/go-musthave-diploma-tpl/internal/model"
)

const missingUser = model.UserID("00000000-0000-4000-8000-000000000000")

func TestAddOrder(t *testing.T) {
	s := newTestStorage(t)
	ctx := testContext(t)
	alice := model.UserID(addUser(t, s, "alice"))

	before := time.Now().Add(-time.Minute)

	require.NoError(t, s.AddOrder(ctx, alice, "12345678903"))

	var (
		owner, status string
		accrual       *string
		uploadedAt    time.Time
		checkedAt     *time.Time
	)

	err := s.pool.QueryRow(ctx,
		`SELECT user_id::text, status, accrual::text, uploaded_at, checked_at FROM orders WHERE number = $1`,
		"12345678903").Scan(&owner, &status, &accrual, &uploadedAt, &checkedAt)
	require.NoError(t, err)

	assert.Equal(t, string(alice), owner)
	assert.Equal(t, string(model.OrderNew), status)
	assert.Nil(t, accrual)
	assert.Nil(t, checkedAt)
	assert.True(t, uploadedAt.After(before), "время загрузки проставляет база")
}

func TestAddOrderRepeat(t *testing.T) {
	s := newTestStorage(t)
	ctx := testContext(t)
	alice := model.UserID(addUser(t, s, "alice"))
	bob := model.UserID(addUser(t, s, "bob"))

	require.NoError(t, s.AddOrder(ctx, alice, "12345678903"))

	require.ErrorIs(t, s.AddOrder(ctx, alice, "12345678903"), model.ErrOrderOwnedByUser)
	require.ErrorIs(t, s.AddOrder(ctx, bob, "12345678903"), model.ErrOrderOwnedByAnother)

	require.NoError(t, s.AddOrder(ctx, bob, "9278923470"), "другой номер принимается")

	var count int

	require.NoError(t, s.pool.QueryRow(ctx, `SELECT count(*) FROM orders`).Scan(&count))
	assert.Equal(t, 2, count)
}

func TestAddOrderUnknownUser(t *testing.T) {
	s := newTestStorage(t)
	ctx := testContext(t)

	require.ErrorIs(t, s.AddOrder(ctx, missingUser, "12345678903"), model.ErrUserNotFound)

	var count int

	require.NoError(t, s.pool.QueryRow(ctx, `SELECT count(*) FROM orders`).Scan(&count))
	assert.Zero(t, count)
}

func TestAddOrderConcurrent(t *testing.T) {
	s := newTestStorage(t)
	ctx := testContext(t)

	const users = 8

	ids := make([]model.UserID, users)
	for i := range ids {
		ids[i] = model.UserID(addUser(t, s, "user-"+string(rune('a'+i))))
	}

	errs := make([]error, users)

	var wg sync.WaitGroup

	for i, id := range ids {
		wg.Go(func() { errs[i] = s.AddOrder(ctx, id, "12345678903") })
	}

	wg.Wait()

	accepted := 0

	for _, err := range errs {
		if err == nil {
			accepted++
			continue
		}

		assert.ErrorIs(t, err, model.ErrOrderOwnedByAnother)
	}

	assert.Equal(t, 1, accepted, "номер принят ровно у одного пользователя")
}

func TestAddOrderOnCancelledContext(t *testing.T) {
	s := newTestStorage(t)
	alice := model.UserID(addUser(t, s, "alice"))

	ctx, cancel := context.WithCancel(testContext(t))
	cancel()

	err := s.AddOrder(ctx, alice, "12345678903")

	require.Error(t, err)
	assert.NotErrorIs(t, err, model.ErrOrderOwnedByUser)
	assert.NotErrorIs(t, err, model.ErrOrderOwnedByAnother)
	assert.NotErrorIs(t, err, model.ErrUserNotFound)
}

func TestOrdersByUser(t *testing.T) {
	s := newTestStorage(t)
	ctx := testContext(t)
	alice := model.UserID(addUser(t, s, "alice"))
	bob := model.UserID(addUser(t, s, "bob"))

	base := time.Date(2020, 12, 10, 12, 0, 0, 0, time.UTC)

	insert := func(owner model.UserID, number, status string, accrual *string, uploadedAt time.Time) {
		t.Helper()

		_, err := s.pool.Exec(ctx,
			`INSERT INTO orders (number, user_id, status, accrual, uploaded_at)
			 VALUES ($1, $2::uuid, $3, $4::numeric, $5)`,
			number, string(owner), status, accrual, uploadedAt)
		require.NoError(t, err)
	}

	fractional, zero := "729.98", "0"

	insert(alice, "12345678903", "NEW", nil, base)
	insert(alice, "9278923470", "PROCESSED", &fractional, base.Add(2*time.Hour))
	insert(alice, "2377225624", "PROCESSED", &zero, base.Add(time.Hour))
	insert(alice, "346436439", "INVALID", nil, base.Add(time.Hour))
	insert(alice, "18", "PROCESSING", nil, base.Add(-time.Hour))
	insert(bob, "26", "NEW", nil, base.Add(3*time.Hour))

	orders, err := s.OrdersByUser(ctx, alice)
	require.NoError(t, err)

	numbers := make([]string, len(orders))
	for i, o := range orders {
		numbers[i] = o.Number

		assert.Equal(t, alice, o.UserID)
	}

	assert.Equal(t, []string{"9278923470", "346436439", "2377225624", "12345678903", "18"}, numbers,
		"от новых к старым; при равном времени — сначала добавленный позже; чужих заказов нет")

	require.NotNil(t, orders[0].Accrual)
	assert.Equal(t, model.Money(72998), *orders[0].Accrual, "дробное начисление читается без потери копеек")
	assert.Equal(t, model.OrderProcessed, orders[0].Status)
	assert.True(t, orders[0].UploadedAt.Equal(base.Add(2*time.Hour)))

	assert.Equal(t, model.OrderInvalid, orders[1].Status)
	assert.Nil(t, orders[1].Accrual, "NULL в базе — начисления нет")

	require.NotNil(t, orders[2].Accrual, "нулевое начисление — не то же, что его отсутствие")
	assert.Equal(t, model.Money(0), *orders[2].Accrual)

	assert.Equal(t, model.OrderNew, orders[3].Status)
	assert.Equal(t, model.OrderProcessing, orders[4].Status)

	theirs, err := s.OrdersByUser(ctx, bob)
	require.NoError(t, err)
	require.Len(t, theirs, 1)
	assert.Equal(t, "26", theirs[0].Number)
}

func TestOrdersByUserEmpty(t *testing.T) {
	s := newTestStorage(t)
	ctx := testContext(t)
	alice := model.UserID(addUser(t, s, "alice"))

	orders, err := s.OrdersByUser(ctx, alice)
	require.NoError(t, err)
	assert.Empty(t, orders)

	orders, err = s.OrdersByUser(ctx, missingUser)
	require.NoError(t, err)
	assert.Empty(t, orders, "неизвестный пользователь — пустой список, не ошибка")
}

func TestOrdersByUserAfterAddOrder(t *testing.T) {
	s := newTestStorage(t)
	ctx := testContext(t)
	alice := model.UserID(addUser(t, s, "alice"))

	require.NoError(t, s.AddOrder(ctx, alice, "12345678903"))
	require.NoError(t, s.AddOrder(ctx, alice, "9278923470"))

	orders, err := s.OrdersByUser(ctx, alice)
	require.NoError(t, err)
	require.Len(t, orders, 2)

	assert.Equal(t, "9278923470", orders[0].Number, "последний загруженный — первый")
	assert.Equal(t, "12345678903", orders[1].Number)
	assert.Equal(t, model.OrderNew, orders[0].Status)
	assert.Nil(t, orders[0].Accrual)
	assert.WithinDuration(t, time.Now(), orders[0].UploadedAt, time.Minute)
}

func TestOrdersByUserOnCancelledContext(t *testing.T) {
	s := newTestStorage(t)
	alice := model.UserID(addUser(t, s, "alice"))

	ctx, cancel := context.WithCancel(testContext(t))
	cancel()

	_, err := s.OrdersByUser(ctx, alice)
	require.Error(t, err)
}
