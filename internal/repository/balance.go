package repository

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"

	"github.com/Kusaykin/go-musthave-diploma-tpl/internal/model"
)

func (s *Storage) Balance(ctx context.Context, userID model.UserID) (model.Balance, error) {
	var current, withdrawn string

	err := s.pool.QueryRow(ctx,
		`SELECT current::text, withdrawn::text FROM balances WHERE user_id = $1::uuid`,
		string(userID)).Scan(&current, &withdrawn)
	if errors.Is(err, pgx.ErrNoRows) {
		return model.Balance{}, model.ErrUserNotFound
	}

	if err != nil {
		return model.Balance{}, fmt.Errorf("balance: query: %w", err)
	}

	var balance model.Balance

	if balance.Current, err = model.ParseMoney(current); err != nil {
		return model.Balance{}, fmt.Errorf("balance: current: %w", err)
	}

	if balance.Withdrawn, err = model.ParseMoney(withdrawn); err != nil {
		return model.Balance{}, fmt.Errorf("balance: withdrawn: %w", err)
	}

	return balance, nil
}
