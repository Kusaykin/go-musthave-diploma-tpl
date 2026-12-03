package repository

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"

	"github.com/Kusaykin/go-musthave-diploma-tpl/internal/model"
)

var errNotPendingStatus = errors.New("status must be PROCESSING or INVALID")

func (s *Storage) PendingOrders(ctx context.Context, limit int) ([]string, error) {
	rows, err := s.pool.Query(ctx,
		`SELECT number
		   FROM orders
		  WHERE status IN ('NEW', 'PROCESSING')
		  ORDER BY checked_at NULLS FIRST, id
		  LIMIT $1`,
		limit)
	if err != nil {
		return nil, fmt.Errorf("pending orders: query: %w", err)
	}

	numbers, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return nil, fmt.Errorf("pending orders: rows: %w", err)
	}

	return numbers, nil
}

func (s *Storage) TouchOrder(ctx context.Context, number string) error {
	_, err := s.pool.Exec(ctx,
		`UPDATE orders SET checked_at = now()
		  WHERE number = $1 AND status IN ('NEW', 'PROCESSING')`,
		number)
	if err != nil {
		return fmt.Errorf("touch order: %w", err)
	}

	return nil
}

func (s *Storage) UpdateOrderStatus(ctx context.Context, number string, status model.OrderStatus) error {
	if status != model.OrderProcessing && status != model.OrderInvalid {
		return fmt.Errorf("update order status: %w", errNotPendingStatus)
	}

	_, err := s.pool.Exec(ctx,
		`UPDATE orders SET status = $2, checked_at = now()
		  WHERE number = $1 AND status IN ('NEW', 'PROCESSING')`,
		number, string(status))
	if err != nil {
		return fmt.Errorf("update order status: %w", err)
	}

	return nil
}

func (s *Storage) ApplyAccrual(ctx context.Context, number string, accrual *model.Money) error {
	var sum *string

	if accrual != nil {
		v := accrual.String()
		sum = &v
	}

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("apply accrual: begin: %w", err)
	}
	defer tx.Rollback(ctx)

	var userID string

	err = tx.QueryRow(ctx,
		`UPDATE orders SET status = 'PROCESSED', accrual = $2::numeric, checked_at = now()
		  WHERE number = $1 AND status IN ('NEW', 'PROCESSING')
		RETURNING user_id::text`,
		number, sum).Scan(&userID)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil
	}

	if err != nil {
		return fmt.Errorf("apply accrual: update order: %w", err)
	}

	if sum != nil {
		tag, err := tx.Exec(ctx,
			`UPDATE balances SET current = current + $2::numeric WHERE user_id = $1::uuid`,
			userID, sum)
		if err != nil {
			return fmt.Errorf("apply accrual: update balance: %w", err)
		}

		if tag.RowsAffected() != 1 {
			return fmt.Errorf("apply accrual: balance of order owner: %w", model.ErrUserNotFound)
		}
	}

	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("apply accrual: commit: %w", err)
	}

	return nil
}
