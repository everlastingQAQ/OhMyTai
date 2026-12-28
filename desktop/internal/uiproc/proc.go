package uiproc

import (
	"os"
	"os/exec"
)

type cmdProc struct{ cmd *exec.Cmd }

func (p *cmdProc) PID() uint32 { return uint32(p.cmd.Process.Pid) }
func (p *cmdProc) Kill() error { return p.cmd.Process.Kill() }
func (p *cmdProc) Wait() (int, error) {
	err := p.cmd.Wait()
	if p.cmd.ProcessState != nil {
		return p.cmd.ProcessState.ExitCode(), nil
	}
	return -1, err
}

// SpawnUI starts "<exe> --ui", with --panel also given when the window is for
// the panel, without inheriting handles beyond NUL stdio.
func SpawnUI(exe string, more ...string) func() (Proc, error) {
	return func() (Proc, error) {
		cmd := exec.Command(exe, append([]string{"--ui"}, more...)...)
		cmd.Stdin, cmd.Stdout, cmd.Stderr = nil, nil, nil
		cmd.Env = os.Environ()
		if err := cmd.Start(); err != nil {
			return nil, err
		}
		return &cmdProc{cmd: cmd}, nil
	}
}
