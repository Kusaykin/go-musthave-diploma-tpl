package logger

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/zap"
)

func TestNewJSON(t *testing.T) {
	log, err := NewJSON("warn")
	require.NoError(t, err)

	assert.False(t, log.Core().Enabled(zap.InfoLevel))
	assert.True(t, log.Core().Enabled(zap.WarnLevel))
	assert.True(t, log.Core().Enabled(zap.ErrorLevel))
}

func TestNewJSONUnknownLevel(t *testing.T) {
	log, err := NewJSON("loud")

	require.Error(t, err)
	assert.Nil(t, log)
}
