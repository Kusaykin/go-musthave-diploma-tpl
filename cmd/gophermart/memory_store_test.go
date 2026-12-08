package main

import (
	"context"
	"fmt"
	"slices"
	"sync"
	"time"

	"github.com/Kusaykin/go-musthave-diploma-tpl/internal/model"
)

type memoryStore struct {
	mu       sync.Mutex
	users    map[string]model.User
	orders   []model.Order
	balances map[model.UserID]model.Balance
	spent    map[string]bool
	history  map[model.UserID][]model.Withdrawal
}

func (m *memoryStore) WithdrawalsByUser(_ context.Context, userID model.UserID) ([]model.Withdrawal, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	list := slices.Clone(m.history[userID])
	slices.Reverse(list)

	return list, nil
}

func (m *memoryStore) credit(login string, sum model.Money) {
	m.mu.Lock()
	defer m.mu.Unlock()

	id := m.users[login].ID

	b, ok := m.balances[id]
	if !ok {
		panic(fmt.Sprintf("memoryStore.credit: нет записи баланса для %q", login))
	}

	b.Current += sum
	m.balances[id] = b
}

func (m *memoryStore) Withdraw(_ context.Context, userID model.UserID, order string, sum model.Money) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	if m.spent[order] {
		return model.ErrWithdrawalExists
	}

	b, ok := m.balances[userID]
	if !ok {
		return model.ErrUserNotFound
	}

	if b.Current < sum {
		return model.ErrInsufficientFunds
	}

	if m.spent == nil {
		m.spent = map[string]bool{}
	}

	if m.history == nil {
		m.history = map[model.UserID][]model.Withdrawal{}
	}

	m.spent[order] = true
	m.history[userID] = append(m.history[userID], model.Withdrawal{Order: order, Sum: sum, ProcessedAt: time.Now()})
	b.Current -= sum
	b.Withdrawn += sum
	m.balances[userID] = b

	return nil
}

func (m *memoryStore) Balance(_ context.Context, userID model.UserID) (model.Balance, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	b, ok := m.balances[userID]
	if !ok {
		return model.Balance{}, model.ErrUserNotFound
	}

	return b, nil
}

func (m *memoryStore) OrdersByUser(_ context.Context, userID model.UserID) ([]model.Order, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	var orders []model.Order

	for _, o := range slices.Backward(m.orders) {
		if o.UserID == userID {
			orders = append(orders, o)
		}
	}

	return orders, nil
}

func (m *memoryStore) AddOrder(_ context.Context, userID model.UserID, number string) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	for _, o := range m.orders {
		if o.Number != number {
			continue
		}

		if o.UserID == userID {
			return model.ErrOrderOwnedByUser
		}

		return model.ErrOrderOwnedByAnother
	}

	m.orders = append(m.orders, model.Order{
		Number:     number,
		UserID:     userID,
		Status:     model.OrderNew,
		UploadedAt: time.Now(),
	})

	return nil
}

func (m *memoryStore) CreateUser(_ context.Context, login, hash string) (model.UserID, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	if _, ok := m.users[login]; ok {
		return "", model.ErrLoginTaken
	}

	if m.users == nil {
		m.users = map[string]model.User{}
	}

	if m.balances == nil {
		m.balances = map[model.UserID]model.Balance{}
	}

	id := model.UserID(fmt.Sprintf("00000000-0000-4000-8000-%012d", len(m.users)+1))
	m.users[login] = model.User{ID: id, Login: login, PasswordHash: hash}
	m.balances[id] = model.Balance{}

	return id, nil
}

func (m *memoryStore) UserByLogin(_ context.Context, login string) (model.User, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	user, ok := m.users[login]
	if !ok {
		return model.User{}, model.ErrUserNotFound
	}

	return user, nil
}
