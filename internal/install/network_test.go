package install

import (
	"errors"
	"os"
	"testing"

	"github.com/jigsmiths/brw/internal/api"
	"github.com/jigsmiths/brw/internal/rb"
)

func tapFormulaSource(t *testing.T, body string) Source {
	t.Helper()
	code := []byte("class Tool < Formula\n  url \"https://example.com/tool-1.0.tar.gz\"\n  " + body + "\nend\n")
	f, err := rb.LoadFormula(code, "tool", "arm64_tahoe")
	if err != nil {
		t.Fatal(err)
	}
	return Source{Formula: f, Code: code}
}

func TestPostInstallSandboxFollowsTheFormulaDSL(t *testing.T) {
	t.Setenv("HOMEBREW_FORMULA_POSTINSTALL_NETWORK", "")
	if err := os.Unsetenv("HOMEBREW_FORMULA_POSTINSTALL_NETWORK"); err != nil {
		t.Fatal(err)
	}
	for _, tt := range []struct {
		name   string
		tap    string
		source string
		want   bool
	}{
		{"deny_network_access! in a tap formula", "me/tap", "deny_network_access! :postinstall", false},
		{"deny_network_access! of another phase", "me/tap", "deny_network_access! :build", true},
		{"allow_network_access! of another phase denies the rest", "me/tap", "allow_network_access! :build", false},
		{"no DSL", "me/tap", "", true},
		{"core formulae carry no DSL", "homebrew/core", "deny_network_access!", true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			e := newEnv(t)
			e.in.LoadSource = func(*api.Formula) (Source, error) { return tapFormulaSource(t, tt.source), nil }
			f := formulaJSON(t, "tool", map[string]any{"tap": tt.tap, "full_name": tt.tap + "/tool"})
			pctx, err := e.in.postInstallContext(f, "Cellar/tool/1.0")
			if err != nil {
				t.Fatal(err)
			}
			if got := pctx.SandboxPolicy.NetworkAccess; got != tt.want {
				t.Errorf("network access = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestPostInstallEnvironmentOverrideBeatsTheFormulaDSL(t *testing.T) {
	for override, want := range map[string]bool{"allow": true, "deny": false} {
		t.Run(override, func(t *testing.T) {
			t.Setenv("HOMEBREW_FORMULA_POSTINSTALL_NETWORK", override)
			e := newEnv(t)
			source := "deny_network_access!"
			if !want {
				source = "allow_network_access!"
			}
			e.in.LoadSource = func(*api.Formula) (Source, error) { return tapFormulaSource(t, source), nil }
			f := formulaJSON(t, "tool", map[string]any{"tap": "me/tap", "full_name": "me/tap/tool"})
			pctx, err := e.in.postInstallContext(f, "Cellar/tool/1.0")
			if err != nil {
				t.Fatal(err)
			}
			if got := pctx.SandboxPolicy.NetworkAccess; got != want {
				t.Errorf("network access = %v, want %v", got, want)
			}
		})
	}
}

func TestPostInstallWithAnUnloadableTapFormulaIsAnError(t *testing.T) {
	e := newEnv(t)
	broken := errors.New("no such file")
	e.in.LoadSource = func(*api.Formula) (Source, error) { return Source{}, broken }
	f := formulaJSON(t, "tool", map[string]any{"tap": "me/tap", "full_name": "me/tap/tool"})
	if _, err := e.in.postInstallContext(f, "Cellar/tool/1.0"); !errors.Is(err, broken) {
		t.Errorf("err = %v, want %v", err, broken)
	}
}
