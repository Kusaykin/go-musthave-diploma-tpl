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
	mu     sync.Mutex
	users  map[string]model.User
	orders []model.Order
}

func (m *memoryStore) Balance(_ context.Context, userID model.UserID) (model.Balance, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	for _, u := range m.users {
		if u.ID == userID {
			return model.Balance{}, nil
		}
	}

	return model.Balance{}, model.ErrUserNotFound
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

	id := model.UserID(fmt.Sprintf("00000000-0000-4000-8000-%012d", len(m.users)+1))
	m.users[login] = model.User{ID: id, Login: login, PasswordHash: hash}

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
