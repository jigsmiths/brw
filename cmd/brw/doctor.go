package main

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"slices"

	"github.com/jigsmiths/brw/internal/cellar"
	"github.com/jigsmiths/brw/internal/deps"
	"github.com/jigsmiths/brw/internal/doctor"
	"github.com/jigsmiths/brw/internal/sudo"
	"github.com/jigsmiths/brw/internal/ui"
)

const doctorHeader = "Please note that these warnings are just used to help the brw maintainers\n" +
	"with debugging if you file an issue. If everything you use brw for is\n" +
	"working fine: please don't worry or file an issue; just ignore this. Thanks!"

func doctorCommand(e *env, args []string) error {
	fs := newFlagSet(e, "doctor")
	prefixArg := prefixFlag(e, fs)
	listChecks := fs.Bool("list-checks", false, "list the checks that can be run individually")
	names, err := parse(fs, args)
	if err != nil {
		return err
	}
	all := doctor.Checks()
	if *listChecks {
		listed := slices.Clone(all)
		slices.SortFunc(listed, func(a, b doctor.Check) int { return cmp.Compare(a.Name, b.Name) })
		for _, c := range listed {
			if err := e.println(c.Name); err != nil {
				return err
			}
		}
		return nil
	}
	prefix, err := filepath.Abs(*prefixArg)
	if err != nil {
		return err
	}
	kegs, err := e.kegs(prefix)
	if err != nil {
		return err
	}
	env := doctor.Env{Prefix: cellar.Prefix(prefix), Kegs: kegs}

	selected := all
	var errs []error
	if len(names) > 0 {
		selected = nil
		for _, n := range names {
			i := slices.IndexFunc(all, func(c doctor.Check) bool { return c.Name == n })
			if i < 0 {
				errs = append(errs, brewError("No check available by the name: "+n))
				continue
			}
			selected = append(selected, all[i])
		}
	}

	failed, skipped, first := false, false, true
	var indexErr error
	for _, c := range selected {
		if c.NeedsIndex && env.Formula == nil && indexErr == nil {
			env.Formula, indexErr = e.doctorFormulas(prefix)
		}
		if c.NeedsIndex && indexErr != nil {
			_, _ = fmt.Fprintf(e.err, "Skipped %s: %v\n", c.Name, indexErr)
			skipped = true
			continue
		}
		warning := c.Run(env)
		if warning == "" {
			continue
		}
		failed = true
		if first && !e.quiet {
			header := doctorHeader
			if sudo.ColorEnabled(e.err) {
				header = ansiBold + header + ansiReset
			}
			_, _ = fmt.Fprintln(e.err, header)
		}
		first = false
		_, _ = fmt.Fprintln(e.err)
		ui.Warningf(e.err, "%s", warning)
	}
	if len(names) == 0 && !e.quiet {
		_, _ = fmt.Fprintln(e.err, "Skipped the rest of brew's checks. See brw doctor --list-checks for the ones brw runs.")
	}
	if failed {
		errs = append(errs, failedQuietly{})
	}
	if !e.quiet {
		if failed {
			if err := e.println(""); err != nil {
				return err
			}
		} else if len(errs) == 0 && !skipped {
			if err := e.println("Your system is ready to brew."); err != nil {
				return err
			}
		}
	}
	return errors.Join(errs...)
}

func (e *env) doctorFormulas(prefix string) (func(name, tap string) (doctor.Formula, bool), error) {
	idx, err := e.index(context.Background(), prefix)
	if err != nil {
		return nil, err
	}
	resolver, resolverErr := deps.NewResolver(idx, e.host)
	return func(name, tap string) (doctor.Formula, bool) {
		full := name
		if tap != "" && tap != coreFormulaTap {
			full = tap + "/" + name
		}
		f, ok := idx.Lookup(full)
		if !ok {
			return doctor.Formula{}, false
		}
		declared := func() []string {
			if resolverErr != nil {
				return nil
			}
			names, _ := resolver.Declared(f.Name)
			return names
		}
		return doctor.Formula{
			FullName:    full,
			KegOnlyHere: f.KegOnly && kegOnlyApplies(e.host.OS, f.KegOnlyReason.Reason),
			Declared:    declared,
		}, true
	}, nil
}

// kegOnlyApplies is KegOnlyReason#applicable?: macOS's own reasons hold only on macOS.
func kegOnlyApplies(hostOS, reason string) bool {
	return hostOS == "darwin" || !providedByMacOS(reason)
}
