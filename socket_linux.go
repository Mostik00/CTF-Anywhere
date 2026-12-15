package main

import (
	"context"
	"fmt"
	"golang.org/x/sys/unix"
	"net"
	"os"
)

// An interactive user shares the shell worker's UID. Pin the socket inode
// before connecting so replacing it with a symlink cannot redirect the portal.
func dialSocket(ctx context.Context, path string) (net.Conn, error) {
	fd, err := unix.Open(path, unix.O_PATH|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0)
	if err != nil {
		return nil, err
	}
	defer unix.Close(fd)
	var st unix.Stat_t
	if err = unix.Fstat(fd, &st); err != nil || st.Mode&unix.S_IFMT != unix.S_IFSOCK {
		return nil, os.ErrInvalid
	}
	d := net.Dialer{}
	return d.DialContext(ctx, "unix", fmt.Sprintf("/proc/self/fd/%d", fd))
}
