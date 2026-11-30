package rb

import "slices"

type NetworkPhase string

const (
	NetworkBuild       NetworkPhase = "build"
	NetworkTest        NetworkPhase = "test"
	NetworkPostInstall NetworkPhase = "postinstall"
)

var networkPhases = []NetworkPhase{NetworkBuild, NetworkTest, NetworkPostInstall}

func newNetworkAccess() map[NetworkPhase]bool {
	allowed := map[NetworkPhase]bool{}
	for _, phase := range networkPhases {
		allowed[phase] = true
	}
	return allowed
}

func networkPhaseArgs(args []value) []NetworkPhase {
	var phases []NetworkPhase
	for _, name := range symListKeep(args) {
		phase := NetworkPhase(name[1:])
		if name[0] != ':' || !isNetworkPhase(phase) {
			fail("Unknown phase: %s", name)
		}
		phases = append(phases, phase)
	}
	return phases
}

func isNetworkPhase(phase NetworkPhase) bool {
	return slices.Contains(networkPhases, phase)
}

func (b *formulaB) setNetworkAccess(allow bool, args []value) {
	phases := networkPhaseArgs(args)
	if len(phases) == 0 {
		for _, phase := range networkPhases {
			b.network[phase] = allow
		}
		return
	}
	if allow {
		for _, phase := range networkPhases {
			b.network[phase] = false
		}
	}
	for _, phase := range phases {
		b.network[phase] = allow
	}
}

func (f *Formula) NetworkAccessAllowed(phase NetworkPhase) bool { return f.b.network[phase] }
