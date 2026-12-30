package main

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/jigsmiths/brw/internal/api"
	"github.com/jigsmiths/brw/internal/fsx"
	"github.com/jigsmiths/brw/internal/tap"
	"github.com/jigsmiths/brw/internal/ui"
)

func updateCommand(e *env, args []string) error {
	fs := newFlagSet(e, "update")
	prefix := prefixFlag(e, fs)
	rest, err := parse(fs, args)
	if err != nil {
		return err
	}
	if len(rest) > 0 {
		return errors.New("usage: brw update")
	}
	c, err := e.apiClient()
	if err != nil {
		return err
	}
	formulae, err := c.Refresh(context.Background())
	if err != nil {
		return err
	}
	casks, err := c.RefreshCasks(context.Background())
	if err != nil {
		return err
	}
	taps, err := tap.List(*prefix)
	if err != nil {
		return err
	}
	_, err = fmt.Fprint(e.out, updateSummary(formulae, casks, e.pullTaps(context.Background(), *prefix, taps)))
	return err
}

func (e *env) pullTaps(ctx context.Context, prefix string, taps []tap.Tap) []string {
	type result struct {
		changed bool
		err     error
	}
	results := make([]result, len(taps))
	slots := make(chan struct{}, maxPulls)
	var wg sync.WaitGroup
	var tokenRejected atomic.Bool
	for i, t := range taps {
		if t.Name == "homebrew/core" {
			continue // read from the API, as brew does unless told not to
		}
		wg.Go(func() {
			slots <- struct{}{}
			defer func() { <-slots }()
			changed, err := e.pullTap(ctx, t, &tokenRejected)
			results[i] = result{changed, err}
		})
	}
	wg.Wait()
	if tokenRejected.Load() {
		ui.Warningf(e.err, "GitHub rejected HOMEBREW_GITHUB_API_TOKEN; checking taps without it")
	}
	var updated []string
	var checked []tap.Tap
	for i, r := range results {
		if r.err != nil {
			ui.Warningf(e.err, "could not update %s: %v", taps[i].Name, r.err)
			continue
		}
		checked = append(checked, taps[i])
		if r.changed {
			updated = append(updated, taps[i].Name)
		}
	}
	if len(checked) > 0 {
		err := withRoot(prefix, "", func(root *fsx.Root) error {
			var errs []error
			for _, t := range checked {
				errs = append(errs, markChecked(root, t))
			}
			return errors.Join(errs...)
		})
		if err != nil {
			ui.Warningf(e.err, "could not record the tap check: %v", err)
		}
	}
	return updated
}

const maxPulls = 8

func (e *env) pullTap(ctx context.Context, t tap.Tap, tokenRejected *atomic.Bool) (bool, error) {
	if e.pull != nil {
		return e.pull(ctx, t)
	}
	api := cmp.Or(e.githubAPI, tap.GitHubAPI)
	unchanged, rejected := tap.Unchanged(ctx, http.DefaultClient, api, t)
	if rejected {
		tokenRejected.Store(true)
	}
	if unchanged {
		return false, nil
	}
	return tap.Pull(ctx, t)
}

func updateSummary(formulae, casks api.Update, taps []string) string {
	if !formulae.Changed && !casks.Changed && len(taps) == 0 {
		return "Already up-to-date.\n"
	}
	s := listingSummary("formula", "formulae", formulae) + listingSummary("cask", "casks", casks)
	if len(taps) > 0 {
		s += fmt.Sprintf("Updated %d %s (%s).\n", len(taps), plural(len(taps), "tap", "taps"), sentence(taps))
	}
	return s
}

func listingSummary(kind, plural string, up api.Update) string {
	if !up.Changed {
		return ""
	}
	s := fmt.Sprintf("Updated the %s listing: %d %s", kind, up.Total, plural)
	var parts []string
	if n := len(up.Added); n > 0 {
		parts = append(parts, fmt.Sprintf("+%d new", n))
	}
	if n := len(up.Removed); n > 0 {
		parts = append(parts, fmt.Sprintf("-%d removed", n))
	}
	if len(parts) > 0 {
		s += " (" + strings.Join(parts, ", ") + ")"
	}
	return s + "\n"
}
