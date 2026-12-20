package platform

import (
	"context"
	winio "github.com/Microsoft/go-winio"
	"golang.org/x/sys/windows"
	"net"
	"os/exec"
	"syscall"
)

func (p Paths) pipe() string { return `\\.\pipe\LinkRadar-` + p.ID }
func (p Paths) Listen() (net.Listener, error) {
	u, e := windows.GetCurrentProcessToken().GetTokenUser()
	if e != nil {
		return nil, e
	}
	return winio.ListenPipe(p.pipe(), &winio.PipeConfig{SecurityDescriptor: "D:P(D;;GA;;;NU)(A;;GA;;;" + u.User.Sid.String() + ")"})
}
func (p Paths) Dial(ctx context.Context) (net.Conn, error) {
	return winio.DialPipeContext(ctx, p.pipe())
}
func Hide(c *exec.Cmd) { c.SysProcAttr = &syscall.SysProcAttr{HideWindow: true} }
func Free(dir string) (uint64, error) {
	p, e := windows.UTF16PtrFromString(dir)
	if e != nil {
		return 0, e
	}
	var free uint64
	e = windows.GetDiskFreeSpaceEx(p, &free, nil, nil)
	return free, e
}
