package sandbox

import "testing"

// The values in sys/ttycom.h of the macOS SDK, as the compiler expands _IO, _IOR, _IOW and _IOC.
func TestIoctlRequestsMatchTheSDKHeaders(t *testing.T) {
	for name, tt := range map[string]struct{ got, want uintptr }{
		"TIOCPTYGRANT _IO('t', 84)":                 {tiocPtyGrant, 0x20007454},
		"TIOCPTYUNLK _IO('t', 82)":                  {tiocPtyUnlock, 0x20007452},
		"TIOCPTYGNAME _IOC(IOC_OUT, 't', 83, 128)":  {tiocPtyGName, 0x40807453},
		"TIOCGWINSZ _IOR('t', 104, struct winsize)": {tiocGWinSz, 0x40087468},
		"TIOCSWINSZ _IOW('t', 103, struct winsize)": {tiocSWinSz, 0x80087467},
	} {
		if tt.got != tt.want {
			t.Errorf("%s = %#x, want %#x", name, tt.got, tt.want)
		}
	}
}

func TestAFailingTputSetsTheSizeToZeroAsBrewDoes(t *testing.T) {
	old := tputNumber
	t.Cleanup(func() { tputNumber = old })
	tputNumber = func(string) uint16 { return 0 }
	if ws := sizeFromTput(); ws != (winsize{}) {
		t.Errorf("sizeFromTput = %+v, want 0 by 0", ws)
	}
	tputNumber = func(capability string) uint16 {
		if capability == "lines" {
			return 24
		}
		return 80
	}
	if ws := sizeFromTput(); ws.rows != 24 || ws.cols != 80 {
		t.Errorf("sizeFromTput = %+v", ws)
	}
}

func TestTputOutputIsReadAsRubyReadsAnInteger(t *testing.T) {
	// The size is packed into a 16 bit field, so a number too big or small wraps.
	for out, want := range map[string]uint16{"24\n": 24, "  80 ": 80, "": 0, "abc": 0, "12abc": 12, "-5": 65531, "70000": 4464} {
		if got := rubyToI(out); got != want {
			t.Errorf("rubyToI(%q) = %d, want %d", out, got, want)
		}
	}
}
