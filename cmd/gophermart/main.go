package main

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"go.uber.org/zap"
	"golang.org/x/sync/errgroup"

	"github.com/Kusaykin/go-musthave-diploma-tpl/internal/accrual"
	"github.com/Kusaykin/go-musthave-diploma-tpl/internal/auth"
	"github.com/Kusaykin/go-musthave-diploma-tpl/internal/config"
	"github.com/Kusaykin/go-musthave-diploma-tpl/internal/handler"
	"github.com/Kusaykin/go-musthave-diploma-tpl/internal/logger"
	"github.com/Kusaykin/go-musthave-diploma-tpl/internal/repository"
	"github.com/Kusaykin/go-musthave-diploma-tpl/internal/service"
)

const (
	dbStartTimeout  = 10 * time.Second
	shutdownTimeout = 5 * time.Second

	readHeaderTimeout = 5 * time.Second
	readTimeout       = 10 * time.Second
	writeTimeout      = 15 * time.Second
	idleTimeout       = 60 * time.Second
)

func main() {
	cfg, err := config.Load(os.Args[1:], os.LookupEnv, os.Stderr)
	if err != nil {
		os.Exit(config.ExitCode(err))
	}

	log, err := logger.NewJSON(cfg.LogLevel)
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

	router, err := newRouter(cfg, log, store)
	if err != nil {
		return err
	}

	return serve(ctx, cfg, log, router, newProcessor(cfg, log, store))
}

type runner interface {
	Run(ctx context.Context) error
}

func newProcessor(cfg config.Config, log *zap.Logger, store accrual.Store) runner {
	if cfg.AccrualAddress == "" {
		log.Warn("ACCRUAL_SYSTEM_ADDRESS is not set: accrual polling is disabled, orders will stay in NEW")

		return nil
	}

	client := accrual.NewClient(cfg.AccrualAddress, accrual.DefaultTimeout)

	return accrual.NewProcessor(client, store, cfg.AccrualPollInterval, cfg.AccrualWorkers, log)
}

type storage interface {
	service.UserStore
	service.OrderStore
	service.BalanceStore
}

func newRouter(cfg config.Config, log *zap.Logger, store storage) (http.Handler, error) {
	if cfg.AuthSecret == "" {
		log.Warn("AUTH_SECRET is not set: using a random signing key, tokens will not survive a restart")
	}

	tokens, err := auth.NewManager(cfg.AuthSecret, auth.DefaultTokenTTL)
	if err != nil {
		return nil, err
	}

	users, err := service.NewUsers(store, auth.NewHasher(), tokens)
	if err != nil {
		return nil, err
	}

	services := handler.Services{
		Users:    users,
		Orders:   service.NewOrders(store),
		Balances: service.NewBalances(store),
	}

	return handler.NewRouter(handler.New(log, services, auth.DefaultTokenTTL), tokens), nil
}

func openStorage(ctx context.Context, dsn string) (*repository.Storage, error) {
	startCtx, cancel := context.WithTimeout(ctx, dbStartTimeout)
	defer cancel()

	return repository.New(startCtx, dsn)
}

func serve(ctx context.Context, cfg config.Config, log *zap.Logger, router http.Handler, background runner) error {
	ln, err := net.Listen("tcp", cfg.RunAddress)
	if err != nil {
		return fmt.Errorf("listen: %w", err)
	}

	srv := newServer(router)

	log.Info("gophermart started", append(startupFields(cfg), zap.String("listen", ln.Addr().String()))...)

	g, gctx := errgroup.WithContext(ctx)

	backgroundCtx, stopBackground := context.WithCancel(context.WithoutCancel(ctx))
	defer stopBackground()

	if background != nil {
		g.Go(func() error {
			if err := background.Run(backgroundCtx); err != nil {
				return fmt.Errorf("accrual processor: %w", err)
			}

			return nil
		})
	}

	g.Go(func() error {
		if err := srv.Serve(ln); !errors.Is(err, http.ErrServerClosed) {
			return fmt.Errorf("serve: %w", err)
		}

		return nil
	})

	g.Go(func() error {
		<-gctx.Done()

		log.Info("gophermart shutting down")

		defer stopBackground()

		return shutdown(srv, shutdownTimeout, log)
	})

	return g.Wait()
}

func newServer(h http.Handler) *http.Server {
	return &http.Server{
		Handler:           h,
		ReadHeaderTimeout: readHeaderTimeout,
		ReadTimeout:       readTimeout,
		WriteTimeout:      writeTimeout,
		IdleTimeout:       idleTimeout,
	}
}

func shutdown(srv *http.Server, timeout time.Duration, log *zap.Logger) error {
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()

	err := srv.Shutdown(ctx)
	if errors.Is(err, context.DeadlineExceeded) {
		log.Warn("shutdown timed out, closing active connections")

		err = errors.Join(err, srv.Close())
	}

	if err != nil {
		return fmt.Errorf("graceful shutdown: %w", err)
	}

	return nil
}

func startupFields(cfg config.Config) []zap.Field {
	return []zap.Field{
		zap.String("run_address", cfg.RunAddress),
		zap.String("log_level", cfg.LogLevel),
		zap.Bool("accrual_configured", cfg.AccrualAddress != ""),
		zap.String("accrual_address", cfg.AccrualAddress),
		zap.Bool("auth_secret_configured", cfg.AuthSecret != ""),
		zap.Duration("accrual_poll_interval", cfg.AccrualPollInterval),
		zap.Int("accrual_workers", cfg.AccrualWorkers),
	}
}
