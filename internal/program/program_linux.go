package program

import (
	"os/exec"
	"syscall"
)

// A programGroup is a process group, which holds a program and all it starts.
type programGroup struct {
	id int // 0 for a detached program, which is in PMT's own group
}

// startGroup starts a command as the first of a process group of its own.
func startGroup(command *exec.Cmd) (programGroup, error) {
	command.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	if err := command.Start(); err != nil {
		return programGroup{}, err
	}

	return programGroup{id: command.Process.Pid}, nil
}

// ask asks every program of the group to end, by SIGTERM.
func (g programGroup) ask() bool { return g.send(syscall.SIGTERM) }

// end ends every program of the group, by SIGKILL.
func (g programGroup) end() { g.send(syscall.SIGKILL) }

// leave does nothing: a group goes with the last of its programs.
func (g programGroup) leave() {}

// send sends a signal to the group, and reports whether a program got it.
func (g programGroup) send(signal syscall.Signal) bool {
	return g.id != 0 && syscall.Kill(-g.id, signal) == nil
}
