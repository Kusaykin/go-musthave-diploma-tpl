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
