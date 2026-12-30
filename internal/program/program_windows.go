package program

import (
	"os/exec"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

// A Group is a job object, which holds a program and all it starts.
type Group struct {
	job windows.Handle
}

// startGroup starts a command with no console window, in a job object of its own.
func startGroup(command *exec.Cmd) (Group, error) {
	command.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: windows.CREATE_NO_WINDOW}
	if err := command.Start(); err != nil {
		return Group{}, err
	}

	var made Group
	err := command.Process.WithHandle(func(handle uintptr) { made = MakeGroup(windows.Handle(handle)) })

	return made, err
}

// MakeGroup returns a job object that holds a program that has just been started. What the
// program started before it joined is not held, and few are that quick. Windows ends the job's
// programs where PMT ends without having let go of the job, as when it is killed.
func MakeGroup(process windows.Handle) Group {
	// Windows refuses a job only where it has no memory left, and a program one only where it has
	// ended already. Such a program is ended alone.
	job, _ := windows.CreateJobObject(nil, nil)
	limitJob(job, windows.JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE)
	_ = windows.AssignProcessToJobObject(job, process)

	return Group{job: job}
}

// ask does nothing: Windows has no way to ask a program with no window to end.
func (g Group) ask() bool { return false }

// End ends every program of the job.
func (g Group) End() {
	_ = windows.TerminateJobObject(g.job, 1)
	_ = windows.CloseHandle(g.job)
}

// Leave lets go of the job, whose programs run on.
func (g Group) Leave() {
	limitJob(g.job, 0)
	_ = windows.CloseHandle(g.job)
}

// limitJob sets a job's limits in place of those it has.
func limitJob(job windows.Handle, flags uint32) {
	limits := windows.JOBOBJECT_EXTENDED_LIMIT_INFORMATION{
		BasicLimitInformation: windows.JOBOBJECT_BASIC_LIMIT_INFORMATION{LimitFlags: flags},
	}

	// It fails only for a job Windows refused, which holds no program.
	_, _ = windows.SetInformationJobObject(
		job,
		windows.JobObjectExtendedLimitInformation,
		uintptr(unsafe.Pointer(&limits)),
		uint32(unsafe.Sizeof(limits)),
	)
}
