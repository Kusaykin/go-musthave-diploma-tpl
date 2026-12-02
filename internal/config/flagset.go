package config

import (
	"flag"
	"fmt"
	"io"
	"text/tabwriter"
)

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
