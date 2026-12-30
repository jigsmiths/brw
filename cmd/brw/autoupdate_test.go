package main

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/jigsmiths/brw/internal/tap"
)

func tapCheckedAgo(t *testing.T, prefix, name string, age time.Duration) {
	t.Helper()
	fetchHead := filepath.Join(tap.Dir(prefix, name), ".git", "FETCH_HEAD")
	if err := os.MkdirAll(filepath.Dir(fetchHead), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(fetchHead, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	at := time.Now().Add(-age)
	if err := os.Chtimes(fetchHead, at, at); err != nil {
		t.Fatal(err)
	}
}

type pulls struct {
	mu    sync.Mutex
	names []string
}

func (p *pulls) sorted() []string {
	p.mu.Lock()
	defer p.mu.Unlock()
	return slices.Sorted(slices.Values(p.names))
}

func stubPulls(t *testing.T, e *env, changed bool, pullErr error) *pulls {
	t.Helper()
	t.Setenv("HOMEBREW_NO_AUTO_UPDATE", "")
	t.Setenv("HOMEBREW_AUTO_UPDATE_SECS", "")
	p := &pulls{}
	e.pull = func(_ context.Context, tp tap.Tap) (bool, error) {
		p.mu.Lock()
		defer p.mu.Unlock()
		p.names = append(p.names, tp.Name)
		return changed, pullErr
	}
	return p
}

func autoUpdateEnv(t *testing.T, changed bool, pullErr error) (*env, *pulls) {
	t.Helper()
	e := &env{host: linux, client: apiServer(t), err: &bytes.Buffer{}}
	return e, stubPulls(t, e, changed, pullErr)
}

func TestAutoUpdatePullsStaleTaps(t *testing.T) {
	commands := map[string][]string{
		"outdated": nil,
		"upgrade":  nil,
		"install":  {"jq"},
	}
	for cmd, args := range commands {
		t.Run(cmd, func(t *testing.T) {
			s := newStore(t)
			s.formula(jqBottle(), nil, nil)
			e, prefix := s.env()
			p := stubPulls(t, e, false, nil)
			tapCheckedAgo(t, prefix, "u/stale", time.Hour)
			tapCheckedAgo(t, prefix, "u/fresh", time.Minute)
			if _, err := runCmd(t, e, cmd, append([]string{"-prefix", prefix}, args...)...); err != nil {
				t.Fatal(err)
			}
			if got := p.sorted(); !slices.Equal(got, []string{"u/stale"}) {
				t.Errorf("pulled %v, want only u/stale", got)
			}
		})
	}
}

func TestAutoUpdateChecksATapOncePerInterval(t *testing.T) {
	e, p := autoUpdateEnv(t, false, nil)
	prefix := t.TempDir()
	tapCheckedAgo(t, prefix, "u/stale", time.Hour)
	for range 2 {
		if _, err := runCmd(t, e, "outdated", "-prefix", prefix); err != nil {
			t.Fatal(err)
		}
	}
	if got := p.sorted(); !slices.Equal(got, []string{"u/stale"}) {
		t.Errorf("pulled %v, want u/stale once", got)
	}
}

func TestAutoUpdateChecksANeverFetchedCloneOnce(t *testing.T) {
	e, p := autoUpdateEnv(t, false, nil)
	prefix := t.TempDir()
	if err := os.MkdirAll(filepath.Join(tap.Dir(prefix, "u/cloned"), ".git"), 0o755); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if _, err := runCmd(t, e, "outdated", "-prefix", prefix); err != nil {
			t.Fatal(err)
		}
	}
	if got := p.sorted(); !slices.Equal(got, []string{"u/cloned"}) {
		t.Errorf("pulled %v, want u/cloned once", got)
	}
}

func TestAutoUpdateReportsUpdatedTapsOnStderr(t *testing.T) {
	e, _ := autoUpdateEnv(t, true, nil)
	prefix := t.TempDir()
	tapCheckedAgo(t, prefix, "u/stale", time.Hour)
	out, err := runCmd(t, e, "outdated", "-prefix", prefix)
	if err != nil || out != "" {
		t.Errorf("outdated = %q, %v", out, err)
	}
	if w := e.err.(*bytes.Buffer).String(); w != "Updated 1 tap (u/stale).\n" {
		t.Errorf("stderr = %q", w)
	}
}

func TestAutoUpdateOff(t *testing.T) {
	e, p := autoUpdateEnv(t, false, nil)
	t.Setenv("HOMEBREW_NO_AUTO_UPDATE", "1")
	prefix := t.TempDir()
	tapCheckedAgo(t, prefix, "u/stale", time.Hour)
	if _, err := runCmd(t, e, "outdated", "-prefix", prefix); err != nil {
		t.Fatal(err)
	}
	if got := p.sorted(); len(got) != 0 {
		t.Errorf("pulled %v with HOMEBREW_NO_AUTO_UPDATE set", got)
	}
}

func TestAutoUpdateInterval(t *testing.T) {
	e, p := autoUpdateEnv(t, false, nil)
	t.Setenv("HOMEBREW_AUTO_UPDATE_SECS", "1800")
	prefix := t.TempDir()
	tapCheckedAgo(t, prefix, "u/hour", time.Hour)
	tapCheckedAgo(t, prefix, "u/tenminutes", 10*time.Minute)
	if _, err := runCmd(t, e, "outdated", "-prefix", prefix); err != nil {
		t.Fatal(err)
	}
	if got := p.sorted(); !slices.Equal(got, []string{"u/hour"}) {
		t.Errorf("pulled %v, want only u/hour", got)
	}
}

func TestAutoUpdateSkipsTapsThatAreNotClones(t *testing.T) {
	e, p := autoUpdateEnv(t, false, nil)
	prefix := t.TempDir()
	if err := os.MkdirAll(tap.Dir(prefix, "u/plain"), 0o755); err != nil {
		t.Fatal(err)
	}
	if _, err := runCmd(t, e, "outdated", "-prefix", prefix); err != nil {
		t.Fatal(err)
	}
	if got := p.sorted(); len(got) != 0 {
		t.Errorf("pulled %v", got)
	}
}

func TestAutoUpdateFailureOnlyWarns(t *testing.T) {
	e, _ := autoUpdateEnv(t, false, errors.New("offline"))
	prefix := t.TempDir()
	tapCheckedAgo(t, prefix, "u/stale", time.Hour)
	if _, err := runCmd(t, e, "outdated", "-prefix", prefix); err != nil {
		t.Fatal(err)
	}
	if w := e.err.(*bytes.Buffer).String(); w != "Warning: could not update u/stale: offline\n" {
		t.Errorf("stderr = %q", w)
	}
}
