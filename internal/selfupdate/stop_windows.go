package selfupdate

import (
	"errors"
	"fmt"
	"os/exec"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

// runTree runs cmd. When its context ends, so does everything cmd started: Windows cannot delete a
// folder that a compiler left behind by go still works in. A job object holds these processes, also
// one whose parent has ended. cmd starts suspended, so that it cannot start any before it is in the
// job. Without a job, which Windows has no reason to refuse, only cmd itself ends.
func runTree(cmd *exec.Cmd) error {
	job, jobErr := windows.CreateJobObject(nil, nil)
	if jobErr == nil {
		// Closing it leaves what is still running after a success alone.
		defer windows.CloseHandle(job)
	}
	cmd.Cancel = func() error {
		// cmd first: it may not be in the job yet, and could start another process once it is.
		err := cmd.Process.Kill()
		if jobErr == nil && windows.TerminateJobObject(job, 1) == nil {
			return nil
		}
		return err
	}
	cmd.SysProcAttr = &syscall.SysProcAttr{CreationFlags: windows.CREATE_SUSPENDED}
	if err := cmd.Start(); err != nil {
		return err
	}
	pid := uint32(cmd.Process.Pid)
	if jobErr == nil {
		if h, err := windows.OpenProcess(windows.PROCESS_SET_QUOTA|windows.PROCESS_TERMINATE, false, pid); err == nil {
			_ = windows.AssignProcessToJobObject(job, h)
			_ = windows.CloseHandle(h)
		}
	}
	if err := resume(pid); err != nil {
		// It would stay suspended for good.
		_ = cmd.Process.Kill()
		return errors.Join(fmt.Errorf("start %s: %w", cmd.Path, err), cmd.Wait())
	}
	return cmd.Wait()
}

// resume lets a process that was started suspended run.
func resume(pid uint32) error {
	snapshot, err := windows.CreateToolhelp32Snapshot(windows.TH32CS_SNAPTHREAD, 0)
	if err != nil {
		return err
	}
	defer windows.CloseHandle(snapshot)
	resumed := false
	entry := windows.ThreadEntry32{Size: uint32(unsafe.Sizeof(windows.ThreadEntry32{}))}
	for err = windows.Thread32First(snapshot, &entry); err == nil; err = windows.Thread32Next(snapshot, &entry) {
		if entry.OwnerProcessID != pid {
			continue
		}
		thread, err := windows.OpenThread(windows.THREAD_SUSPEND_RESUME, false, entry.ThreadID)
		if err != nil {
			return err
		}
		_, err = windows.ResumeThread(thread)
		_ = windows.CloseHandle(thread)
		if err != nil {
			return err
		}
		resumed = true
	}
	if !resumed {
		return fmt.Errorf("list its threads: %w", err)
	}
	return nil
}
