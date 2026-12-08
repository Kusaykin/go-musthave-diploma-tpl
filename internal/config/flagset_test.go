package config

import (
	"io"
	"strconv"
	"testing"
	"time"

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

func TestSecondsValue(t *testing.T) {
	tests := []struct {
		in      string
		want    time.Duration
		wantErr error
	}{
		{in: "1", want: time.Second},
		{in: "5", want: 5 * time.Second},
		{in: "+5", want: 5 * time.Second},
		{in: "3600", want: time.Hour},
		{in: strconv.FormatInt(maxSeconds, 10), want: time.Duration(maxSeconds) * time.Second},
		{in: strconv.FormatInt(maxSeconds+1, 10), wantErr: errTooLarge},
		{in: "9223372036854775807", wantErr: errTooLarge},
		{in: "9223372036854775808", wantErr: errTooLarge},
		{in: "99999999999999999999999", wantErr: errTooLarge},
		{in: "0", wantErr: errNotPositive},
		{in: "-1", wantErr: errNotPositive},
		{in: "-99999999999999999999999", wantErr: errNotPositive},
		{in: "", wantErr: errNotSeconds},
		{in: "10s", wantErr: errNotSeconds},
		{in: "1.5", wantErr: errNotSeconds},
		{in: " 5", wantErr: errNotSeconds},
		{in: "five", wantErr: errNotSeconds},
	}

	for _, tt := range tests {
		t.Run(tt.in, func(t *testing.T) {
			const initial = 42 * time.Second

			got := initial
			err := secondsValue{dst: &got}.Set(tt.in)

			if tt.wantErr != nil {
				require.ErrorIs(t, err, tt.wantErr)
				assert.Equal(t, initial, got, "при ошибке значение не меняется")

				if tt.in != "" {
					assert.NotContains(t, err.Error(), tt.in, "ошибка не содержит значение")
				}

				return
			}

			require.NoError(t, err)
			assert.Equal(t, tt.want, got)
		})
	}
}

func TestSecondsValueString(t *testing.T) {
	d := 90 * time.Second

	assert.Equal(t, "90", secondsValue{dst: &d}.String())
	assert.Empty(t, secondsValue{}.String())
}

func TestBoundedIntValue(t *testing.T) {
	const limit = 64

	tests := []struct {
		in      string
		want    int
		wantErr error
	}{
		{in: "1", want: 1},
		{in: "4", want: 4},
		{in: "64", want: 64},
		{in: "65", wantErr: errTooLarge},
		{in: "9223372036854775807", wantErr: errTooLarge},
		{in: "99999999999999999999999", wantErr: errTooLarge},
		{in: "0", wantErr: errNotPositive},
		{in: "-3", wantErr: errNotPositive},
		{in: "-99999999999999999999999", wantErr: errNotPositive},
		{in: "", wantErr: errNotInt},
		{in: "2.5", wantErr: errNotInt},
		{in: "many", wantErr: errNotInt},
		{in: "4 ", wantErr: errNotInt},
	}

	for _, tt := range tests {
		t.Run(tt.in, func(t *testing.T) {
			const initial = 7

			got := initial
			err := boundedIntValue{dst: &got, max: limit}.Set(tt.in)

			if tt.wantErr != nil {
				require.ErrorIs(t, err, tt.wantErr)
				assert.Equal(t, initial, got, "при ошибке значение не меняется")

				if tt.in != "" {
					assert.NotContains(t, err.Error(), tt.in, "ошибка не содержит значение")
				}

				return
			}

			require.NoError(t, err)
			assert.Equal(t, tt.want, got)
		})
	}
}

func TestBoundedIntValueString(t *testing.T) {
	n := 8

	assert.Equal(t, "8", boundedIntValue{dst: &n, max: 64}.String())
	assert.Empty(t, boundedIntValue{}.String())
}
