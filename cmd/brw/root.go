package main

import (
	"errors"
	"os"
	"regexp"

	"github.com/jigsmiths/brw/internal/opts"
)

const rootRefusal = `Running brw as root is extremely dangerous and no longer supported.
As brw does not drop privileges on installation you would be giving all
build scripts full access to your system.`

var (
	inContainer = detectContainer
	cgroupJobs  = regexp.MustCompile(`azpl_job|actions_job|docker|garden|kubepods`)
)

func refuseRoot(e *env, cmd string) error {
	if !e.euidRoot || cmd == "services" || inContainer() {
		return nil
	}
	return errors.New(rootRefusal) //nolint:staticcheck // brew's own message

}

type tracing = opts.Universal

func traceFlags(fs *flagSet) *tracing { return &fs.Universal }

func detectContainer() bool {
	for _, marker := range []string{"/.dockerenv", "/run/.containerenv"} {
		if _, err := os.Stat(marker); err == nil {
			return true
		}
	}
	cgroup, err := os.ReadFile("/proc/1/cgroup")
	return err == nil && cgroupJobs.Match(cgroup)
}
