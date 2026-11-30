package poststep

import (
	"os"
	"testing"
)

func unsetenv(t *testing.T, name string) {
	t.Helper()
	if err := os.Unsetenv(name); err != nil {
		t.Fatal(err)
	}
}

func TestPostInstallNetworkAllowedOrdersOverrideBeforeFormula(t *testing.T) {
	for _, tt := range []struct {
		env     string
		set     bool
		formula bool
		want    bool
	}{
		{set: false, formula: true, want: true},
		{set: false, formula: false, want: false},
		{env: "", set: true, formula: false, want: false},
		{env: "  \t", set: true, formula: false, want: false},
		{env: "allow", set: true, formula: false, want: true},
		{env: "deny", set: true, formula: true, want: false},
		{env: "ALLOW", set: true, formula: true, want: false},
		{env: " allow", set: true, formula: false, want: false},
	} {
		if tt.set {
			t.Setenv(postinstallNetwork, tt.env)
		} else {
			t.Setenv(postinstallNetwork, "")
			unsetenv(t, postinstallNetwork)
		}
		if got := PostInstallNetworkAllowed(tt.formula); got != tt.want {
			t.Errorf("%s=%q (set %v), formula allows %v: got %v, want %v", postinstallNetwork, tt.env, tt.set, tt.formula, got, tt.want)
		}
	}
}

func TestAPolicyStartsWithTheDefaultOfAFormulaWithoutDSL(t *testing.T) {
	t.Setenv(postinstallNetwork, "")
	unsetenv(t, postinstallNetwork)
	p := NewSandboxPolicy("/p", "/c", "/l", "/r", []string{"/x"}, nil, false, func(string) {})
	if !p.NetworkAccess {
		t.Error("a formula without the DSL, as the API serves it, may use the network")
	}
}
