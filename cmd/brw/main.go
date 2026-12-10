// Command brw is a Homebrew-compatible package client.
package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/user"
	"path/filepath"
	"slices"
	"time"

	"github.com/jigsmiths/brw/internal/api"
	"github.com/jigsmiths/brw/internal/cellar"
	"github.com/jigsmiths/brw/internal/debrew"
	"github.com/jigsmiths/brw/internal/fsx"
	"github.com/jigsmiths/brw/internal/install"
	"github.com/jigsmiths/brw/internal/platform"
	"github.com/jigsmiths/brw/internal/poststep"
	"github.com/jigsmiths/brw/internal/sandbox"
	"github.com/jigsmiths/brw/internal/services"
	"github.com/jigsmiths/brw/internal/sudo"
	"github.com/jigsmiths/brw/internal/tap"
	"github.com/jigsmiths/brw/internal/ui"
)

const usage = `Example usage:
  brw search TEXT|/REGEX/
  brw info [FORMULA|CASK...]
  brw install FORMULA|CASK...
  brw reinstall FORMULA...
  brw update
  brw upgrade [FORMULA|CASK...]
  brw uninstall FORMULA|CASK...
  brw autoremove
  brw list [FORMULA|CASK...]
  brw leaves
  brw outdated
  brw deps FORMULA
  brw uses FORMULA
  brw link FORMULA...
  brw unlink FORMULA...
  brw pin FORMULA...
  brw unpin FORMULA...
  brw cleanup [FORMULA|CASK...]
  brw doctor [--list-checks] [CHECK...]
  brw tap [USER/REPO [URL]]
  brw untap USER/REPO...
  brw services [list] [--json]
  brw services run|start|restart (FORMULA...|--all) [--file=PATH]
  brw services stop (FORMULA...|--all) [--keep] [--no-wait|--max-wait=SECONDS]
  brw services kill (FORMULA...|--all)
  brw services info (FORMULA...|--all) [--json] [--verbose]
  brw services cleanup
  brw trust [TAP|CASK...]
  brw untrust TAP|CASK...
  brw --prefix [--installed] [FORMULA...]
  brw --cellar [FORMULA...]
  brw --caskroom [CASK...]
  brw --cache [FORMULA|CASK...]
  brw --repository [USER/REPO...]
  brw --taps
  brw --env [--shell=SHELL] [--plain]
  brw config
  brw shellenv [bash|csh|fish|pwsh|sh|tcsh|zsh]
  brw --version
  brw version
  brw tag

Further help:
  brw help
  brw COMMAND -h`

type env struct {
	out, err io.Writer
	tty      bool
	host     platform.Host
	client   *api.Client

	defaultPrefix string
	tapRemote     func(name string) string
	warned        *warnings
	pull          func(ctx context.Context, t tap.Tap) (changed bool, err error)
	githubAPI     string
	confirm       func(action string) bool
	caskOpts      caskOptions

	launchctl  services.Launchctl
	uid        int
	euidRoot   bool
	sudoRun    sudo.Runner
	user       string
	agentsDir  string
	daemonsDir string
	configHome string
	sleep      func(time.Duration)
	sudoUser   string

	consoleUID  func() (int, error)
	target      string
	targetErr   error
	targetKnown bool

	plutil func(path string) ([]byte, error)

	clipboardBroken       func() bool
	termWidth             func() int
	quiet, verbose, debug bool
	keepTmp               bool
	stdin                 io.Reader
	takeOwnership         func(paths []string, group string, sticky bool) error
	userExists            func(name string) bool
	sys                   system
}

func (e *env) kegs(prefix string) ([]cellar.Keg, error) {
	kegs, err := cellar.Prefix(prefix).Kegs()
	for _, k := range kegs {
		if k.ReceiptErr != nil {
			ui.Warningf(e.err, "%s %s: %v", k.Name, k.Version, k.ReceiptErr)
		}
	}
	return kegs, err
}

func main() {
	if len(os.Args) < 2 {
		fmt.Fprintln(os.Stderr, usage)
		os.Exit(1)
	}
	if os.Args[1] == sandbox.DisclaimCommand {
		os.Exit(sandbox.DisclaimMain(os.Args[2:], os.Stderr))
	}
	if os.Args[1] == poststep.ChildCommand {
		os.Exit(poststep.ChildMain(os.Args[2:], os.Stdout, os.Stderr, install.ChildActions()))
	}
	host := platform.Current(macVersion())
	e := newEnv(host)
	os.Exit(exitStatus(os.Stderr, run(e, os.Args[1], os.Args[2:])))
}

const interruptedExit = 130

func exitStatus(stderr io.Writer, err error) int {
	if err == nil {
		return 0
	}
	if exit, ok := errors.AsType[debrew.ExitError](err); ok {
		return exit.Code
	}
	if errors.Is(err, poststep.ErrInterrupted) {
		_, _ = fmt.Fprintln(stderr)
		return interruptedExit
	}
	if parts := flattenErrors(err); len(parts) > 1 && slices.ContainsFunc(parts, isReported) {
		for _, p := range parts {
			if reported, ok := errors.AsType[reportedError](p); ok {
				reported.report(stderr)
			} else {
				ui.Error(stderr, p)
			}
		}
		return 1
	}
	if reported, ok := errors.AsType[reportedError](err); ok {
		reported.report(stderr)
		return 1
	}
	ui.Error(stderr, err)
	return 1
}

func isReported(err error) bool {
	_, ok := errors.AsType[reportedError](err)
	return ok
}

// flattenErrors flattens the errors.Join tree, so each failure prints on its own as brew prints each ofail.
func flattenErrors(err error) []error {
	multi, ok := err.(interface{ Unwrap() []error })
	if !ok {
		return []error{err}
	}
	var out []error
	for _, c := range multi.Unwrap() {
		out = append(out, flattenErrors(c)...)
	}
	return out
}

func newEnv(host platform.Host) *env {
	e := &env{out: os.Stdout, err: os.Stderr, tty: isTerminal(os.Stdout), host: host,
		launchctl: services.NewLaunchctl(), uid: os.Getuid(), euidRoot: os.Geteuid() == 0, daemonsDir: "/Library/LaunchDaemons",
		plutil: plutilXML, clipboardBroken: pbpasteBroken, termWidth: sudo.TerminalColumns, takeOwnership: rootOwner.apply, userExists: userExists, consoleUID: consoleOwner, sys: hostSystem{}}
	e.user = os.Getenv("USER")
	if u, err := user.Current(); e.user == "" && err == nil {
		e.user = u.Username
	}
	e.agentsDir, _ = services.AgentsDir()
	e.configHome = userConfigHome()
	return e
}

func userConfigHome() string {
	for _, v := range []string{"XDG_CONFIG_HOME", "HOMEBREW_XDG_CONFIG_HOME"} {
		if dir := os.Getenv(v); dir != "" {
			return filepath.Join(dir, "homebrew")
		}
	}
	home, _ := os.UserHomeDir()
	return filepath.Join(home, ".homebrew")
}

func run(e *env, cmd string, args []string) error {
	if err := runCommand(e, cmd, args); !errors.Is(err, errHelpShown) {
		return err
	}
	return nil
}

func runCommand(e *env, cmd string, args []string) error {
	e.warned = &warnings{}
	cmd = resolveAlias(cmd)
	if !validCommandName(cmd) {
		return brewError("Unknown command: brw " + cmd)
	}
	if dispatch, ok := dispatchers[cmd]; ok {
		return dispatch(e, args)
	}
	if err := refuseRoot(e, cmd); err != nil {
		return err
	}
	switch cmd {
	case "help":
		return helpCommand(e, args)
	case "--help", "-h":
		_, err := fmt.Fprintln(e.out, usage)
		return err
	case "list":
		return list(e, args)
	case "search":
		return searchCommand(e, args)
	case "deps":
		return depsCommand(e, args)
	case "uses":
		return usesCommand(e, args)
	case "outdated":
		return outdatedCommand(e, args)
	case "info":
		return infoCommand(e, args)
	case "install":
		return installCommand(e, args)
	case "reinstall":
		return reinstallCommand(e, args)
	case "upgrade":
		return upgradeCommand(e, args)
	case "leaves":
		return leavesCommand(e, args)
	case "uninstall":
		return uninstallCommand(e, args)
	case "autoremove":
		return autoremoveCommand(e, args)
	case "link":
		return linkCommand(e, args)
	case "unlink":
		return unlinkCommand(e, args)
	case "cleanup":
		return cleanupCommand(e, args)
	case "doctor":
		return doctorCommand(e, args)
	case "pin":
		return pinCommand(e, args)
	case "unpin":
		return unpinCommand(e, args)
	case "services":
		return servicesCommand(e, args)
	case "version":
		return versionCommand(e, args)
	case "update":
		return updateCommand(e, args)
	case "trust":
		return trustCommand(e, args)
	case "untrust":
		return untrustCommand(e, args)
	case "tap":
		return tapCommand(e, args)
	case "untap":
		return untapCommand(e, args)
	case "tag":
		if helpRequested(args) {
			text, _ := helpFor(cmd)
			_, err := fmt.Fprint(e.out, text)
			return err
		}
		tag, err := platform.Tag(e.host)
		if err != nil {
			return err
		}
		_, err = fmt.Fprintln(e.out, tag)
		return err
	}
	return unknownCommand{cmd}
}

func withRoot(prefix, journalPath string, fn func(*fsx.Root) error) (err error) {
	var journal io.Writer
	if journalPath != "" {
		f, openErr := os.OpenFile(journalPath, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644) //fsx:allow journal lives outside the prefix
		if openErr != nil {
			return openErr
		}
		defer func() { err = errors.Join(err, f.Close()) }()
		journal = f
	}
	root, err := fsx.Open(prefix, journal)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, root.Close()) }()
	return fn(root)
}

func isTerminal(f *os.File) bool {
	fi, err := f.Stat()
	return err == nil && fi.Mode()&os.ModeCharDevice != 0
}

func defaultPrefix(h platform.Host) string {
	switch {
	case h.OS == "linux":
		return "/home/linuxbrew/.linuxbrew"
	case h.Arch == "arm64":
		return "/opt/homebrew"
	}
	return "/usr/local"
}
