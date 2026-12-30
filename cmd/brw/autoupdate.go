package main

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"time"

	"github.com/jigsmiths/brw/internal/api"
	"github.com/jigsmiths/brw/internal/fsx"
	"github.com/jigsmiths/brw/internal/tap"
)

// Unlike brew, which waits a day unless a tap is named.
const tapUpdateInterval = 5 * time.Minute

func (e *env) autoUpdateTaps(ctx context.Context, prefix string) {
	if os.Getenv("HOMEBREW_NO_AUTO_UPDATE") != "" {
		return
	}
	interval := tapUpdateInterval
	if secs, err := strconv.Atoi(os.Getenv("HOMEBREW_AUTO_UPDATE_SECS")); err == nil && secs >= 0 {
		interval = time.Duration(secs) * time.Second
	}
	taps, err := tap.List(prefix)
	if err != nil {
		return
	}
	stale := slices.DeleteFunc(taps, func(t tap.Tap) bool { return !staleTap(t, interval) })
	if updated := e.pullTaps(ctx, prefix, stale); len(updated) > 0 {
		_, _ = fmt.Fprint(e.err, updateSummary(api.Update{}, api.Update{}, updated))
	}
}

// fetchHead is the file whose time says when the tap was last checked, to
// brew as well.
func fetchHead(t tap.Tap) string { return filepath.Join(t.Dir, ".git", "FETCH_HEAD") }

func staleTap(t tap.Tap, interval time.Duration) bool {
	if _, err := os.Stat(filepath.Join(t.Dir, ".git")); err != nil {
		return false
	}
	fi, err := os.Stat(fetchHead(t))
	if err != nil {
		return true
	}
	age := time.Since(fi.ModTime())
	return age < 0 || age >= interval
}

func markChecked(root *fsx.Root, t tap.Tap) error {
	if _, err := os.Stat(filepath.Join(t.Dir, ".git")); err != nil {
		return nil
	}
	now := time.Now()
	err := root.Chtimes(fetchHead(t), now, now)
	if errors.Is(err, fs.ErrNotExist) {
		// A clone that was never fetched has no FETCH_HEAD yet.
		return root.WriteFile(fetchHead(t), nil, 0o644)
	}
	return err
}
