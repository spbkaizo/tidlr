//go:build !windows

package pipeline

import "syscall"

// freeBytes returns the space available to unprivileged users on the disk
// holding dir. ok is false if it cannot be determined.
func freeBytes(dir string) (free uint64, ok bool) {
	var st syscall.Statfs_t
	if err := syscall.Statfs(dir, &st); err != nil {
		return 0, false
	}
	return uint64(st.Bavail) * uint64(st.Bsize), true
}
