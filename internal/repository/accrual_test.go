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

func amount(v model.Money) *model.Money {
	return &v
}

type orderRow struct {
	status    string
	accrual   *string
	checkedAt *time.Time
}

func readOrder(t *testing.T, s *Storage, number string) orderRow {
	t.Helper()

	var row orderRow

	err := s.pool.QueryRow(testContext(t),
		`SELECT status, accrual::text, checked_at FROM orders WHERE number = $1`, number).
		Scan(&row.status, &row.accrual, &row.checkedAt)
	require.NoError(t, err)

	return row
}

func setOrder(t *testing.T, s *Storage, number, status string, checkedAt *time.Time) {
	t.Helper()

	_, err := s.pool.Exec(testContext(t),
		`UPDATE orders SET status = $2, checked_at = $3 WHERE number = $1`, number, status, checkedAt)
	require.NoError(t, err)
}

func TestPendingOrders(t *testing.T) {
	s := newTestStorage(t)
	ctx := testContext(t)
	alice := model.UserID(addUser(t, s, "alice"))

	for _, n := range []string{"12345678903", "9278923470", "2377225624", "346436439", "18", "26"} {
		require.NoError(t, s.AddOrder(ctx, alice, n))
	}

	old := time.Now().Add(-time.Hour)
	recent := time.Now().Add(-time.Minute)

	setOrder(t, s, "12345678903", "PROCESSING", &recent)
	setOrder(t, s, "9278923470", "NEW", &old)
	setOrder(t, s, "346436439", "INVALID", &old)
	setOrder(t, s, "18", "PROCESSED", nil)

	numbers, err := s.PendingOrders(ctx, 100)
	require.NoError(t, err)
	assert.Equal(t, []string{"2377225624", "26", "9278923470", "12345678903"}, numbers,
		"сначала ни разу не проверенные, затем давно не проверявшиеся; завершённых нет")

	numbers, err = s.PendingOrders(ctx, 2)
	require.NoError(t, err)
	assert.Equal(t, []string{"2377225624", "26"}, numbers, "limit ограничивает пачку")
}

func TestPendingOrdersEmpty(t *testing.T) {
	s := newTestStorage(t)

	numbers, err := s.PendingOrders(testContext(t), 10)

	require.NoError(t, err)
	assert.Empty(t, numbers)
}

func TestTouchOrder(t *testing.T) {
	s := newTestStorage(t)
	ctx := testContext(t)
	alice := model.UserID(addUser(t, s, "alice"))

	require.NoError(t, s.AddOrder(ctx, alice, "12345678903"))
	require.NoError(t, s.AddOrder(ctx, alice, "9278923470"))
	require.Nil(t, readOrder(t, s, "12345678903").checkedAt)

	require.NoError(t, s.TouchOrder(ctx, "12345678903"))

	row := readOrder(t, s, "12345678903")
	assert.Equal(t, "NEW", row.status, "статус не меняется")
	require.NotNil(t, row.checkedAt)
	assert.WithinDuration(t, time.Now(), *row.checkedAt, time.Minute)

	numbers, err := s.PendingOrders(ctx, 10)
	require.NoError(t, err)
	assert.Equal(t, []string{"9278923470", "12345678903"}, numbers, "проверенный заказ уходит в конец очереди")

	require.NoError(t, s.TouchOrder(ctx, "404"), "неизвестный номер — не ошибка")
}

func TestUpdateOrderStatus(t *testing.T) {
	s := newTestStorage(t)
	ctx := testContext(t)
	alice := model.UserID(addUser(t, s, "alice"))

	require.NoError(t, s.AddOrder(ctx, alice, "12345678903"))

	require.NoError(t, s.UpdateOrderStatus(ctx, "12345678903", model.OrderProcessing))

	row := readOrder(t, s, "12345678903")
	assert.Equal(t, "PROCESSING", row.status)
	assert.NotNil(t, row.checkedAt)

	require.NoError(t, s.UpdateOrderStatus(ctx, "12345678903", model.OrderInvalid))
	assert.Equal(t, "INVALID", readOrder(t, s, "12345678903").status)

	require.NoError(t, s.UpdateOrderStatus(ctx, "12345678903", model.OrderProcessing))
	assert.Equal(t, "INVALID", readOrder(t, s, "12345678903").status, "конечный статус не меняется")
}

func TestUpdateOrderStatusRejectsOtherStatuses(t *testing.T) {
	s := newTestStorage(t)
	ctx := testContext(t)
	alice := model.UserID(addUser(t, s, "alice"))

	require.NoError(t, s.AddOrder(ctx, alice, "12345678903"))

	for _, status := range []model.OrderStatus{model.OrderNew, model.OrderProcessed, "REGISTERED", ""} {
		require.ErrorIs(t, s.UpdateOrderStatus(ctx, "12345678903", status), errNotPendingStatus)
	}

	assert.Equal(t, "NEW", readOrder(t, s, "12345678903").status)
}

func TestApplyAccrual(t *testing.T) {
	s := newTestStorage(t)
	ctx := testContext(t)
	alice := model.UserID(addUser(t, s, "alice"))
	bob := model.UserID(addUser(t, s, "bob"))

	require.NoError(t, s.AddOrder(ctx, alice, "12345678903"))
	require.NoError(t, s.AddOrder(ctx, alice, "9278923470"))

	require.NoError(t, s.ApplyAccrual(ctx, "12345678903", amount(72998)))

	row := readOrder(t, s, "12345678903")
	assert.Equal(t, "PROCESSED", row.status)
	require.NotNil(t, row.accrual)
	assert.Equal(t, "729.98", *row.accrual, "дробная сумма сохраняется точно")
	assert.NotNil(t, row.checkedAt)

	balance, err := s.Balance(ctx, alice)
	require.NoError(t, err)
	assert.Equal(t, model.Balance{Current: 72998}, balance)

	require.NoError(t, s.ApplyAccrual(ctx, "12345678903", amount(72998)), "повторный вызов — не ошибка")
	require.NoError(t, s.ApplyAccrual(ctx, "12345678903", amount(100)))

	balance, err = s.Balance(ctx, alice)
	require.NoError(t, err)
	assert.Equal(t, model.Balance{Current: 72998}, balance, "повторное начисление баланс не меняет")
	assert.Equal(t, "729.98", *readOrder(t, s, "12345678903").accrual)

	require.NoError(t, s.ApplyAccrual(ctx, "9278923470", amount(2)))

	balance, err = s.Balance(ctx, alice)
	require.NoError(t, err)
	assert.Equal(t, model.Balance{Current: 73000}, balance, "начисления по разным заказам складываются")

	balance, err = s.Balance(ctx, bob)
	require.NoError(t, err)
	assert.Equal(t, model.Balance{}, balance, "чужой баланс не затронут")

	orders, err := s.OrdersByUser(ctx, alice)
	require.NoError(t, err)
	require.Len(t, orders, 2)
	require.NotNil(t, orders[1].Accrual)
	assert.Equal(t, model.Money(72998), *orders[1].Accrual)

	numbers, err := s.PendingOrders(ctx, 10)
	require.NoError(t, err)
	assert.Empty(t, numbers, "завершённые заказы больше не опрашиваются")
}

func TestApplyAccrualZero(t *testing.T) {
	s := newTestStorage(t)
	ctx := testContext(t)
	alice := model.UserID(addUser(t, s, "alice"))

	require.NoError(t, s.AddOrder(ctx, alice, "12345678903"))
	require.NoError(t, s.ApplyAccrual(ctx, "12345678903", amount(0)))

	row := readOrder(t, s, "12345678903")
	assert.Equal(t, "PROCESSED", row.status)
	require.NotNil(t, row.accrual)
	assert.Equal(t, "0.00", *row.accrual)
}

func TestApplyAccrualWithoutSum(t *testing.T) {
	s := newTestStorage(t)
	ctx := testContext(t)
	alice := model.UserID(addUser(t, s, "alice"))

	require.NoError(t, s.AddOrder(ctx, alice, "12345678903"))
	setBalance(t, s, alice, "10.50", "0")

	require.NoError(t, s.ApplyAccrual(ctx, "12345678903", nil))

	row := readOrder(t, s, "12345678903")
	assert.Equal(t, "PROCESSED", row.status)
	assert.Nil(t, row.accrual, "начисления нет — в базе NULL, а не ноль")
	assert.NotNil(t, row.checkedAt)

	balance, err := s.Balance(ctx, alice)
	require.NoError(t, err)
	assert.Equal(t, model.Balance{Current: 1050}, balance, "баланс не меняется")

	orders, err := s.OrdersByUser(ctx, alice)
	require.NoError(t, err)
	require.Len(t, orders, 1)
	assert.Nil(t, orders[0].Accrual)

	require.NoError(t, s.ApplyAccrual(ctx, "12345678903", amount(500)), "завершённый заказ не меняется")
	assert.Nil(t, readOrder(t, s, "12345678903").accrual)
}

func TestApplyAccrualWithoutSumAndBalanceRow(t *testing.T) {
	s := newTestStorage(t)
	ctx := testContext(t)
	alice := model.UserID(addUser(t, s, "alice"))

	require.NoError(t, s.AddOrder(ctx, alice, "12345678903"))

	_, err := s.pool.Exec(ctx, `DELETE FROM balances WHERE user_id = $1::uuid`, string(alice))
	require.NoError(t, err)

	require.NoError(t, s.ApplyAccrual(ctx, "12345678903", nil), "без начисления баланс не нужен")
	assert.Equal(t, "PROCESSED", readOrder(t, s, "12345678903").status)
}

func TestApplyAccrualSkipsFinalAndUnknownOrders(t *testing.T) {
	s := newTestStorage(t)
	ctx := testContext(t)
	alice := model.UserID(addUser(t, s, "alice"))

	require.NoError(t, s.AddOrder(ctx, alice, "12345678903"))
	require.NoError(t, s.UpdateOrderStatus(ctx, "12345678903", model.OrderInvalid))

	require.NoError(t, s.ApplyAccrual(ctx, "12345678903", amount(500)))
	require.NoError(t, s.ApplyAccrual(ctx, "404", amount(500)))

	assert.Equal(t, "INVALID", readOrder(t, s, "12345678903").status)

	balance, err := s.Balance(ctx, alice)
	require.NoError(t, err)
	assert.Equal(t, model.Balance{}, balance)
}

func TestApplyAccrualWithoutBalanceRow(t *testing.T) {
	s := newTestStorage(t)
	ctx := testContext(t)
	alice := model.UserID(addUser(t, s, "alice"))

	require.NoError(t, s.AddOrder(ctx, alice, "12345678903"))

	_, err := s.pool.Exec(ctx, `DELETE FROM balances WHERE user_id = $1::uuid`, string(alice))
	require.NoError(t, err)

	err = s.ApplyAccrual(ctx, "12345678903", amount(500))
	require.ErrorIs(t, err, model.ErrUserNotFound)

	row := readOrder(t, s, "12345678903")
	assert.Equal(t, "NEW", row.status, "транзакция откатилась: заказ остался незавершённым")
	assert.Nil(t, row.accrual)
}

func TestApplyAccrualConcurrent(t *testing.T) {
	s := newTestStorage(t)
	ctx := testContext(t)
	alice := model.UserID(addUser(t, s, "alice"))

	require.NoError(t, s.AddOrder(ctx, alice, "12345678903"))

	const attempts = 8

	errs := make([]error, attempts)

	var wg sync.WaitGroup

	for i := range errs {
		wg.Go(func() { errs[i] = s.ApplyAccrual(ctx, "12345678903", amount(10050)) })
	}

	wg.Wait()

	for _, err := range errs {
		require.NoError(t, err)
	}

	balance, err := s.Balance(ctx, alice)
	require.NoError(t, err)
	assert.Equal(t, model.Balance{Current: 10050}, balance, "начислено ровно один раз")
}

func TestAccrualQueriesOnCancelledContext(t *testing.T) {
	s := newTestStorage(t)
	alice := model.UserID(addUser(t, s, "alice"))

	require.NoError(t, s.AddOrder(testContext(t), alice, "12345678903"))

	ctx, cancel := context.WithCancel(testContext(t))
	cancel()

	_, err := s.PendingOrders(ctx, 10)
	require.Error(t, err)
	require.Error(t, s.TouchOrder(ctx, "12345678903"))
	require.Error(t, s.UpdateOrderStatus(ctx, "12345678903", model.OrderProcessing))
	require.Error(t, s.ApplyAccrual(ctx, "12345678903", amount(100)))

	assert.Equal(t, "NEW", readOrder(t, s, "12345678903").status)
}
