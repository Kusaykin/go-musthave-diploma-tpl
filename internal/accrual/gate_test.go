package accrual

import (
	"context"
	"testing"
	"testing/synctest"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestGateWaitWithoutPause(t *testing.T) {
	g := &gate{}

	start := time.Now()

	require.NoError(t, g.Wait(t.Context()))
	assert.Less(t, time.Since(start), 50*time.Millisecond)
}

func TestGateWaitsForPause(t *testing.T) {
	g := &gate{}
	g.Pause(100 * time.Millisecond)

	start := time.Now()

	require.NoError(t, g.Wait(t.Context()))
	assert.GreaterOrEqual(t, time.Since(start), 100*time.Millisecond)

	start = time.Now()

	require.NoError(t, g.Wait(t.Context()), "после паузы gate открыт")
	assert.Less(t, time.Since(start), 50*time.Millisecond)
}

func TestGateWaitCancelled(t *testing.T) {
	g := &gate{}
	g.Pause(time.Hour)

	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Millisecond)
	defer cancel()

	start := time.Now()

	require.ErrorIs(t, g.Wait(ctx), context.DeadlineExceeded)
	assert.Less(t, time.Since(start), 5*time.Second)
}

func TestGateWaitOnCancelledContext(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	cancel()

	require.ErrorIs(t, (&gate{}).Wait(ctx), context.Canceled)
}

func TestGateShorterPauseDoesNotShorten(t *testing.T) {
	g := &gate{}
	g.Pause(150 * time.Millisecond)
	g.Pause(time.Millisecond)

	start := time.Now()

	require.NoError(t, g.Wait(t.Context()))
	assert.GreaterOrEqual(t, time.Since(start), 140*time.Millisecond)
}

func TestGatePauseExtendedWhileWaiting(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		g := &gate{}
		g.Pause(60 * time.Millisecond)

		go func() {
			time.Sleep(20 * time.Millisecond)
			g.Pause(200 * time.Millisecond)
		}()

		start := time.Now()

		require.NoError(t, g.Wait(t.Context()))
		assert.Equal(t, 220*time.Millisecond, time.Since(start), "ожидающий видит продлённую паузу")
	})
}

func TestGateReleasesAllWaiters(t *testing.T) {
	g := &gate{}
	g.Pause(80 * time.Millisecond)

	const waiters = 8

	done := make(chan time.Duration, waiters)
	start := time.Now()

	for range waiters {
		go func() {
			_ = g.Wait(t.Context())
			done <- time.Since(start)
		}()
	}

	for range waiters {
		select {
		case waited := <-done:
			assert.GreaterOrEqual(t, waited, 80*time.Millisecond)
		case <-time.After(5 * time.Second):
			t.Fatal("ожидающий не был отпущен")
		}
	}
}
