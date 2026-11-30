package rb

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const failingInstall = "class Tool < Formula\n  url \"https://example.com/tool-1.0.tar.gz\"\n  def install\n    system \"false\"\n    (prefix/\"after\").write \"ran\"\n  end\nend\n"

func installWith(t *testing.T, onRaise func(Raise) (RaiseDecision, error)) (string, []Raise, error) {
	t.Helper()
	asBrewHost(t, "brewuser")
	f, err := LoadFormula([]byte(failingInstall), "tool", "arm64_golden_gate")
	if err != nil {
		t.Fatal(err)
	}
	prefix := t.TempDir()
	var raised []Raise
	err = f.Install(&InstallEnv{Host: &dirHost{t: t}, Prefix: prefix, Buildpath: t.TempDir(), Location: "/tap/tool.rb",
		OnRaise: func(r Raise) (RaiseDecision, error) {
			raised = append(raised, r)
			return onRaise(r)
		}})
	return filepath.Join(prefix, "Cellar", "tool", "1.0", "after"), raised, err
}

func TestRaisingIsOfferedToTheHookBeforeItPanics(t *testing.T) {
	after, raised, err := installWith(t, func(Raise) (RaiseDecision, error) { return RaiseIt, nil })
	if err == nil || !strings.Contains(err.Error(), "failed executing: false") {
		t.Fatalf("err = %v", err)
	}
	if len(raised) != 1 || raised[0].Class != "BuildError" || !strings.HasPrefix(raised[0].Message, "failed executing: false") {
		t.Errorf("raised = %+v", raised)
	}
	if want := "/tap/tool.rb:in 'install'"; len(raised[0].Backtrace) == 0 || raised[0].Backtrace[0] != want {
		t.Errorf("backtrace = %v, want it to start with %q", raised[0].Backtrace, want)
	}
	if _, err := os.Stat(after); err == nil {
		t.Error("the install went on after the exception")
	}
}

func TestIgnoringAnExceptionResumesAfterTheRaise(t *testing.T) {
	after, raised, err := installWith(t, func(Raise) (RaiseDecision, error) { return IgnoreIt, nil })
	if err != nil {
		t.Fatalf("err = %v", err)
	}
	if len(raised) != 1 {
		t.Errorf("raised = %+v", raised)
	}
	if b, err := os.ReadFile(after); err != nil || string(b) != "ran" {
		t.Errorf("the statement after the failing one did not run: %q, %v", b, err)
	}
}

func TestTheHookCanReplaceTheException(t *testing.T) {
	replacement := errors.New("Aborted due to non-zero exit status (3)")
	_, _, err := installWith(t, func(Raise) (RaiseDecision, error) { return RaiseIt, replacement })
	if !errors.Is(err, replacement) {
		t.Errorf("err = %v, want the hook's error", err)
	}
}

func TestWithoutAHookAFailureRaisesAsItAlwaysDid(t *testing.T) {
	asBrewHost(t, "brewuser")
	f, err := LoadFormula([]byte(failingInstall), "tool", "arm64_golden_gate")
	if err != nil {
		t.Fatal(err)
	}
	err = f.Install(&InstallEnv{Host: &dirHost{t: t}, Prefix: t.TempDir(), Buildpath: t.TempDir()})
	if err == nil || !strings.Contains(err.Error(), "failed executing: false") {
		t.Errorf("err = %v", err)
	}
}
