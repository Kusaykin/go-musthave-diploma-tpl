package main

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/zap"
	"go.uber.org/zap/zaptest/observer"

	"github.com/DBoyev/go-musthave-diploma-tpl/internal/config"
)

func testConfig() config.Config {
	cfg := config.Default()
	cfg.DatabaseURI = "DATABASE-URI-MARKER"
	cfg.AccrualAddress = "http://accrual-host-marker:8081"

	return cfg
}

func TestServeLogsConfigWithoutSecrets(t *testing.T) {
	core, logs := observer.New(zap.InfoLevel)

	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	require.NoError(t, serve(ctx, testConfig(), zap.New(core)))

	entries := logs.All()
	require.Len(t, entries, 2)

	started := entries[0]
	assert.Equal(t, "gophermart started", started.Message)

	fields := started.ContextMap()
	assert.Equal(t, "localhost:8080", fields["run_address"])
	assert.Equal(t, true, fields["accrual_configured"])

	for _, e := range entries {
		for name, v := range e.ContextMap() {
			s, ok := v.(string)
			if !ok {
				continue
			}

			assert.NotContains(t, s, "MARKER", "поле %s не должно содержать секрет", name)
		}
	}
}

func TestStartupFieldsNotConfigured(t *testing.T) {
	core, logs := observer.New(zap.InfoLevel)

	zap.New(core).Info("test", startupFields(config.Default())...)

	fields := logs.All()[0].ContextMap()
	assert.Equal(t, false, fields["accrual_configured"])
}

func TestRunFailsOnInvalidDatabaseURI(t *testing.T) {
	core, logs := observer.New(zap.InfoLevel)

	err := run(t.Context(), testConfig(), zap.New(core))

	require.Error(t, err)
	assert.NotContains(t, err.Error(), "MARKER")
	assert.Empty(t, logs.All(), "сервис не должен стартовать без базы данных")
}

func TestRunFailsWithoutDatabase(t *testing.T) {
	cfg := config.Default()
	cfg.DatabaseURI = "host=127.0.0.1 port=1 dbname=gophermart sslmode=disable connect_timeout=1"

	err := run(t.Context(), cfg, zap.NewNop())

	assert.ErrorContains(t, err, "connect postgres")
}
