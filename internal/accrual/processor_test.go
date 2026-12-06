package accrual

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/zap"
	"go.uber.org/zap/zapcore"
	"go.uber.org/zap/zaptest/observer"

	"github.com/Kusaykin/go-musthave-diploma-tpl/internal/model"
)

const tick = 5 * time.Millisecond

type orderState struct {
	status  model.OrderStatus
	accrual *model.Money
	touched int
}

type fakeStore struct {
	mu         sync.Mutex
	order      []string
	orders     map[string]*orderState
	pendingErr error
	saveErr    error
	polls      int
}

func newFakeStore(numbers ...string) *fakeStore {
	s := &fakeStore{orders: map[string]*orderState{}}

	for _, n := range numbers {
		s.order = append(s.order, n)
		s.orders[n] = &orderState{status: model.OrderNew}
	}

	return s
}

func (s *fakeStore) PendingOrders(_ context.Context, limit int) ([]string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	s.polls++

	if s.pendingErr != nil {
		return nil, s.pendingErr
	}

	var numbers []string

	for _, n := range s.order {
		if !s.orders[n].status.Final() && len(numbers) < limit {
			numbers = append(numbers, n)
		}
	}

	return numbers, nil
}

func (s *fakeStore) TouchOrder(_ context.Context, number string) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	if s.saveErr != nil {
		return s.saveErr
	}

	s.orders[number].touched++

	return nil
}

func (s *fakeStore) UpdateOrderStatus(_ context.Context, number string, status model.OrderStatus) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	if s.saveErr != nil {
		return s.saveErr
	}

	if o := s.orders[number]; !o.status.Final() {
		o.status = status
	}

	return nil
}

func (s *fakeStore) ApplyAccrual(_ context.Context, number string, accrual *model.Money) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	if s.saveErr != nil {
		return s.saveErr
	}

	if o := s.orders[number]; !o.status.Final() {
		o.status = model.OrderProcessed
		o.accrual = accrual
	}

	return nil
}

func (s *fakeStore) state(number string) orderState {
	s.mu.Lock()
	defer s.mu.Unlock()

	return *s.orders[number]
}

func (s *fakeStore) pollCount() int {
	s.mu.Lock()
	defer s.mu.Unlock()

	return s.polls
}

type call struct {
	number string
	at     time.Time
}

type fakeClient struct {
	mu       sync.Mutex
	answer   func(number string, attempt int) (Result, error)
	attempts map[string]int
	calls    []call
}

func newFakeClient(answer func(number string, attempt int) (Result, error)) *fakeClient {
	return &fakeClient{answer: answer, attempts: map[string]int{}}
}

func (c *fakeClient) Order(ctx context.Context, number string) (Result, error) {
	if err := ctx.Err(); err != nil {
		return Result{}, err
	}

	c.mu.Lock()
	c.attempts[number]++
	attempt := c.attempts[number]
	c.calls = append(c.calls, call{number, time.Now()})
	c.mu.Unlock()

	return c.answer(number, attempt)
}

func (c *fakeClient) snapshot() []call {
	c.mu.Lock()
	defer c.mu.Unlock()

	return slices.Clone(c.calls)
}

func (c *fakeClient) attemptsFor(number string) int {
	c.mu.Lock()
	defer c.mu.Unlock()

	return c.attempts[number]
}

func runProcessor(t *testing.T, p *Processor) (stop func()) {
	t.Helper()

	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan error, 1)

	go func() { done <- p.Run(ctx) }()

	var once sync.Once

	stop = func() {
		once.Do(func() {
			cancel()

			select {
			case err := <-done:
				assert.NoError(t, err)
			case <-time.After(5 * time.Second):
				t.Error("Run не завершился после отмены контекста")
			}
		})
	}

	t.Cleanup(stop)

	return stop
}

func eventually(t *testing.T, cond func() bool, msg string) {
	t.Helper()

	require.Eventually(t, cond, 5*time.Second, time.Millisecond, msg)
}

func processed(accrual model.Money) (Result, error) {
	return Result{Status: StatusProcessed, Accrual: &accrual}, nil
}

func TestNewProcessorWorkersAtLeastOne(t *testing.T) {
	assert.Equal(t, 1, NewProcessor(nil, nil, tick, 0, zap.NewNop()).workers)
	assert.Equal(t, 1, NewProcessor(nil, nil, tick, -3, zap.NewNop()).workers)
	assert.Equal(t, 8, NewProcessor(nil, nil, tick, 8, zap.NewNop()).workers)
}

func TestNewProcessorIntervalIsPositive(t *testing.T) {
	assert.Equal(t, defaultInterval, NewProcessor(nil, nil, 0, 1, zap.NewNop()).interval)
	assert.Equal(t, defaultInterval, NewProcessor(nil, nil, -time.Second, 1, zap.NewNop()).interval)
	assert.Equal(t, tick, NewProcessor(nil, nil, tick, 1, zap.NewNop()).interval)

	runProcessor(t, NewProcessor(newFakeClient(nil), newFakeStore(), 0, 1, zap.NewNop()))
}

func TestProcessorLogsOneWarningPerBatch(t *testing.T) {
	core, logs := observer.New(zap.InfoLevel)

	numbers := []string{"12345678903", "9278923470", "2377225624", "346436439", "18"}
	store := newFakeStore(numbers...)
	client := newFakeClient(func(number string, _ int) (Result, error) {
		if number == "18" {
			return Result{Status: StatusProcessing}, nil
		}

		return Result{}, &StatusError{Code: 500}
	})

	stop := runProcessor(t, NewProcessor(client, store, tick, 3, zap.New(core)))

	eventually(t, func() bool { return store.pollCount() >= 4 }, "опрос не идёт")
	stop()

	warnings := logs.FilterMessageSnippet("requests failed").All()
	require.NotEmpty(t, warnings)
	assert.LessOrEqual(t, len(warnings), store.pollCount(), "не больше одного предупреждения на пачку")
	assert.Equal(t, logs.Len(), len(warnings), "других записей нет")

	fields := warnings[0].ContextMap()
	assert.EqualValues(t, 4, fields["failed"])
	assert.EqualValues(t, 5, fields["batch"])
	assert.Contains(t, numbers[:4], fields["first_order"])
	assert.Contains(t, fields["first_error"], "500")
}

func TestProcessorLogsBadResponseAsError(t *testing.T) {
	core, logs := observer.New(zap.InfoLevel)

	store := newFakeStore("12345678903")
	client := newFakeClient(func(string, int) (Result, error) {
		return Result{}, fmt.Errorf("%w: unknown status", ErrBadResponse)
	})

	runProcessor(t, NewProcessor(client, store, tick, 1, zap.New(core)))

	eventually(t, func() bool { return logs.FilterMessageSnippet("unexpected response").Len() >= 1 }, "ошибка формата не залогирована")

	entry := logs.FilterMessageSnippet("unexpected response").All()[0]
	assert.Equal(t, zap.ErrorLevel, entry.Level)
	assert.Equal(t, "12345678903", entry.ContextMap()["order"])
	assert.Zero(t, logs.FilterMessageSnippet("requests failed").Len(), "в сводку ошибка формата не попадает")
	assert.Equal(t, model.OrderNew, store.state("12345678903").status)
}

func TestProcessorTransitions(t *testing.T) {
	tests := []struct {
		name        string
		answer      func() (Result, error)
		wantStatus  model.OrderStatus
		wantAccrual *model.Money
		wantTouched bool
	}{
		{
			name:        "204 — заказ остаётся NEW",
			answer:      func() (Result, error) { return Result{}, ErrNotRegistered },
			wantStatus:  model.OrderNew,
			wantTouched: true,
		},
		{
			name:       "REGISTERED — PROCESSING",
			answer:     func() (Result, error) { return Result{Status: StatusRegistered}, nil },
			wantStatus: model.OrderProcessing,
		},
		{
			name:       "PROCESSING — PROCESSING",
			answer:     func() (Result, error) { return Result{Status: StatusProcessing}, nil },
			wantStatus: model.OrderProcessing,
		},
		{
			name:       "INVALID — INVALID",
			answer:     func() (Result, error) { return Result{Status: StatusInvalid}, nil },
			wantStatus: model.OrderInvalid,
		},
		{
			name:        "PROCESSED с начислением",
			answer:      func() (Result, error) { return processed(72998) },
			wantStatus:  model.OrderProcessed,
			wantAccrual: money(72998),
		},
		{
			name:       "PROCESSED без начисления — начисления нет",
			answer:     func() (Result, error) { return Result{Status: StatusProcessed}, nil },
			wantStatus: model.OrderProcessed,
		},
		{
			name:        "PROCESSED с нулевым начислением — ноль",
			answer:      func() (Result, error) { return processed(0) },
			wantStatus:  model.OrderProcessed,
			wantAccrual: money(0),
		},
		{
			name:        "500 — заказ не меняется, повтор позже",
			answer:      func() (Result, error) { return Result{}, &StatusError{Code: 500} },
			wantStatus:  model.OrderNew,
			wantTouched: true,
		},
		{
			name:        "сетевая ошибка — повтор позже",
			answer:      func() (Result, error) { return Result{}, errors.New("connection refused") },
			wantStatus:  model.OrderNew,
			wantTouched: true,
		},
		{
			name:        "неразбираемый ответ — повтор позже",
			answer:      func() (Result, error) { return Result{}, fmt.Errorf("%w: decode body", ErrBadResponse) },
			wantStatus:  model.OrderNew,
			wantTouched: true,
		},
		{
			name: "начисление больше предела — INVALID",
			answer: func() (Result, error) {
				return Result{}, fmt.Errorf("%w: decode body: %w", ErrBadResponse, model.ErrMoneyTooLarge)
			},
			wantStatus: model.OrderInvalid,
		},
		{
			name: "отрицательное начисление — INVALID",
			answer: func() (Result, error) {
				return Result{}, fmt.Errorf("%w: decode body: %w", ErrBadResponse, model.ErrMoneyNegative)
			},
			wantStatus: model.OrderInvalid,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			store := newFakeStore("12345678903")
			client := newFakeClient(func(string, int) (Result, error) { return tt.answer() })

			runProcessor(t, NewProcessor(client, store, tick, 2, zap.NewNop()))

			eventually(t, func() bool {
				s := store.state("12345678903")

				return s.status == tt.wantStatus && (!tt.wantTouched || s.touched > 0)
			}, "заказ не пришёл в ожидаемое состояние")

			assert.Equal(t, tt.wantAccrual, store.state("12345678903").accrual)
		})
	}
}

func TestProcessorStopsPollingFinalOrders(t *testing.T) {
	store := newFakeStore("12345678903", "9278923470")
	client := newFakeClient(func(number string, _ int) (Result, error) {
		if number == "12345678903" {
			return processed(50000)
		}

		return Result{Status: StatusInvalid}, nil
	})

	runProcessor(t, NewProcessor(client, store, tick, 2, zap.NewNop()))

	eventually(t, func() bool {
		return store.state("12345678903").status.Final() && store.state("9278923470").status.Final()
	}, "заказы не завершены")

	polls := store.pollCount()
	eventually(t, func() bool { return store.pollCount() >= polls+5 }, "опрос остановился")

	assert.Equal(t, 1, client.attemptsFor("12345678903"), "завершённый заказ больше не опрашивается")
	assert.Equal(t, 1, client.attemptsFor("9278923470"))
}

func TestProcessorFollowsOrderToCompletion(t *testing.T) {
	store := newFakeStore("12345678903")
	client := newFakeClient(func(_ string, attempt int) (Result, error) {
		switch attempt {
		case 1:
			return Result{}, ErrNotRegistered
		case 2:
			return Result{Status: StatusRegistered}, nil
		case 3:
			return Result{Status: StatusProcessing}, nil
		default:
			return processed(50000)
		}
	})

	runProcessor(t, NewProcessor(client, store, tick, 1, zap.NewNop()))

	eventually(t, func() bool { return store.state("12345678903").status == model.OrderProcessed }, "заказ не завершён")

	assert.Equal(t, money(50000), store.state("12345678903").accrual)
	assert.Equal(t, 4, client.attemptsFor("12345678903"))
}

func TestProcessorErrorOfOneOrderDoesNotStopOthers(t *testing.T) {
	numbers := []string{"12345678903", "9278923470", "2377225624", "346436439"}
	store := newFakeStore(numbers...)
	client := newFakeClient(func(number string, _ int) (Result, error) {
		if number == "9278923470" {
			return Result{}, &StatusError{Code: 500}
		}

		return processed(100)
	})

	runProcessor(t, NewProcessor(client, store, tick, 2, zap.NewNop()))

	eventually(t, func() bool {
		for _, n := range numbers {
			if n != "9278923470" && store.state(n).status != model.OrderProcessed {
				return false
			}
		}

		return client.attemptsFor("9278923470") >= 3
	}, "остальные заказы не обработаны")

	assert.Equal(t, model.OrderNew, store.state("9278923470").status)
}

func TestProcessorPausesAllWorkersOn429(t *testing.T) {
	const (
		pause = 300 * time.Millisecond
		slack = 60 * time.Millisecond
	)

	numbers := make([]string, 12)
	for i := range numbers {
		numbers[i] = fmt.Sprintf("order-%02d", i)
	}

	store := newFakeStore(numbers...)

	var (
		mu       sync.Mutex
		pausedAt time.Time
	)

	client := newFakeClient(func(number string, attempt int) (Result, error) {
		if number == "order-00" && attempt == 1 {
			mu.Lock()
			pausedAt = time.Now()
			mu.Unlock()

			return Result{}, &TooManyRequestsError{RetryAfter: pause}
		}

		time.Sleep(time.Millisecond)

		return processed(100)
	})

	core, logs := observer.New(zap.WarnLevel)

	runProcessor(t, NewProcessor(client, store, tick, 4, zap.New(core)))

	eventually(t, func() bool {
		for _, n := range numbers {
			if store.state(n).status != model.OrderProcessed {
				return false
			}
		}

		return true
	}, "после паузы заказы не обработаны")

	mu.Lock()
	from, to := pausedAt.Add(slack), pausedAt.Add(pause-slack)
	mu.Unlock()

	afterPause := 0

	for _, c := range client.snapshot() {
		assert.False(t, c.at.After(from) && c.at.Before(to),
			"запрос %s сделан во время паузы (через %s после 429)", c.number, c.at.Sub(pausedAt))

		if !c.at.Before(pausedAt.Add(pause)) {
			afterPause++
		}
	}

	assert.Positive(t, afterPause, "часть заказов должна дождаться конца паузы")
	assert.Equal(t, 2, client.attemptsFor("order-00"), "заказ, получивший 429, опрошен повторно после паузы")
	assert.Zero(t, store.state("order-00").touched, "заказ, получивший 429, не трогается")
	assert.NotEmpty(t, logs.FilterMessageSnippet("too many requests").All())
}

func TestRetryAfterFields(t *testing.T) {
	fromHeader := fieldsMap(retryAfterFields(&TooManyRequestsError{RetryAfter: 3 * time.Second, Header: "3"}))
	assert.Equal(t, map[string]any{"retry_after": 3 * time.Second, "retry_after_default": false}, fromHeader)

	defaulted := fieldsMap(retryAfterFields(&TooManyRequestsError{
		RetryAfter: DefaultRetryAfter, Defaulted: true, Header: "soon",
	}))
	assert.Equal(t, map[string]any{
		"retry_after":         DefaultRetryAfter,
		"retry_after_default": true,
		"retry_after_header":  "soon",
	}, defaulted)
}

func TestProcessorLogsRetryAfterDefault(t *testing.T) {
	store := newFakeStore("order-00")

	client := newFakeClient(func(string, int) (Result, error) {
		return Result{}, &TooManyRequestsError{RetryAfter: time.Hour, Defaulted: true}
	})

	core, logs := observer.New(zap.WarnLevel)

	runProcessor(t, NewProcessor(client, store, time.Millisecond, 1, zap.New(core)))

	eventually(t, func() bool {
		return logs.FilterMessageSnippet("too many requests").Len() > 0
	}, "нет предупреждения о 429")

	fields := logs.FilterMessageSnippet("too many requests").All()[0].ContextMap()
	assert.Equal(t, true, fields["retry_after_default"])
	assert.Equal(t, "", fields["retry_after_header"], "пустой заголовок виден в журнале")
}

func fieldsMap(fields []zap.Field) map[string]any {
	enc := zapcore.NewMapObjectEncoder()
	for _, f := range fields {
		f.AddTo(enc)
	}

	return enc.Fields
}

func TestProcessorSurvivesStoreErrors(t *testing.T) {
	core, logs := observer.New(zap.ErrorLevel)

	store := newFakeStore("12345678903")
	store.pendingErr = errors.New("db is down")

	client := newFakeClient(func(string, int) (Result, error) { return processed(100) })

	runProcessor(t, NewProcessor(client, store, tick, 1, zap.New(core)))

	eventually(t, func() bool { return logs.FilterMessageSnippet("read pending orders").Len() >= 2 }, "ошибка чтения не залогирована")

	store.mu.Lock()
	store.pendingErr = nil
	store.saveErr = errors.New("db is down")
	store.mu.Unlock()

	eventually(t, func() bool { return logs.FilterMessageSnippet("save order state").Len() >= 2 }, "ошибка записи не залогирована")
	assert.Equal(t, model.OrderNew, store.state("12345678903").status)

	store.mu.Lock()
	store.saveErr = nil
	store.mu.Unlock()

	eventually(t, func() bool { return store.state("12345678903").status == model.OrderProcessed }, "после восстановления заказ не обработан")
}

func TestProcessorWithoutOrdersMakesNoRequests(t *testing.T) {
	store := newFakeStore()
	client := newFakeClient(func(string, int) (Result, error) { return processed(100) })

	runProcessor(t, NewProcessor(client, store, tick, 4, zap.NewNop()))

	eventually(t, func() bool { return store.pollCount() >= 5 }, "опрос не идёт")
	assert.Empty(t, client.snapshot())
}

func TestProcessorNotRegisteredIsNotLogged(t *testing.T) {
	core, logs := observer.New(zap.InfoLevel)

	store := newFakeStore("12345678903")
	client := newFakeClient(func(string, int) (Result, error) { return Result{}, ErrNotRegistered })

	runProcessor(t, NewProcessor(client, store, tick, 1, zap.New(core)))

	eventually(t, func() bool { return client.attemptsFor("12345678903") >= 5 }, "заказ не опрашивается повторно")
	assert.Zero(t, logs.Len(), "заказ, которого нет в accrual, не засоряет лог")
}

func TestProcessorRunStopsOnCancel(t *testing.T) {
	release := make(chan struct{})
	started := make(chan struct{}, 16)

	store := newFakeStore("12345678903", "9278923470", "2377225624")
	client := newFakeClient(func(string, int) (Result, error) {
		started <- struct{}{}
		<-release

		return processed(100)
	})

	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan error, 1)

	go func() { done <- NewProcessor(client, store, tick, 2, zap.NewNop()).Run(ctx) }()

	<-started
	<-started
	cancel()

	select {
	case <-done:
		t.Fatal("Run завершился, не дождавшись воркеров")
	case <-time.After(50 * time.Millisecond):
	}

	close(release)

	select {
	case err := <-done:
		require.NoError(t, err)
	case <-time.After(5 * time.Second):
		t.Fatal("Run не завершился после отмены контекста")
	}

	assert.Equal(t, 2, len(client.snapshot()), "после отмены новые запросы не начинаются")
}

func TestProcessorRunStopsDuringPause(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		store := newFakeStore("12345678903")
		client := newFakeClient(func(string, int) (Result, error) {
			return Result{}, &TooManyRequestsError{RetryAfter: time.Hour}
		})

		ctx, cancel := context.WithCancel(t.Context())
		done := make(chan error, 1)

		go func() { done <- NewProcessor(client, store, tick, 1, zap.NewNop()).Run(ctx) }()

		time.Sleep(30 * time.Minute)
		synctest.Wait()

		assert.Equal(t, 1, client.attemptsFor("12345678903"), "во время паузы запросов нет")

		cancel()
		require.NoError(t, <-done)
	})
}

func TestProcessorWorkerStopsAtGate(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		store := newFakeStore("12345678903", "9278923470")
		client := newFakeClient(func(string, int) (Result, error) {
			return Result{}, &TooManyRequestsError{RetryAfter: time.Hour}
		})

		ctx, cancel := context.WithCancel(t.Context())
		done := make(chan error, 1)

		go func() { done <- NewProcessor(client, store, tick, 1, zap.NewNop()).Run(ctx) }()

		time.Sleep(time.Minute)
		synctest.Wait()

		assert.Len(t, client.snapshot(), 1, "второй заказ ждёт у gate")

		cancel()
		require.NoError(t, <-done)
		assert.Len(t, client.snapshot(), 1, "после отмены запрос не отправлен")
	})
}
