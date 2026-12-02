package service

import (
	"context"

	"github.com/Kusaykin/go-musthave-diploma-tpl/internal/model"
)

type BalanceStore interface {
	Balance(ctx context.Context, userID model.UserID) (model.Balance, error)
}

type Balances struct {
	store BalanceStore
}

func NewBalances(store BalanceStore) *Balances {
	return &Balances{store: store}
}

func (s *Balances) Get(ctx context.Context, userID model.UserID) (model.Balance, error) {
	balance, err := s.store.Balance(ctx, userID)
	if err != nil {
		return model.Balance{}, wrapUnlessDomain("get balance", err, model.ErrUserNotFound)
	}

	return balance, nil
}
