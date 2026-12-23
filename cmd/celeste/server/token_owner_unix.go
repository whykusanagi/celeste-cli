//go:build unix

package server

import (
	"os"
	"syscall"
)

func openTokenSource(root *os.Root) (*os.File, error) {
	f, err := root.OpenFile(tokenOwner, os.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0)
	if err != nil {
		return nil, errTokenSource
	}
	fi, err := f.Stat()
	if err == nil && fi.Mode().IsRegular() && fi.Mode().Perm()&0077 == 0 {
		if st, ok := fi.Sys().(*syscall.Stat_t); ok && st.Nlink == 1 && int(st.Uid) == os.Geteuid() {
			return f, nil
		}
	}
	_ = f.Close()
	return nil, errTokenSource
}
