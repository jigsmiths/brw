//go:build !darwin

package sandbox

import "os/exec"

func execute(cmd *exec.Cmd, s Spec) error {
	if s.PassStdin {
		cmd.Stdin = s.Stdin
	}
	cmd.Stdout, cmd.Stderr = s.Stdout, s.Stderr
	if err := cmd.Start(); err != nil {
		return err
	}
	defer passInterrupt(cmd)()
	return cmd.Wait()
}
