package protoreserved

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"slices"
)

const (
	exitClean      = 0
	exitViolations = 1
	exitUnknown    = 2
)

type options struct {
	current             string
	baselines           []string
	history             []string
	files               []string
	noProductionHistory bool
}

func Run(args []string, stdout, stderr io.Writer) int {
	opts, err := parseOptions(args, stderr)
	if errors.Is(err, flag.ErrHelp) {
		return exitClean
	}
	if err != nil {
		return exitUnknown
	}

	findings, err := check(opts)
	if err != nil {
		fmt.Fprintln(stderr, err)
		return exitUnknown
	}
	for _, finding := range findings {
		if _, err := fmt.Fprintln(stdout, finding); err != nil {
			fmt.Fprintln(stderr, err)
			return exitUnknown
		}
	}
	if len(findings) > 0 {
		return exitViolations
	}
	return exitClean
}

func parseOptions(args []string, stderr io.Writer) (options, error) {
	var opts options
	flags := flag.NewFlagSet("slopcheck proto-reserved", flag.ContinueOnError)
	flags.SetOutput(stderr)
	flags.Usage = func() {
		fmt.Fprintln(stderr, "Usage: slopcheck proto-reserved --current CUR.binpb (--baseline PROD.binpb [--baseline ...] [--history OLD.binpb ...] | --no-production-history) --file EXACT_DESCRIPTOR_PATH.proto [--file ...]")
		flags.PrintDefaults()
	}
	flags.Func("current", "current binary FileDescriptorSet", func(value string) error {
		if value == "" || opts.current != "" {
			return errors.New("--current requires one nonempty path")
		}
		opts.current = value
		return nil
	})
	flags.Func("baseline", "applicable production binary FileDescriptorSet (repeatable)", appendUnique(&opts.baselines))
	flags.Func("history", "additional previously deployed binary FileDescriptorSet (repeatable)", appendUnique(&opts.history))
	flags.Func("file", "exact current descriptor file name (repeatable)", appendUnique(&opts.files))
	flags.BoolVar(&opts.noProductionHistory, "no-production-history", false, "assert verified absence of production history")
	if err := flags.Parse(args); err != nil {
		return options{}, err
	}
	if err := opts.validate(flags.Args()); err != nil {
		fmt.Fprintln(stderr, err)
		return options{}, err
	}
	return opts, nil
}

func (opts options) validate(positional []string) error {
	if len(positional) != 0 {
		return fmt.Errorf("unexpected positional arguments: %q", positional)
	}
	if opts.current == "" || len(opts.files) == 0 {
		return errors.New("--current and at least one --file are required")
	}
	if opts.noProductionHistory {
		if len(opts.baselines) > 0 || len(opts.history) > 0 {
			return errors.New("--no-production-history cannot be combined with --baseline or --history")
		}
	} else if len(opts.baselines) == 0 {
		return errors.New("at least one --baseline or explicit --no-production-history is required")
	}
	for _, input := range opts.history {
		if slices.Contains(opts.baselines, input) {
			return fmt.Errorf("descriptor input %q is both a baseline and history", input)
		}
	}
	if slices.Contains(opts.baselines, opts.current) || slices.Contains(opts.history, opts.current) {
		return fmt.Errorf("current input %q is also a production input", opts.current)
	}
	return nil
}

func appendUnique(values *[]string) func(string) error {
	return func(value string) error {
		if value == "" {
			return errors.New("empty path")
		}
		if slices.Contains(*values, value) {
			return fmt.Errorf("duplicate path %q", value)
		}
		*values = append(*values, value)
		return nil
	}
}
