package config

import (
	"io"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestBindEnvUnknownFlagPanics(t *testing.T) {
	fs := newFlagSet("test", io.Discard)

	assert.Panics(t, func() { fs.bindEnv("RUN_ADDRESS", "a") })
}

func TestParseWithoutLookup(t *testing.T) {
	addr := "default"

	fs := newFlagSet("test", io.Discard)
	fs.stringVar(&addr, "a", "RUN_ADDRESS", "адрес")

	require.NoError(t, fs.parse([]string{"-a=flag"}, nil))
	assert.Equal(t, "flag", addr)
}
