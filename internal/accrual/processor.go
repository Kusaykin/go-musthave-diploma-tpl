package accrual

import (
	"context"
	"errors"
	"sync"
	"time"

	"go.uber.org/zap"

	"github.com/Kusaykin/go-musthave-diploma-tpl/internal/model"
)

const (
	batchSize       = 100
	defaultInterval = time.Second
)

type OrderClient interface {
	Order(ctx context.Context, number string) (Result, error)
}

type Store interface {
	PendingOrders(ctx context.Context, limit int) ([]string, error)
	TouchOrder(ctx context.Context, number string) error
	UpdateOrderStatus(ctx context.Context, number string, status model.OrderStatus) error
	ApplyAccrual(ctx context.Context, number string, accrual *model.Money) error
}

type Processor struct {
	client   OrderClient
	store    Store
	gate     *gate
	interval time.Duration
	workers  int
	log      *zap.Logger
}

type failures struct {
	mu    sync.Mutex
	count int
	order string
	err   error
}

func (f *failures) add(order string, err error) {
	f.mu.Lock()
	defer f.mu.Unlock()

	if f.count == 0 {
		f.order, f.err = order, err
	}

	f.count++
}

func NewProcessor(client OrderClient, store Store, interval time.Duration, workers int, log *zap.Logger) *Processor {
	if interval <= 0 {
		interval = defaultInterval
	}

	return &Processor{
		client:   client,
		store:    store,
		gate:     &gate{},
		interval: interval,
		workers:  max(workers, 1),
		log:      log,
	}
}

func (p *Processor) Run(ctx context.Context) error {
	ticker := time.NewTicker(p.interval)
	defer ticker.Stop()

	for {
		p.poll(ctx)

		select {
		case <-ctx.Done():
			return nil
		case <-ticker.C:
		}
	}
}

func (p *Processor) poll(ctx context.Context) {
	if p.gate.Wait(ctx) != nil {
		return
	}

	numbers, err := p.store.PendingOrders(ctx, batchSize)
	if err != nil {
		if ctx.Err() == nil {
			p.log.Error("accrual: read pending orders", zap.Error(err))
		}

		return
	}

	if len(numbers) == 0 {
		return
	}

	jobs := make(chan string)

	var (
		wg     sync.WaitGroup
		failed failures
	)

	for range min(p.workers, len(numbers)) {
		wg.Go(func() {
			for number := range jobs {
				p.process(ctx, number, &failed)
			}
		})
	}

feed:
	for _, number := range numbers {
		select {
		case jobs <- number:
		case <-ctx.Done():
			break feed
		}
	}

	close(jobs)
	wg.Wait()

	if failed.count > 0 {
		p.log.Warn("accrual: requests failed, will retry",
			zap.Int("failed", failed.count),
			zap.Int("batch", len(numbers)),
			zap.String("first_order", failed.order),
			zap.NamedError("first_error", failed.err),
		)
	}
}

func (p *Processor) process(ctx context.Context, number string, failed *failures) {
	if p.gate.Wait(ctx) != nil {
		return
	}

	result, err := p.client.Order(ctx, number)

	var tooMany *TooManyRequestsError

	switch {
	case err == nil:
		p.save(ctx, number, p.apply(ctx, number, result))
	case ctx.Err() != nil:
	case errors.As(err, &tooMany):
		p.gate.Pause(tooMany.RetryAfter)
		p.log.Warn("accrual: too many requests, polling is paused", retryAfterFields(tooMany)...)
	case errors.Is(err, ErrNotRegistered):
		p.save(ctx, number, p.store.TouchOrder(ctx, number))
	case errors.Is(err, model.ErrMoneyTooLarge), errors.Is(err, model.ErrMoneyNegative):
		p.log.Error("accrual: accrual is out of range, order is marked invalid",
			zap.String("order", number), zap.Error(err))
		p.save(ctx, number, p.store.UpdateOrderStatus(ctx, number, model.OrderInvalid))
	case errors.Is(err, ErrBadResponse):
		p.log.Error("accrual: unexpected response, will retry", zap.String("order", number), zap.Error(err))
		p.save(ctx, number, p.store.TouchOrder(ctx, number))
	default:
		failed.add(number, err)
		p.save(ctx, number, p.store.TouchOrder(ctx, number))
	}
}

func retryAfterFields(e *TooManyRequestsError) []zap.Field {
	fields := []zap.Field{
		zap.Duration("retry_after", e.RetryAfter),
		zap.Bool("retry_after_default", e.Defaulted),
	}

	if e.Defaulted {
		fields = append(fields, zap.String("retry_after_header", e.Header))
	}

	return fields
}

func (p *Processor) apply(ctx context.Context, number string, result Result) error {
	switch result.Status {
	case StatusProcessed:
		return p.store.ApplyAccrual(ctx, number, result.Accrual)
	case StatusInvalid:
		return p.store.UpdateOrderStatus(ctx, number, model.OrderInvalid)
	default:
		return p.store.UpdateOrderStatus(ctx, number, model.OrderProcessing)
	}
}

func (p *Processor) save(ctx context.Context, number string, err error) {
	if err != nil && ctx.Err() == nil {
		p.log.Error("accrual: save order state", zap.String("order", number), zap.Error(err))
	}
}
