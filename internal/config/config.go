package config

import (
	"errors"
	"flag"
	"io"
	"net/url"
	"strings"
	"time"
)

const (
	DefaultRunAddress          = "localhost:8080"
	DefaultLogLevel            = "info"
	DefaultAccrualPollInterval = time.Second
	DefaultAccrualWorkers      = 4
	MaxAccrualWorkers          = 64

	envRunAddress     = "RUN_ADDRESS"
	envDatabaseURI    = "DATABASE_URI"
	envAccrualAddress = "ACCRUAL_SYSTEM_ADDRESS"
	envAuthSecret     = "AUTH_SECRET"
	envLogLevel       = "LOG_LEVEL"

	envAccrualPollInterval = "ACCRUAL_POLL_INTERVAL"
	envAccrualWorkers      = "ACCRUAL_WORKERS"
)

var (
	ErrNoDatabaseURI = errors.New("не задана строка подключения к базе данных: флаг -d или переменная " + envDatabaseURI)

	errBadAccrualAddress = errors.New("некорректный адрес системы accrual: ожидается хост:порт или URL со схемой http(s)")
)

type Config struct {
	RunAddress     string
	DatabaseURI    string
	AccrualAddress string
	AuthSecret     string
	LogLevel       string

	AccrualPollInterval time.Duration
	AccrualWorkers      int
}

func Default() Config {
	return Config{
		RunAddress:          DefaultRunAddress,
		LogLevel:            DefaultLogLevel,
		AccrualPollInterval: DefaultAccrualPollInterval,
		AccrualWorkers:      DefaultAccrualWorkers,
	}
}

func Load(args []string, lookup LookupEnv, errOut io.Writer) (Config, error) {
	cfg := Default()

	fs := newFlagSet("gophermart", errOut)
	fs.stringVar(&cfg.RunAddress, "a", envRunAddress, "`адрес` и порт запуска сервиса")
	fs.stringVar(&cfg.DatabaseURI, "d", envDatabaseURI, "`строка` подключения к PostgreSQL (обязательна)")
	fs.stringVar(&cfg.AccrualAddress, "r", envAccrualAddress, "`адрес` системы расчёта начислений")
	fs.stringVar(&cfg.AuthSecret, "s", envAuthSecret, "`ключ` подписи токенов (пусто — случайный при каждом запуске)")
	fs.logLevelVar(&cfg.LogLevel, "l", envLogLevel,
		"`уровень` логирования: debug, info, warn, error")
	fs.secondsVar(&cfg.AccrualPollInterval, "p", envAccrualPollInterval,
		"период опроса системы расчёта начислений, `секунды`")
	fs.boundedIntVar(&cfg.AccrualWorkers, MaxAccrualWorkers, "w", envAccrualWorkers,
		"`число` воркеров опроса системы расчёта начислений, от 1 до 64")

	if err := fs.parse(args, lookup); err != nil {
		return Config{}, err
	}

	if cfg.DatabaseURI == "" {
		return Config{}, fs.fail(ErrNoDatabaseURI)
	}

	accrual, err := normalizeAccrualAddress(cfg.AccrualAddress)
	if err != nil {
		return Config{}, fs.fail(err)
	}

	cfg.AccrualAddress = accrual

	return cfg, nil
}

func normalizeAccrualAddress(addr string) (string, error) {
	addr = strings.TrimSpace(addr)
	if addr == "" {
		return "", nil
	}

	if !strings.Contains(addr, "://") {
		addr = "http://" + addr
	}

	u, err := url.Parse(addr)
	if err != nil {
		return "", errBadAccrualAddress
	}

	if (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" {
		return "", errBadAccrualAddress
	}

	return strings.TrimRight(u.String(), "/"), nil
}

func ExitCode(err error) int {
	if err == nil || errors.Is(err, flag.ErrHelp) {
		return 0
	}

	return 2
}
