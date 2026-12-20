//go:build darwin || linux

package platform

import (
	"context"
	"errors"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"syscall"
)

// A private short directory avoids sockaddr_un limits for long home paths.
func (p Paths) SocketDir() string {
	return filepath.Join("/tmp", fmt.Sprintf("lr-%d-%s", os.Getuid(), p.ID))
}
func (p Paths) Listen() (net.Listener, error) {
	d := p.SocketDir()
	if e := os.Mkdir(d, 0700); e != nil && !os.IsExist(e) {
		return nil, e
	}
	st, e := os.Lstat(d)
	if e != nil || !st.IsDir() || st.Mode().Perm() != 0700 || st.Sys().(*syscall.Stat_t).Uid != uint32(os.Getuid()) {
		return nil, errors.New("unsafe socket directory")
	}
	file := filepath.Join(d, "control")
	// Caller holds the instance lock. Only unlink a stale socket.
	if s, e := os.Lstat(file); e == nil && s.Mode()&os.ModeSocket != 0 {
		if e = os.Remove(file); e != nil {
			return nil, e
		}
	}
	return net.Listen("unix", file)
}
func (p Paths) Dial(ctx context.Context) (net.Conn, error) {
	return (&net.Dialer{}).DialContext(ctx, "unix", filepath.Join(p.SocketDir(), "control"))
}
func Hide(c *exec.Cmd) {}
func Free(dir string) (uint64, error) {
	var st syscall.Statfs_t
	e := syscall.Statfs(dir, &st)
	return uint64(st.Bavail) * uint64(st.Bsize), e
}
