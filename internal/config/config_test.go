package config

import (
	"bytes"
	"errors"
	"flag"
	"io"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const testDSN = "dbname=test"

func envMap(m map[string]string) LookupEnv {
	return func(key string) (string, bool) {
		v, ok := m[key]
		return v, ok
	}
}

func TestDefault(t *testing.T) {
	assert.Equal(t, Config{
		RunAddress:          "localhost:8080",
		LogLevel:            "info",
		AccrualPollInterval: time.Second,
		AccrualWorkers:      4,
	}, Default())
}

func TestLoadDefaults(t *testing.T) {
	cfg, err := Load([]string{"-d", testDSN}, nil, io.Discard)

	require.NoError(t, err)

	want := Default()
	want.DatabaseURI = testDSN
	assert.Equal(t, want, cfg)
}

func TestLoadSources(t *testing.T) {
	const sample = "sample"

	full := Config{
		RunAddress:     "example:9090",
		DatabaseURI:    testDSN,
		AccrualAddress: "http://accrual:8081",
		AuthSecret:     sample,
		LogLevel:       "debug",

		AccrualPollInterval: 5 * time.Second,
		AccrualWorkers:      8,
	}

	fullArgs := []string{"-a=example:9090", "-d", testDSN, "-r=http://accrual:8081", "-s", sample, "-l=debug", "-p=5", "-w=8"}

	fullEnv := map[string]string{
		"RUN_ADDRESS":            "example:9090",
		"DATABASE_URI":           testDSN,
		"ACCRUAL_SYSTEM_ADDRESS": "http://accrual:8081",
		envAuthSecret:            sample,
		"LOG_LEVEL":              "debug",
		"ACCRUAL_POLL_INTERVAL":  "5",
		"ACCRUAL_WORKERS":        "8",
	}

	emptyEnv := map[string]string{
		"RUN_ADDRESS":            "",
		"DATABASE_URI":           "",
		"ACCRUAL_SYSTEM_ADDRESS": "",
		envAuthSecret:            "",
		"LOG_LEVEL":              "",
		"ACCRUAL_POLL_INTERVAL":  "",
		"ACCRUAL_WORKERS":        "",
	}

	tests := []struct {
		name string
		args []string
		env  map[string]string
		want Config
	}{
		{name: "только флаги", args: fullArgs, want: full},
		{name: "только окружение", env: fullEnv, want: full},
		{
			name: "окружение приоритетнее флага",
			args: []string{"-a=flag:1", "-d=dbname=flag", "-r=http://flag:1", "-s=flag", "-l=error", "-p=30", "-w=2"},
			env:  fullEnv,
			want: full,
		},
		{name: "пустая переменная не перекрывает флаг", args: fullArgs, env: emptyEnv, want: full},
		{
			name: "часть из флагов, часть из окружения",
			args: []string{"-a=example:9090"},
			env:  map[string]string{"DATABASE_URI": testDSN},
			want: Config{
				RunAddress:          "example:9090",
				DatabaseURI:         testDSN,
				LogLevel:            "info",
				AccrualPollInterval: time.Second,
				AccrualWorkers:      4,
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cfg, err := Load(tt.args, envMap(tt.env), io.Discard)

			require.NoError(t, err)
			assert.Equal(t, tt.want, cfg)
		})
	}
}

func TestLoadAccrualAddress(t *testing.T) {
	tests := []struct {
		name string
		in   string
		want string
	}{
		{"не задан", "", ""},
		{"только пробелы", "  ", ""},
		{"хост и порт без схемы", "localhost:8081", "http://localhost:8081"},
		{"со схемой http", "http://localhost:8081", "http://localhost:8081"},
		{"со схемой https", "https://accrual.example", "https://accrual.example"},
		{"завершающий слеш убирается", "http://localhost:8081/", "http://localhost:8081"},
		{"путь сохраняется", "http://gateway/accrual/", "http://gateway/accrual"},
		{"пробелы по краям", " localhost:8081 ", "http://localhost:8081"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cfg, err := Load([]string{"-d", testDSN, "-r", tt.in}, nil, io.Discard)

			require.NoError(t, err)
			assert.Equal(t, tt.want, cfg.AccrualAddress)
		})
	}
}

func TestLoadLogLevel(t *testing.T) {
	tests := []struct {
		in   string
		want string
	}{
		{"debug", "debug"},
		{"info", "info"},
		{"warn", "warn"},
		{"error", "error"},
		{"DEBUG", "debug"},
		{"Warn", "warn"},
	}

	for _, tt := range tests {
		t.Run(tt.in, func(t *testing.T) {
			cfg, err := Load([]string{"-d", testDSN}, envMap(map[string]string{"LOG_LEVEL": tt.in}), io.Discard)

			require.NoError(t, err)
			assert.Equal(t, tt.want, cfg.LogLevel)
		})
	}
}

func TestLoadErrors(t *testing.T) {
	tests := []struct {
		name     string
		args     []string
		env      map[string]string
		wantErr  error
		wantText string
	}{
		{name: "нет строки подключения", wantErr: ErrNoDatabaseURI},
		{name: "неизвестный флаг", args: []string{"-d", testDSN, "-x=1"}},
		{name: "лишний позиционный аргумент", args: []string{"-d", testDSN, "мусор"}},
		{name: "accrual: неподдерживаемая схема", args: []string{"-d", testDSN, "-r=ftp://host"}, wantErr: errBadAccrualAddress},
		{name: "accrual: нет хоста", args: []string{"-d", testDSN, "-r=http://"}, wantErr: errBadAccrualAddress},
		{name: "accrual: учётные данные в адресе", args: []string{"-d", testDSN, "-r=http://name@host"}, wantErr: errBadAccrualAddress},
		{name: "accrual: параметры запроса", args: []string{"-d", testDSN, "-r=http://host?x=1"}, wantErr: errBadAccrualAddress},
		{name: "accrual: не разбирается", args: []string{"-d", testDSN, "-r=http://ho st"}, wantErr: errBadAccrualAddress},
		{name: "интервал с единицами", args: []string{"-d", testDSN, "-p=1s"}, wantText: errNotSeconds.Error()},
		{name: "нулевой интервал", args: []string{"-d", testDSN, "-p=0"}, wantText: errNotPositive.Error()},
		{name: "ноль воркеров", args: []string{"-d", testDSN, "-w=0"}, wantText: errNotPositive.Error()},
		{name: "слишком много воркеров", args: []string{"-d", testDSN, "-w=65"}, wantText: errTooLarge.Error()},
		{name: "неизвестный уровень логирования", args: []string{"-d", testDSN, "-l=verbose"}, wantText: errBadLogLevel.Error()},
		{name: "уровень dpanic не поддерживается", args: []string{"-d", testDSN, "-l=dpanic"}, wantText: errBadLogLevel.Error()},
		{name: "уровень fatal не поддерживается", args: []string{"-d", testDSN, "-l=fatal"}, wantText: errBadLogLevel.Error()},
		{name: "пустой уровень логирования", args: []string{"-d", testDSN, "-l="}, wantText: errBadLogLevel.Error()},
		{
			name:    "уровень логирования из окружения некорректен",
			args:    []string{"-d", testDSN},
			env:     map[string]string{"LOG_LEVEL": "trace"},
			wantErr: errBadLogLevel,
		},
		{name: "воркеры не число", args: []string{"-d", testDSN, "-w=many"}, wantText: errNotInt.Error()},
		{
			name:    "интервал из окружения с единицами",
			args:    []string{"-d", testDSN},
			env:     map[string]string{"ACCRUAL_POLL_INTERVAL": "10s"},
			wantErr: errNotSeconds,
		},
		{
			name:    "отрицательный интервал из окружения",
			args:    []string{"-d", testDSN},
			env:     map[string]string{"ACCRUAL_POLL_INTERVAL": "-1"},
			wantErr: errNotPositive,
		},
		{
			name:    "ноль воркеров из окружения",
			args:    []string{"-d", testDSN},
			env:     map[string]string{"ACCRUAL_WORKERS": "0"},
			wantErr: errNotPositive,
		},
		{
			name:    "слишком много воркеров из окружения",
			args:    []string{"-d", testDSN},
			env:     map[string]string{"ACCRUAL_WORKERS": "65"},
			wantErr: errTooLarge,
		},
		{
			name:    "accrual из окружения некорректен",
			args:    []string{"-d", testDSN},
			env:     map[string]string{"ACCRUAL_SYSTEM_ADDRESS": "ftp://host"},
			wantErr: errBadAccrualAddress,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var out bytes.Buffer

			cfg, err := Load(tt.args, envMap(tt.env), &out)

			require.Error(t, err)
			assert.Equal(t, Config{}, cfg)
			assert.NotEmpty(t, out.String(), "ошибка должна быть выведена пользователю")
			assert.Equal(t, 2, ExitCode(err))

			if tt.wantErr != nil {
				assert.ErrorIs(t, err, tt.wantErr)
			}

			if tt.wantText != "" {
				assert.ErrorContains(t, err, tt.wantText)
			}
		})
	}
}

func TestLoadHelp(t *testing.T) {
	var out bytes.Buffer

	_, err := Load([]string{"-h"}, nil, &out)

	require.ErrorIs(t, err, flag.ErrHelp)
	assert.Equal(t, 0, ExitCode(err))

	for _, want := range []string{"-a", "-d", "-r", "-s", "RUN_ADDRESS", "DATABASE_URI", "ACCRUAL_SYSTEM_ADDRESS", envAuthSecret,
		"-l", "LOG_LEVEL", "-p", "-w", "ACCRUAL_POLL_INTERVAL", "ACCRUAL_WORKERS"} {
		assert.Contains(t, out.String(), want)
	}
}

func TestLoadErrorsDoNotLeakValues(t *testing.T) {
	const marker = "MARKER-VALUE"

	tests := []struct {
		name string
		args []string
		env  map[string]string
	}{
		{"строка подключения из флага", []string{"-d", marker, "-r=ftp://host"}, nil},
		{"строка подключения из окружения", []string{"-r=ftp://host"}, map[string]string{"DATABASE_URI": marker}},
		{"ключ подписи из флага", []string{"-d", testDSN, "-s", marker, "-r=ftp://host"}, nil},
		{"ключ подписи из окружения", []string{"-d", testDSN, "-r=ftp://host"}, map[string]string{envAuthSecret: marker}},
		{"некорректный адрес accrual", []string{"-d", testDSN, "-r", "ftp://" + marker}, nil},
		{"некорректный интервал из окружения", []string{"-d", testDSN}, map[string]string{"ACCRUAL_POLL_INTERVAL": marker}},
		{"некорректное число воркеров из окружения", []string{"-d", testDSN}, map[string]string{"ACCRUAL_WORKERS": marker}},
		{"некорректный уровень логирования из окружения", []string{"-d", testDSN}, map[string]string{"LOG_LEVEL": marker}},
		{"некорректная переменная", []string{"-d", testDSN}, map[string]string{"ACCRUAL_SYSTEM_ADDRESS": "ftp://" + marker}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var out bytes.Buffer

			_, err := Load(tt.args, envMap(tt.env), &out)

			require.Error(t, err)
			assert.NotContains(t, out.String(), marker)
			assert.NotContains(t, err.Error(), marker)
		})
	}
}

func TestExitCode(t *testing.T) {
	tests := []struct {
		name string
		err  error
		want int
	}{
		{"успех", nil, 0},
		{"запрос справки", flag.ErrHelp, 0},
		{"обёрнутый запрос справки", errors.Join(flag.ErrHelp), 0},
		{"ошибка разбора", errors.New("неизвестный флаг"), 2},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assert.Equal(t, tt.want, ExitCode(tt.err))
		})
	}
}
