package main

import (
	"context"
	"fmt"
	"os"
	"os/signal"
	"syscall"
	"time"

	"go.uber.org/zap"

	"github.com/DBoyev/go-musthave-diploma-tpl/internal/config"
	"github.com/DBoyev/go-musthave-diploma-tpl/internal/logger"
	"github.com/DBoyev/go-musthave-diploma-tpl/internal/repository"
)

const dbStartTimeout = 10 * time.Second

func main() {
	cfg, err := config.Load(os.Args[1:], os.LookupEnv, os.Stderr)
	if err != nil {
		os.Exit(config.ExitCode(err))
	}

	log, err := logger.NewJSON("info")
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	defer log.Sync()

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	if err := run(ctx, cfg, log); err != nil {
		log.Fatal("gophermart stopped", zap.Error(err))
	}
}

func run(ctx context.Context, cfg config.Config, log *zap.Logger) error {
	store, err := openStorage(ctx, cfg.DatabaseURI)
	if err != nil {
		return err
	}
	defer store.Close()

	return serve(ctx, cfg, log)
}

func openStorage(ctx context.Context, dsn string) (*repository.Storage, error) {
	startCtx, cancel := context.WithTimeout(ctx, dbStartTimeout)
	defer cancel()

	return repository.New(startCtx, dsn)
}

func serve(ctx context.Context, cfg config.Config, log *zap.Logger) error {
	log.Info("gophermart started", startupFields(cfg)...)

	<-ctx.Done()

	log.Info("gophermart shutting down")

	return nil
}

func startupFields(cfg config.Config) []zap.Field {
	return []zap.Field{
		zap.String("run_address", cfg.RunAddress),
		zap.Bool("accrual_configured", cfg.AccrualAddress != ""),
	}
}
