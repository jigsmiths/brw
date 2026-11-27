package cask

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/jigsmiths/brw/internal/poststep"
	"github.com/jigsmiths/brw/internal/sudo"
)

func readSteps(args json.RawMessage) ([]json.RawMessage, error) {
	var blocks []struct {
		Steps []json.RawMessage `json:"steps"`
	}
	if err := json.Unmarshal(args, &blocks); err != nil {
		return nil, err
	}
	var out []json.RawMessage
	for _, b := range blocks {
		out = append(out, b.Steps...)
	}
	return out, nil
}

func unsupportedSteps(steps []json.RawMessage) string {
	return strings.Join(poststep.Unsupported(steps), ", ")
}

func (in *Installer) stepContext(token, version, staged string) poststep.Context {
	arch := "intel"
	if in.Host.Arch == "arm64" {
		arch = "arm"
	}
	repository := filepath.Join(in.Where.Prefix, "Homebrew")
	if in.Where.Prefix == "/opt/homebrew" {
		repository = in.Where.Prefix
	}
	self, err := os.Executable()
	if err != nil {
		self = os.Args[0]
	}
	policy := poststep.NewSandboxPolicy(in.Where.Prefix, in.CacheDir, filepath.Join(in.Where.Home, "Library/Logs/Homebrew"), repository,
		[]string{self, poststep.ChildCommand}, os.Stdin, in.Verbose, func(m string) {
			if !slices.Contains(in.sandboxWarnings, m) {
				in.warnf("%s", m)
				in.sandboxWarnings = append(in.sandboxWarnings, m)
			}
		})
	life := in.life
	if life == nil {
		life = &lifecycle{scratch: poststep.NewScratch(in.tempParent(), token)}
	}
	name := life.name
	if name == "" {
		name = token
	}
	return poststep.Context{
		Sandbox: in.Sandbox, SandboxPolicy: policy, Scratch: life.scratch,
		Root: in.Root, Prefix: in.Where.Prefix, Name: name, Version: version, OS: in.Host.OS,
		User: os.Getenv("USER"), Log: in.Log, Err: poststep.OrDiscard(in.Warn), Token: token, Staged: staged, Arch: arch, AppDir: in.Where.AppDir,
		Host: poststep.CurrentHost(in.Host.OS, in.Where.Home, in.Host.MacVersion),
		Sudo: in.stepRunner(), Remove: in.gainPermissionsRemove,
	}
}

func (in *Installer) stepRunner() sudo.Runner {
	return func(ctx context.Context, c sudo.Command) (sudo.Result, error) {
		cmd := in.command(c.Privilege, c.Exe, c.Args...)
		cmd.MustSucceed = c.MustSucceed
		cmd.Env, cmd.Input, cmd.Dir, cmd.Stdout = c.Env, c.Input, c.Dir, c.Stdout
		if c.Stderr != nil {
			cmd.Stderr = c.Stderr
		}
		return in.runner()(ctx, cmd)
	}
}

func (in *Installer) runSteps(ctx context.Context, token, version, staged string, steps []json.RawMessage) error {
	if len(steps) == 0 {
		return nil
	}
	return poststep.Run(ctx, in.stepContext(token, version, staged), steps)
}
