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

func (s *Storage) CreateUser(ctx context.Context, login, passwordHash string) (model.UserID, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return "", fmt.Errorf("create user: begin: %w", err)
	}
	defer tx.Rollback(ctx)

	var id string

	err = tx.QueryRow(ctx,
		`INSERT INTO users (login, password_hash) VALUES ($1, $2) RETURNING id::text`,
		login, passwordHash).Scan(&id)
	if isUniqueViolation(err) {
		return "", model.ErrLoginTaken
	}

	if err != nil {
		return "", fmt.Errorf("create user: insert user: %w", err)
	}

	if _, err := tx.Exec(ctx, `INSERT INTO balances (user_id) VALUES ($1::uuid)`, id); err != nil {
		return "", fmt.Errorf("create user: insert balance: %w", err)
	}

	if err := tx.Commit(ctx); err != nil {
		return "", fmt.Errorf("create user: commit: %w", err)
	}

	return model.UserID(id), nil
}

func (s *Storage) UserByLogin(ctx context.Context, login string) (model.User, error) {
	var (
		id   string
		user model.User
	)

	err := s.pool.QueryRow(ctx,
		`SELECT id::text, login, password_hash FROM users WHERE login = $1`, login).
		Scan(&id, &user.Login, &user.PasswordHash)
	if errors.Is(err, pgx.ErrNoRows) {
		return model.User{}, model.ErrUserNotFound
	}

	if err != nil {
		return model.User{}, fmt.Errorf("user by login: %w", err)
	}

	user.ID = model.UserID(id)

	return user, nil
}

func isUniqueViolation(err error) bool {
	var pgErr *pgconn.PgError

	return errors.As(err, &pgErr) && pgErr.Code == pgerrcode.UniqueViolation
}
