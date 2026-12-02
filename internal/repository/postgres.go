package repository

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"time"

	"github.com/golang-migrate/migrate/v4"
	migratepg "github.com/golang-migrate/migrate/v4/database/postgres"
	"github.com/golang-migrate/migrate/v4/source/iofs"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/jackc/pgx/v5/stdlib"

	"github.com/Kusaykin/go-musthave-diploma-tpl/migrations"
)

const migrationsTable = "gophermart_schema_migrations"

var errInvalidDSN = errors.New("parse postgres connection string: invalid format, expected a URL or key=value pairs")

type Storage struct {
	pool *pgxpool.Pool
}

func New(ctx context.Context, dsn string) (*Storage, error) {
	pool, err := openPool(ctx, dsn)
	if err != nil {
		return nil, err
	}

	if err := pool.Ping(ctx); err != nil {
		pool.Close()

		return nil, fmt.Errorf("connect postgres: %w", err)
	}

	if err := applyMigrations(ctx, pool, (*migrate.Migrate).Up); err != nil {
		pool.Close()

		return nil, err
	}

	return &Storage{pool: pool}, nil
}

func (s *Storage) Close() {
	s.pool.Close()
}

func openPool(ctx context.Context, dsn string) (*pgxpool.Pool, error) {
	cfg, err := pgxpool.ParseConfig(dsn)
	if err != nil {
		return nil, errInvalidDSN
	}

	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		return nil, fmt.Errorf("open postgres: %w", err)
	}

	return pool, nil
}

func applyMigrations(ctx context.Context, pool *pgxpool.Pool, direction func(*migrate.Migrate) error) (err error) {
	driverCfg := &migratepg.Config{MigrationsTable: migrationsTable}

	deadline, hasDeadline := ctx.Deadline()

	var timeout time.Duration
	if hasDeadline {
		timeout = time.Until(deadline)
		if timeout <= 0 {
			return fmt.Errorf("apply migrations: %w", context.DeadlineExceeded)
		}

		driverCfg.StatementTimeout = timeout
	}

	db := stdlib.OpenDB(*pool.Config().ConnConfig)
	defer func() {
		err = errors.Join(err, db.Close())
	}()

	conn, err := db.Conn(ctx)
	if err != nil {
		return fmt.Errorf("acquire migration connection: %w", err)
	}

	defer func() {
		err = errors.Join(err, conn.Close())
	}()

	if hasDeadline {
		lockTimeout := strconv.FormatInt(max(timeout.Milliseconds(), 1), 10)
		if _, err := conn.ExecContext(ctx, `SELECT set_config('lock_timeout', $1, false)`, lockTimeout); err != nil {
			return fmt.Errorf("set migration lock timeout: %w", err)
		}
	}

	src, err := iofs.New(migrations.FS, ".")
	if err != nil {
		return fmt.Errorf("load migrations: %w", err)
	}

	defer func() {
		err = errors.Join(err, src.Close())
	}()

	driver, err := migratepg.WithConnection(ctx, conn, driverCfg)
	if err != nil {
		return fmt.Errorf("init migrate driver: %w", err)
	}

	m, err := migrate.NewWithInstance("iofs", src, "postgres", driver)
	if err != nil {
		return fmt.Errorf("init migrate: %w", err)
	}

	if hasDeadline {
		m.LockTimeout = timeout
	}

	if err := direction(m); err != nil && !errors.Is(err, migrate.ErrNoChange) {
		return fmt.Errorf("apply migrations: %w", err)
	}

	return nil
}
