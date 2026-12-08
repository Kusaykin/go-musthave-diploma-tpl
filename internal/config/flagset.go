package config

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"math"
	"strconv"
	"strings"
	"text/tabwriter"
	"time"
)

const maxSeconds = math.MaxInt64 / int64(time.Second)

var (
	errNotSeconds  = errors.New("ожидается целое число секунд без единиц измерения")
	errNotInt      = errors.New("ожидается целое число")
	errNotPositive = errors.New("значение должно быть больше нуля")
	errTooLarge    = errors.New("значение слишком велико")
	errBadLogLevel = errors.New("ожидается один из уровней: debug, info, warn, error")
)

type secondsValue struct {
	dst *time.Duration
}

func (v secondsValue) Set(s string) error {
	n, err := parsePositive(s, maxSeconds, errNotSeconds)
	if err != nil {
		return err
	}

	*v.dst = time.Duration(n) * time.Second

	return nil
}

func (v secondsValue) String() string {
	if v.dst == nil {
		return ""
	}

	return strconv.FormatInt(int64(*v.dst/time.Second), 10)
}

type boundedIntValue struct {
	dst *int
	max int
}

func (v boundedIntValue) Set(s string) error {
	n, err := parsePositive(s, int64(v.max), errNotInt)
	if err != nil {
		return err
	}

	*v.dst = int(n)

	return nil
}

func (v boundedIntValue) String() string {
	if v.dst == nil {
		return ""
	}

	return strconv.Itoa(*v.dst)
}

type logLevelValue struct {
	dst *string
}

func (v logLevelValue) Set(s string) error {
	lvl := strings.ToLower(s)

	switch lvl {
	case "debug", "info", "warn", "error":
		*v.dst = lvl

		return nil
	default:
		return errBadLogLevel
	}
}

func (v logLevelValue) String() string {
	if v.dst == nil {
		return ""
	}

	return *v.dst
}

func parsePositive(s string, limit int64, errFormat error) (int64, error) {
	n, err := strconv.ParseInt(s, 10, 64)

	switch {
	case errors.Is(err, strconv.ErrRange) && strings.HasPrefix(s, "-"):
		return 0, errNotPositive
	case errors.Is(err, strconv.ErrRange):
		return 0, errTooLarge
	case err != nil:
		return 0, errFormat
	case n <= 0:
		return 0, errNotPositive
	case n > limit:
		return 0, errTooLarge
	}

	return n, nil
}

type LookupEnv func(key string) (string, bool)

type flagSet struct {
	*flag.FlagSet
	envs []envVar
}

type envVar struct {
	name string
	flag *flag.Flag
}

func newFlagSet(name string, errOut io.Writer) *flagSet {
	fs := &flagSet{FlagSet: flag.NewFlagSet(name, flag.ContinueOnError)}
	fs.SetOutput(errOut)
	fs.Usage = fs.usage

	return fs
}

func (fs *flagSet) stringVar(dst *string, name, env, usage string) {
	fs.StringVar(dst, name, *dst, usage)
	fs.bindEnv(env, name)
}

func (fs *flagSet) secondsVar(dst *time.Duration, name, env, usage string) {
	fs.Var(secondsValue{dst: dst}, name, usage)
	fs.bindEnv(env, name)
}

func (fs *flagSet) boundedIntVar(dst *int, limit int, name, env, usage string) {
	fs.Var(boundedIntValue{dst: dst, max: limit}, name, usage)
	fs.bindEnv(env, name)
}

func (fs *flagSet) logLevelVar(dst *string, name, env, usage string) {
	fs.Var(logLevelValue{dst: dst}, name, usage)
	fs.bindEnv(env, name)
}

func (fs *flagSet) bindEnv(env, flagName string) {
	f := fs.Lookup(flagName)
	if f == nil {
		panic(fmt.Sprintf("config: переменная %s привязана к незарегистрированному флагу -%s", env, flagName))
	}

	fs.envs = append(fs.envs, envVar{name: env, flag: f})
}

func (fs *flagSet) usage() {
	out := fs.Output()

	fmt.Fprintf(out, "Usage of %s:\n", fs.Name())
	fs.PrintDefaults()

	fmt.Fprintln(out, "\nПеременные окружения (приоритетнее флагов):")

	w := tabwriter.NewWriter(out, 0, 0, 2, ' ', 0)
	for _, e := range fs.envs {
		_, usage := flag.UnquoteUsage(e.flag)
		fmt.Fprintf(w, "  %s\t%s (-%s)\n", e.name, usage, e.flag.Name)
	}

	w.Flush()
}

func (fs *flagSet) parse(args []string, lookup LookupEnv) error {
	if err := fs.Parse(args); err != nil {
		return err
	}

	if fs.NArg() > 0 {
		return fs.fail(fmt.Errorf("неизвестный аргумент: %q", fs.Arg(0)))
	}

	return fs.applyEnv(lookup)
}

func (fs *flagSet) applyEnv(lookup LookupEnv) error {
	if lookup == nil {
		return nil
	}

	for _, e := range fs.envs {
		v, ok := lookup(e.name)
		if !ok || v == "" {
			continue
		}

		if err := fs.Set(e.flag.Name, v); err != nil {
			err = fmt.Errorf("некорректное значение переменной %s: %w", e.name, err)
			fmt.Fprintln(fs.Output(), err)

			return err
		}
	}

	return nil
}

func (fs *flagSet) fail(err error) error {
	fmt.Fprintln(fs.Output(), err)
	fs.Usage()

	return err
}
