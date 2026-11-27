package main

import (
	"os"
	"os/exec"
	"runtime"
	"strconv"
	"strings"
)

// system is what config, shellenv and --env ask the machine, so tests can answer for it.
type system interface {
	// output is the trimmed stdout of a command; a failing command is an error.
	output(name string, args ...string) (string, error)
	parentProcessName() string
	executablePath() string
	cpuCount() int
}

type hostSystem struct{}

func (hostSystem) output(name string, args ...string) (string, error) {
	out, err := exec.Command(name, args...).Output()
	return strings.TrimSpace(string(out)), err
}

func (hostSystem) parentProcessName() string {
	out, err := exec.Command("/bin/ps", "-p", strconv.Itoa(os.Getppid()), "-c", "-o", "comm=").Output()
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(out))
}

func (hostSystem) executablePath() string {
	path, err := os.Executable()
	if err != nil {
		return ""
	}
	return path
}

func (hostSystem) cpuCount() int { return runtime.NumCPU() }
