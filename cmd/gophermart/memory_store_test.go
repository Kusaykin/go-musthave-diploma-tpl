package main

import (
	"context"
	"fmt"
	"sync"

	"github.com/Kusaykin/go-musthave-diploma-tpl/internal/model"
)

type memoryStore struct {
	mu     sync.Mutex
	users  map[string]model.User
	orders map[string]model.UserID
}

func (m *memoryStore) AddOrder(_ context.Context, userID model.UserID, number string) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	owner, ok := m.orders[number]

	switch {
	case !ok:
		if m.orders == nil {
			m.orders = map[string]model.UserID{}
		}

		m.orders[number] = userID

		return nil
	case owner == userID:
		return model.ErrOrderOwnedByUser
	default:
		return model.ErrOrderOwnedByAnother
	}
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
