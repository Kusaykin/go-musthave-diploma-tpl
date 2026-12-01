package main

import (
	"context"
	"fmt"
	"os"
	"os/signal"
	"syscall"

	"go.uber.org/zap"

	"github.com/DBoyev/go-musthave-diploma-tpl/internal/logger"
)

func main() {
	log, err := logger.NewJSON("info")
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	defer log.Sync()

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	if err := run(ctx, log); err != nil {
		log.Fatal("gophermart stopped", zap.Error(err))
	}
}

func run(ctx context.Context, log *zap.Logger) error {
	log.Info("gophermart started")

	<-ctx.Done()

	log.Info("gophermart shutting down")

	return nil
}
