package main

import (
	"strings"
	"testing"
)

func TestUniversalFlagsAcceptedEverywhere(t *testing.T) {
	prefix := prefixWith(t, nil)
	for _, cmd := range []string{"leaves", "list", "pin", "unpin", "link", "unlink", "install", "reinstall", "uninstall", "untap", "trust", "deps", "uses", "autoremove", "cleanup"} {
		for _, flags := range [][]string{{"-q"}, {"--quiet"}, {"-v"}, {"--verbose"}, {"-d"}, {"--debug"}, {"-qv"}, {"-vdq"}} {
			args := append([]string{"--prefix", prefix}, flags...)
			_, err := runCmd(t, &env{host: mac}, cmd, args...)
			if err != nil && (strings.Contains(err.Error(), "not defined") || strings.Contains(err.Error(), "invalid option")) {
				t.Errorf("%s %v: %v", cmd, flags, err)
			}
		}
	}
}

func TestBrewStyleOptionSyntax(t *testing.T) {
	prefix := prefixWith(t, map[string]string{"jq@1.8.2": "jq"})
	for _, args := range [][]string{
		{"-prefix", prefix},
		{"--prefix", prefix},
		{"--prefix=" + prefix},
		{"-prefix=" + prefix},
		{"--prefix", prefix, "-qv"},
	} {
		out, err := runCmd(t, &env{host: mac}, "leaves", args...)
		if err != nil || out != "jq\n" {
			t.Errorf("leaves %v = %q, %v", args, out, err)
		}
	}
}

func TestOptionTerminatorEndsFlags(t *testing.T) {
	prefix := prefixWith(t, map[string]string{"jq@1.8.2": "jq"})
	_, err := runCmd(t, &env{host: mac, client: apiServer(t)}, "list", "--prefix", prefix, "--", "--versions")
	if err == nil || !strings.Contains(err.Error(), `"--versions"`) {
		t.Errorf("list -- --versions: %v, want it read as a name", err)
	}
}

func TestOptionErrors(t *testing.T) {
	prefix := prefixWith(t, nil)
	tests := []struct {
		args []string
		want string
	}{
		{[]string{"--bogus"}, "invalid option: --bogus"},
		{[]string{"-x"}, "invalid option: -x"},
		{[]string{"-qx"}, "invalid option: -x"},
		{[]string{"--prefix"}, "missing argument: --prefix"},
		{[]string{"--quiet=1"}, "needless argument: --quiet=1"},
	}
	for _, tt := range tests {
		_, err := runCmd(t, &env{host: mac}, "leaves", append([]string{"--prefix", prefix}, tt.args...)...)
		if err == nil || err.Error() != tt.want {
			t.Errorf("leaves %v: error = %v, want %q", tt.args, err, tt.want)
		}
	}
}

func TestQuietAndVerboseReachTheEnv(t *testing.T) {
	prefix := prefixWith(t, nil)
	e := &env{host: mac}
	if _, err := runCmd(t, e, "leaves", "--prefix", prefix, "-qvd"); err != nil {
		t.Fatal(err)
	}
	if !e.quiet || !e.verbose || !e.debug {
		t.Errorf("quiet=%v verbose=%v debug=%v, want all set", e.quiet, e.verbose, e.debug)
	}
}
