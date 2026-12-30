package program

import (
	"os/exec"
	"syscall"
)

// A Group is a process group, which holds a program and all it starts.
type Group struct {
	id int // 0 for a detached program, which is in PMT's own group
}

// MakeGroup returns the process group led by pid.
func MakeGroup(pid int) Group { return Group{id: pid} }

// startGroup starts a command as the first of a process group of its own.
func startGroup(command *exec.Cmd) (Group, error) {
	command.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	if err := command.Start(); err != nil {
		return Group{}, err
	}

	return Group{id: command.Process.Pid}, nil
}

// ask asks every program of the group to end, by SIGTERM.
func (g Group) ask() bool { return g.send(syscall.SIGTERM) }

// End ends every program of the group, by SIGKILL.
func (g Group) End() { g.send(syscall.SIGKILL) }

// Leave does nothing: a group goes with the last of its programs.
func (g Group) Leave() {}

// send sends a signal to the group, and reports whether a program got it.
func (g Group) send(signal syscall.Signal) bool {
	return g.id != 0 && syscall.Kill(-g.id, signal) == nil
}
