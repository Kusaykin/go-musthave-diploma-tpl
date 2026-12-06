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

func (s *Storage) Withdraw(ctx context.Context, userID model.UserID, order string, sum model.Money) error {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("withdraw: begin: %w", err)
	}
	defer tx.Rollback(ctx)

	// Строка баланса блокируется до конца транзакции: другие списания и начисления этого
	// пользователя ждут здесь, поэтому результат сравнения остаётся верным до самого UPDATE.
	var enough bool

	err = tx.QueryRow(ctx,
		`SELECT current >= $2::numeric FROM balances WHERE user_id = $1::uuid FOR UPDATE`,
		string(userID), sum.String()).Scan(&enough)
	if errors.Is(err, pgx.ErrNoRows) {
		return model.ErrUserNotFound
	}

	if err != nil {
		return fmt.Errorf("withdraw: lock balance: %w", err)
	}

	_, err = tx.Exec(ctx,
		`INSERT INTO withdrawals (user_id, order_number, sum) VALUES ($1::uuid, $2, $3::numeric)`,
		string(userID), order, sum.String())
	if isUniqueViolation(err) {
		return model.ErrWithdrawalExists
	}

	if err != nil {
		return fmt.Errorf("withdraw: insert withdrawal: %w", err)
	}

	// Проверка средств намеренно стоит после вставки. Если клиент повторит уже прошедшее списание,
	// которое обнулило баланс, он получит ErrWithdrawalExists, а не ErrInsufficientFunds.
	if !enough {
		return model.ErrInsufficientFunds
	}

	_, err = tx.Exec(ctx,
		`UPDATE balances
		    SET current = current - $2::numeric, withdrawn = withdrawn + $2::numeric
		  WHERE user_id = $1::uuid`,
		string(userID), sum.String())
	if err != nil {
		return fmt.Errorf("withdraw: update balance: %w", err)
	}

	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("withdraw: commit: %w", err)
	}

	return nil
}

func (s *Storage) WithdrawalsByUser(ctx context.Context, userID model.UserID) ([]model.Withdrawal, error) {
	rows, err := s.pool.Query(ctx,
		`SELECT order_number, sum::text, processed_at
		   FROM withdrawals
		  WHERE user_id = $1::uuid
		  ORDER BY processed_at DESC, id DESC`,
		string(userID))
	if err != nil {
		return nil, fmt.Errorf("withdrawals by user: query: %w", err)
	}
	defer rows.Close()

	var withdrawals []model.Withdrawal

	for rows.Next() {
		var (
			withdrawal model.Withdrawal
			sum        string
		)

		if err := rows.Scan(&withdrawal.Order, &sum, &withdrawal.ProcessedAt); err != nil {
			return nil, fmt.Errorf("withdrawals by user: scan: %w", err)
		}

		if withdrawal.Sum, err = model.ParseMoney(sum); err != nil {
			return nil, fmt.Errorf("withdrawals by user: sum of order %s: %w", withdrawal.Order, err)
		}

		withdrawals = append(withdrawals, withdrawal)
	}

	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("withdrawals by user: rows: %w", err)
	}

	return withdrawals, nil
}
