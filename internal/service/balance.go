package service

import (
	"context"
	"fmt"

	"github.com/Kusaykin/go-musthave-diploma-tpl/internal/luhn"
	"github.com/Kusaykin/go-musthave-diploma-tpl/internal/model"
)

type BalanceStore interface {
	Balance(ctx context.Context, userID model.UserID) (model.Balance, error)
	Withdraw(ctx context.Context, userID model.UserID, order string, sum model.Money) error
	WithdrawalsByUser(ctx context.Context, userID model.UserID) ([]model.Withdrawal, error)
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

func (s *Balances) Withdraw(ctx context.Context, userID model.UserID, req model.WithdrawRequest) error {
	if req.Order == "" || req.Sum <= 0 {
		return model.ErrWithdrawalFormat
	}

	if len(req.Order) > maxOrderNumberLen || !luhn.Valid(req.Order) {
		return model.ErrInvalidOrderNumber
	}

	err := s.store.Withdraw(ctx, userID, req.Order, req.Sum)
	if err != nil {
		return wrapUnlessDomain("withdraw", err, model.ErrInsufficientFunds, model.ErrWithdrawalExists, model.ErrUserNotFound)
	}

	return nil
}

func (s *Balances) Withdrawals(ctx context.Context, userID model.UserID) ([]model.Withdrawal, error) {
	withdrawals, err := s.store.WithdrawalsByUser(ctx, userID)
	if err != nil {
		return nil, fmt.Errorf("list withdrawals: %w", err)
	}

	return withdrawals, nil
}
