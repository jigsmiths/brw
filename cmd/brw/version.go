package main

import (
	"errors"
	"fmt"
	"runtime/debug"
)

// Set by releases: -ldflags "-X main.stampedVersion=1.2.3".
var stampedVersion string

func buildInfo() (v, revision string) {
	module := ""
	if info, ok := debug.ReadBuildInfo(); ok {
		module = info.Main.Version
		for _, setting := range info.Settings {
			if setting.Key == "vcs.revision" {
				revision = setting.Value
			}
		}
	}
	return buildVersion(stampedVersion, module), revision
}

func buildVersion(stamped, module string) string {
	if stamped != "" {
		return stamped
	}
	if module != "(devel)" {
		return module
	}
	return ""
}

func versionLine(version, revision string) string {
	switch {
	case version != "":
		return "brw " + version + "\n"
	case len(revision) >= 7:
		return "brw dev (" + revision[:7] + ")\n"
	}
	return "brw dev\n"
}

func versionCommand(e *env, args []string) error {
	fs := newFlagSet(e, "version")
	rest, err := parse(fs, args)
	if err != nil {
		return err
	}
	if len(rest) > 0 {
		return errors.New("usage: brw version")
	}
	_, err = fmt.Fprint(e.out, versionLine(buildInfo()))
	return err
}
