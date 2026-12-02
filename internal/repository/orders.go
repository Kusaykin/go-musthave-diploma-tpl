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
