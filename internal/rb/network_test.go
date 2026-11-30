package rb

import (
	"strings"
	"testing"
)

func TestNetworkAccessDSL(t *testing.T) {
	asBrewHost(t, "brewuser")
	phases := []NetworkPhase{NetworkBuild, NetworkTest, NetworkPostInstall}
	for _, tt := range []struct {
		name string
		body string
		want [3]bool
	}{
		{"default allows everything", "", [3]bool{true, true, true}},
		{"deny all", "deny_network_access!\n", [3]bool{false, false, false}},
		{"deny one phase", "deny_network_access! :postinstall\n", [3]bool{true, true, false}},
		{"deny a list", "deny_network_access! [:build, :test]\n", [3]bool{false, false, true}},
		{"allow all", "deny_network_access!\n  allow_network_access!\n", [3]bool{true, true, true}},
		{"allow one phase denies the rest", "allow_network_access! :build\n", [3]bool{true, false, false}},
		{"allow a list denies the rest", "allow_network_access! [:test, :postinstall]\n", [3]bool{false, true, true}},
		{"later calls build on earlier ones", "allow_network_access! :build\n  deny_network_access! :build\n", [3]bool{false, false, false}},
		{"allow after deny of one phase", "deny_network_access! :postinstall\n  allow_network_access! :postinstall\n", [3]bool{false, false, true}},
		{"inside a platform block", "on_macos do\n    deny_network_access! :postinstall\n  end\n", [3]bool{true, true, false}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			src := "class Tool < Formula\n  url \"https://example.com/tool-1.0.tar.gz\"\n  " + tt.body + "end\n"
			f, err := LoadFormula([]byte(src), "tool", "arm64_golden_gate")
			if err != nil {
				t.Fatal(err)
			}
			for i, phase := range phases {
				if got := f.NetworkAccessAllowed(phase); got != tt.want[i] {
					t.Errorf("NetworkAccessAllowed(%s) = %v, want %v", phase, got, tt.want[i])
				}
			}
		})
	}
}

func TestNetworkAccessUnknownPhase(t *testing.T) {
	asBrewHost(t, "brewuser")
	for _, call := range []string{"allow_network_access! :install", "deny_network_access! [:build, :nope]"} {
		src := "class Tool < Formula\n  url \"https://example.com/tool-1.0.tar.gz\"\n  " + call + "\nend\n"
		if _, err := LoadFormula([]byte(src), "tool", "arm64_golden_gate"); err == nil || !strings.Contains(err.Error(), "Unknown phase") {
			t.Errorf("%s: err = %v, want Unknown phase", call, err)
		}
	}
}
