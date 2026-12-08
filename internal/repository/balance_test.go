package repository

import (
	"context"
	"fmt"
	"sync"
	"testing"
	"time"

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

type withdrawalRow struct {
	owner string
	order string
	sum   string
}

func readWithdrawals(t *testing.T, s *Storage) []withdrawalRow {
	t.Helper()

	rows, err := s.pool.Query(testContext(t),
		`SELECT user_id::text, order_number, sum::text FROM withdrawals ORDER BY id`)
	require.NoError(t, err)

	defer rows.Close()

	var result []withdrawalRow

	for rows.Next() {
		var row withdrawalRow

		require.NoError(t, rows.Scan(&row.owner, &row.order, &row.sum))

		result = append(result, row)
	}

	require.NoError(t, rows.Err())

	return result
}

func TestWithdraw(t *testing.T) {
	s := newTestStorage(t)
	ctx := testContext(t)
	alice := model.UserID(addUser(t, s, "alice"))
	bob := model.UserID(addUser(t, s, "bob"))

	setBalance(t, s, alice, "1000.50", "42")
	setBalance(t, s, bob, "10", "0")

	require.NoError(t, s.Withdraw(ctx, alice, "2377225624", 75100))

	balance, err := s.Balance(ctx, alice)
	require.NoError(t, err)
	assert.Equal(t, model.Balance{Current: 24950, Withdrawn: 79300}, balance)

	require.NoError(t, s.Withdraw(ctx, alice, "12345678903", 1), "одна копейка")

	balance, err = s.Balance(ctx, alice)
	require.NoError(t, err)
	assert.Equal(t, model.Balance{Current: 24949, Withdrawn: 79301}, balance)

	balance, err = s.Balance(ctx, bob)
	require.NoError(t, err)
	assert.Equal(t, model.Balance{Current: 1000}, balance, "чужой баланс не затронут")

	assert.Equal(t, []withdrawalRow{
		{string(alice), "2377225624", "751.00"},
		{string(alice), "12345678903", "0.01"},
	}, readWithdrawals(t, s))
}

func TestWithdrawWholeBalance(t *testing.T) {
	s := newTestStorage(t)
	ctx := testContext(t)
	alice := model.UserID(addUser(t, s, "alice"))

	setBalance(t, s, alice, "729.98", "0")

	require.NoError(t, s.Withdraw(ctx, alice, "2377225624", 72998))

	balance, err := s.Balance(ctx, alice)
	require.NoError(t, err)
	assert.Equal(t, model.Balance{Current: 0, Withdrawn: 72998}, balance)
}

func TestWithdrawInsufficientFunds(t *testing.T) {
	s := newTestStorage(t)
	ctx := testContext(t)
	alice := model.UserID(addUser(t, s, "alice"))

	setBalance(t, s, alice, "100", "5")

	require.ErrorIs(t, s.Withdraw(ctx, alice, "2377225624", 10001), model.ErrInsufficientFunds)

	balance, err := s.Balance(ctx, alice)
	require.NoError(t, err)
	assert.Equal(t, model.Balance{Current: 10000, Withdrawn: 500}, balance, "баланс не изменился")
	assert.Empty(t, readWithdrawals(t, s), "списание не записано")
}

func TestWithdrawFromEmptyBalance(t *testing.T) {
	s := newTestStorage(t)
	ctx := testContext(t)
	alice := model.UserID(addUser(t, s, "alice"))

	require.ErrorIs(t, s.Withdraw(ctx, alice, "2377225624", 1), model.ErrInsufficientFunds)
	assert.Empty(t, readWithdrawals(t, s))
}

func TestWithdrawUnknownUser(t *testing.T) {
	s := newTestStorage(t)

	err := s.Withdraw(testContext(t), missingUser, "2377225624", 100)

	require.ErrorIs(t, err, model.ErrUserNotFound)
	assert.Empty(t, readWithdrawals(t, s))
}

func TestWithdrawRepeatedOrder(t *testing.T) {
	s := newTestStorage(t)
	ctx := testContext(t)
	alice := model.UserID(addUser(t, s, "alice"))
	bob := model.UserID(addUser(t, s, "bob"))

	setBalance(t, s, alice, "1000", "0")
	setBalance(t, s, bob, "1000", "0")

	require.NoError(t, s.Withdraw(ctx, alice, "2377225624", 10000))

	require.ErrorIs(t, s.Withdraw(ctx, alice, "2377225624", 10000), model.ErrWithdrawalExists)
	require.ErrorIs(t, s.Withdraw(ctx, bob, "2377225624", 10000), model.ErrWithdrawalExists)

	balance, err := s.Balance(ctx, alice)
	require.NoError(t, err)
	assert.Equal(t, model.Balance{Current: 90000, Withdrawn: 10000}, balance, "повтор откатился: списано один раз")

	balance, err = s.Balance(ctx, bob)
	require.NoError(t, err)
	assert.Equal(t, model.Balance{Current: 100000}, balance, "транзакция откатилась: баланс не изменился")

	assert.Len(t, readWithdrawals(t, s), 1)
}

func TestWithdrawRepeatedOrderWithoutFunds(t *testing.T) {
	s := newTestStorage(t)
	ctx := testContext(t)
	alice := model.UserID(addUser(t, s, "alice"))

	setBalance(t, s, alice, "100", "0")

	require.NoError(t, s.Withdraw(ctx, alice, "2377225624", 10000))

	require.ErrorIs(t, s.Withdraw(ctx, alice, "2377225624", 10000), model.ErrWithdrawalExists,
		"повтор номера важнее нехватки средств")

	balance, err := s.Balance(ctx, alice)
	require.NoError(t, err)
	assert.Equal(t, model.Balance{Current: 0, Withdrawn: 10000}, balance)
	assert.Len(t, readWithdrawals(t, s), 1)
}

func TestWithdrawWithoutBalanceRow(t *testing.T) {
	s := newTestStorage(t)
	ctx := testContext(t)
	alice := model.UserID(addUser(t, s, "alice"))

	_, err := s.pool.Exec(ctx, `DELETE FROM balances WHERE user_id = $1::uuid`, string(alice))
	require.NoError(t, err)

	require.ErrorIs(t, s.Withdraw(ctx, alice, "2377225624", 100), model.ErrUserNotFound)
	assert.Empty(t, readWithdrawals(t, s), "до вставки дело не дошло")
}

func TestWithdrawOrderUploadedForAccrual(t *testing.T) {
	s := newTestStorage(t)
	ctx := testContext(t)
	alice := model.UserID(addUser(t, s, "alice"))

	setBalance(t, s, alice, "1000", "0")
	require.NoError(t, s.AddOrder(ctx, alice, "2377225624"))

	require.NoError(t, s.Withdraw(ctx, alice, "2377225624", 10000),
		"номер, загруженный как заказ на начисление, списанию не мешает")
}

func TestWithdrawConcurrent(t *testing.T) {
	s := newTestStorage(t)
	ctx := testContext(t)
	alice := model.UserID(addUser(t, s, "alice"))

	setBalance(t, s, alice, "100", "0")

	const attempts = 20

	errs := make([]error, attempts)

	var wg sync.WaitGroup

	for i := range errs {
		wg.Go(func() { errs[i] = s.Withdraw(ctx, alice, fmt.Sprintf("9%09d", i), 1000) })
	}

	wg.Wait()

	succeeded := 0

	for _, err := range errs {
		if err == nil {
			succeeded++
			continue
		}

		assert.ErrorIs(t, err, model.ErrInsufficientFunds)
	}

	assert.Equal(t, 10, succeeded, "успешных списаний ровно на сумму баланса")

	balance, err := s.Balance(ctx, alice)
	require.NoError(t, err)
	assert.Equal(t, model.Balance{Current: 0, Withdrawn: 10000}, balance)
	assert.Len(t, readWithdrawals(t, s), 10)
}

func TestWithdrawConcurrentSameOrder(t *testing.T) {
	s := newTestStorage(t)
	ctx := testContext(t)
	alice := model.UserID(addUser(t, s, "alice"))

	setBalance(t, s, alice, "1000", "0")

	const attempts = 8

	errs := make([]error, attempts)

	var wg sync.WaitGroup

	for i := range errs {
		wg.Go(func() { errs[i] = s.Withdraw(ctx, alice, "2377225624", 1000) })
	}

	wg.Wait()

	succeeded := 0

	for _, err := range errs {
		if err == nil {
			succeeded++
			continue
		}

		assert.ErrorIs(t, err, model.ErrWithdrawalExists)
	}

	assert.Equal(t, 1, succeeded, "на один номер — одно списание")

	balance, err := s.Balance(ctx, alice)
	require.NoError(t, err)
	assert.Equal(t, model.Balance{Current: 99000, Withdrawn: 1000}, balance)
}

func TestWithdrawOnCancelledContext(t *testing.T) {
	s := newTestStorage(t)
	alice := model.UserID(addUser(t, s, "alice"))

	setBalance(t, s, alice, "100", "0")

	ctx, cancel := context.WithCancel(testContext(t))
	cancel()

	err := s.Withdraw(ctx, alice, "2377225624", 100)

	require.Error(t, err)
	assert.NotErrorIs(t, err, model.ErrInsufficientFunds)
	assert.NotErrorIs(t, err, model.ErrWithdrawalExists)
}

func TestWithdrawalsByUser(t *testing.T) {
	s := newTestStorage(t)
	ctx := testContext(t)
	alice := model.UserID(addUser(t, s, "alice"))
	bob := model.UserID(addUser(t, s, "bob"))

	base := time.Date(2020, 12, 9, 12, 0, 0, 0, time.UTC)

	insert := func(owner model.UserID, order, sum string, processedAt time.Time) {
		t.Helper()

		_, err := s.pool.Exec(ctx,
			`INSERT INTO withdrawals (user_id, order_number, sum, processed_at)
			 VALUES ($1::uuid, $2, $3::numeric, $4)`,
			string(owner), order, sum, processedAt)
		require.NoError(t, err)
	}

	insert(alice, "2377225624", "500", base)
	insert(alice, "12345678903", "729.98", base.Add(2*time.Hour))
	insert(alice, "9278923470", "0.01", base.Add(time.Hour))
	insert(alice, "346436439", "42", base.Add(time.Hour))
	insert(bob, "18", "10", base.Add(3*time.Hour))

	withdrawals, err := s.WithdrawalsByUser(ctx, alice)
	require.NoError(t, err)
	require.Len(t, withdrawals, 4, "чужих списаний нет")

	orders := make([]string, len(withdrawals))
	for i, w := range withdrawals {
		orders[i] = w.Order
	}

	assert.Equal(t, []string{"12345678903", "346436439", "9278923470", "2377225624"}, orders,
		"от новых к старым; при равном времени — сначала добавленное позже")

	assert.Equal(t, model.Money(72998), withdrawals[0].Sum, "дробная сумма читается без потери копеек")
	assert.True(t, withdrawals[0].ProcessedAt.Equal(base.Add(2*time.Hour)))
	assert.Equal(t, model.Money(1), withdrawals[2].Sum)
	assert.Equal(t, model.Money(50000), withdrawals[3].Sum)

	theirs, err := s.WithdrawalsByUser(ctx, bob)
	require.NoError(t, err)
	require.Len(t, theirs, 1)
	assert.Equal(t, "18", theirs[0].Order)
}

func TestWithdrawalsByUserEmpty(t *testing.T) {
	s := newTestStorage(t)
	ctx := testContext(t)
	alice := model.UserID(addUser(t, s, "alice"))

	withdrawals, err := s.WithdrawalsByUser(ctx, alice)
	require.NoError(t, err)
	assert.Empty(t, withdrawals)

	withdrawals, err = s.WithdrawalsByUser(ctx, missingUser)
	require.NoError(t, err)
	assert.Empty(t, withdrawals, "неизвестный пользователь — пустой список, не ошибка")
}

func TestWithdrawalsByUserAfterWithdraw(t *testing.T) {
	s := newTestStorage(t)
	ctx := testContext(t)
	alice := model.UserID(addUser(t, s, "alice"))

	setBalance(t, s, alice, "1000", "0")

	require.NoError(t, s.Withdraw(ctx, alice, "2377225624", 70000))
	require.NoError(t, s.Withdraw(ctx, alice, "12345678903", 2998))
	require.ErrorIs(t, s.Withdraw(ctx, alice, "9278923470", 99999), model.ErrInsufficientFunds)

	withdrawals, err := s.WithdrawalsByUser(ctx, alice)
	require.NoError(t, err)
	require.Len(t, withdrawals, 2, "неудавшееся списание в историю не попадает")

	assert.Equal(t, "12345678903", withdrawals[0].Order, "последнее списание — первое")
	assert.Equal(t, model.Money(2998), withdrawals[0].Sum)
	assert.Equal(t, "2377225624", withdrawals[1].Order)
	assert.Equal(t, model.Money(70000), withdrawals[1].Sum)
	assert.WithinDuration(t, time.Now(), withdrawals[0].ProcessedAt, time.Minute)
}

func TestWithdrawalsByUserOnCancelledContext(t *testing.T) {
	s := newTestStorage(t)
	alice := model.UserID(addUser(t, s, "alice"))

	ctx, cancel := context.WithCancel(testContext(t))
	cancel()

	_, err := s.WithdrawalsByUser(ctx, alice)
	require.Error(t, err)
}
