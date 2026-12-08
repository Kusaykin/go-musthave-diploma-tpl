package repository

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgerrcode"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/Kusaykin/go-musthave-diploma-tpl/internal/model"
)

func (s *Storage) AddOrder(ctx context.Context, userID model.UserID, number string) error {
	var id int64

	err := s.pool.QueryRow(ctx,
		`INSERT INTO orders (number, user_id) VALUES ($1, $2::uuid)
		 ON CONFLICT (number) DO NOTHING
		 RETURNING id`,
		number, string(userID)).Scan(&id)
	if err == nil {
		return nil
	}

	if isForeignKeyViolation(err) {
		return model.ErrUserNotFound
	}

	if !errors.Is(err, pgx.ErrNoRows) {
		return fmt.Errorf("add order: insert: %w", err)
	}

	// Владельца ищем отдельным запросом, без транзакции. Это допустимо: заказы не удаляются,
	// а number и user_id не меняются, поэтому строка, вызвавшая конфликт, останется на месте.
	var owner string

	err = s.pool.QueryRow(ctx, `SELECT user_id::text FROM orders WHERE number = $1`, number).Scan(&owner)
	if err != nil {
		return fmt.Errorf("add order: find owner: %w", err)
	}

	if model.UserID(owner) == userID {
		return model.ErrOrderOwnedByUser
	}

	return model.ErrOrderOwnedByAnother
}

func isForeignKeyViolation(err error) bool {
	var pgErr *pgconn.PgError

	return errors.As(err, &pgErr) && pgErr.Code == pgerrcode.ForeignKeyViolation
}

func (s *Storage) OrdersByUser(ctx context.Context, userID model.UserID) ([]model.Order, error) {
	rows, err := s.pool.Query(ctx,
		`SELECT number, status, accrual::text, uploaded_at
		   FROM orders
		  WHERE user_id = $1::uuid
		  ORDER BY uploaded_at DESC, id DESC`,
		string(userID))
	if err != nil {
		return nil, fmt.Errorf("orders by user: query: %w", err)
	}
	defer rows.Close()

	var orders []model.Order

	for rows.Next() {
		var (
			status  string
			accrual *string
		)

		order := model.Order{UserID: userID}

		if err := rows.Scan(&order.Number, &status, &accrual, &order.UploadedAt); err != nil {
			return nil, fmt.Errorf("orders by user: scan: %w", err)
		}

		order.Status = model.OrderStatus(status)

		if accrual != nil {
			sum, err := model.ParseMoney(*accrual)
			if err != nil {
				return nil, fmt.Errorf("orders by user: accrual of order %s: %w", order.Number, err)
			}

			order.Accrual = &sum
		}

		orders = append(orders, order)
	}

	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("orders by user: rows: %w", err)
	}

	return orders, nil
}
