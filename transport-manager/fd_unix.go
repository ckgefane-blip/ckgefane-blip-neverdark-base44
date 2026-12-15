//go:build !windows

package transportmanager

import "syscall"

func closeTunFD(fd int32) {
	if fd >= 0 {
		_ = syscall.Close(int(fd))
	}
}
