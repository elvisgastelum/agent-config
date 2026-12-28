package selfupdate

import (
	"os/exec"
	"unsafe"

	"golang.org/x/sys/windows"
)

// stop ends the started cmd and everything it started: Windows cannot delete a folder that a
// compiler left behind by go still works in. It does so itself, because taskkill can take many
// seconds on a busy machine.
func stop(cmd *exec.Cmd) error {
	tree := map[uint32]windows.Handle{}
	defer func() {
		for _, h := range tree {
			_ = windows.CloseHandle(h)
		}
	}()
	// An open handle keeps Windows from giving the process id to another process.
	root := uint32(cmd.Process.Pid)
	h, openErr := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, root)
	if openErr == nil {
		tree[root] = h
	}
	// A parent ends before its children are listed, so it cannot start another one unseen.
	if err := cmd.Process.Kill(); err != nil || openErr != nil {
		return err
	}
	for endChildren(tree) {
	}
	return nil
}

// endChildren ends the running processes that one in tree started and adds them to tree. It reports
// whether it found any.
func endChildren(tree map[uint32]windows.Handle) bool {
	snapshot, err := windows.CreateToolhelp32Snapshot(windows.TH32CS_SNAPPROCESS, 0)
	if err != nil {
		return false
	}
	defer windows.CloseHandle(snapshot)
	found := false
	entry := windows.ProcessEntry32{Size: uint32(unsafe.Sizeof(windows.ProcessEntry32{}))}
	for err = windows.Process32First(snapshot, &entry); err == nil; err = windows.Process32Next(snapshot, &entry) {
		parent, ok := tree[entry.ParentProcessID]
		if _, seen := tree[entry.ProcessID]; !ok || seen {
			continue
		}
		h, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION|windows.PROCESS_TERMINATE, false, entry.ProcessID)
		if err != nil {
			continue // it ended already
		}
		// Windows keeps the parent id of a process whose parent ended, and may have given that id to
		// a process of the tree since: a child is never older than its parent.
		if started(h) < started(parent) {
			_ = windows.CloseHandle(h)
			continue
		}
		_ = windows.TerminateProcess(h, 1)
		tree[entry.ProcessID] = h
		found = true
	}
	return found
}

// started is when the process started, or 0 when Windows does not say.
func started(h windows.Handle) int64 {
	var created, exited, kernel, user windows.Filetime
	if windows.GetProcessTimes(h, &created, &exited, &kernel, &user) != nil {
		return 0
	}
	return created.Nanoseconds()
}
