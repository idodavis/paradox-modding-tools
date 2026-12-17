package program

import (
	"os/exec"
	"syscall"

	"golang.org/x/sys/windows"
)

// A programGroup is a job object, which holds a program and all it starts.
type programGroup struct {
	job windows.Handle
}

// startGroup starts a command with no console window, in a job object of its own.
func startGroup(command *exec.Cmd) (programGroup, error) {
	command.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: windows.CREATE_NO_WINDOW}
	if err := command.Start(); err != nil {
		return programGroup{}, err
	}

	var made programGroup
	err := command.Process.WithHandle(func(handle uintptr) { made = makeProgramGroup(windows.Handle(handle)) })

	return made, err
}

// makeProgramGroup returns a job object that holds a program that has just been started. What the
// program started before it joined is not held, and few are that quick.
func makeProgramGroup(process windows.Handle) programGroup {
	// Windows refuses a job only where it has no memory left, and a program one only where it has
	// ended already. Such a program is ended alone.
	job, _ := windows.CreateJobObject(nil, nil)
	_ = windows.AssignProcessToJobObject(job, process)

	return programGroup{job: job}
}

// ask does nothing: Windows has no way to ask a program with no window to end.
func (g programGroup) ask() bool { return false }

// end ends every program of the job.
func (g programGroup) end() {
	_ = windows.TerminateJobObject(g.job, 1)
	_ = windows.CloseHandle(g.job)
}

// leave lets go of the job, whose programs run on.
func (g programGroup) leave() { _ = windows.CloseHandle(g.job) }
