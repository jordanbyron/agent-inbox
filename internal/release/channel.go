package release

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"slices"
	"strings"
)

// Channels are the ones bin/release knows, in the order it runs them when none is named.
var Channels = []string{"stable", "nightly"}

// Options are the flags and channels bin/release takes.
type Options struct {
	DryRun     bool
	FormulaTag string
	Channels   []string
}

// ParseArgs reads bin/release's arguments, which may put flags before or after the channels.
func ParseArgs(args []string) (Options, error) {
	var opts Options
	fs := flag.NewFlagSet("release", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	fs.BoolVar(&opts.DryRun, "dry-run", false, "show what each channel would do and change nothing remote")
	fs.StringVar(&opts.FormulaTag, "formula", "", "only move the stable Homebrew formula to this released `tag`")
	for {
		if err := fs.Parse(args); err != nil {
			return opts, fmt.Errorf("usage: bin/release [--dry-run] [--formula vX.Y.Z] [stable|nightly]...: %w", err)
		}
		if fs.NArg() == 0 {
			break
		}
		channel := fs.Arg(0)
		if !slices.Contains(Channels, channel) {
			return opts, fmt.Errorf("no channel %q: bin/release knows %s", channel, strings.Join(Channels, " and "))
		}
		if !slices.Contains(opts.Channels, channel) {
			opts.Channels = append(opts.Channels, channel)
		}
		args = fs.Args()[1:]
	}
	if opts.FormulaTag != "" {
		if slices.ContainsFunc(opts.Channels, func(c string) bool { return c != "stable" }) {
			return opts, errors.New("--formula moves the stable formula only")
		}
		opts.Channels = []string{"stable"}
	}
	if len(opts.Channels) == 0 {
		opts.Channels = Channels
	}
	return opts, nil
}

// Channel releases one channel, writing what it did to out.
type Channel func(out io.Writer) error

// RunChannels runs the named channels in turn, carrying on past one that fails, and
// returns an error naming every one that did.
func RunChannels(out io.Writer, names []string, channels map[string]Channel) error {
	var failed []string
	var errs []error
	for i, name := range names {
		if i > 0 {
			_, _ = fmt.Fprintln(out)
		}
		_, _ = fmt.Fprintf(out, "== %s\n", name)
		if err := channels[name](out); err != nil {
			_, _ = fmt.Fprintf(out, "%s failed: %v\n", name, err)
			failed = append(failed, name)
			errs = append(errs, fmt.Errorf("%s: %w", name, err))
		}
	}
	if len(names) > 1 {
		_, _ = fmt.Fprintln(out)
		for _, name := range names {
			outcome := "done"
			if slices.Contains(failed, name) {
				outcome = "FAILED"
			}
			_, _ = fmt.Fprintf(out, "%s: %s\n", name, outcome)
		}
	}
	if len(failed) > 0 {
		return fmt.Errorf("%s failed: %w", strings.Join(failed, " and "), errors.Join(errs...))
	}
	return nil
}
