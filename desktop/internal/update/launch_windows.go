package update

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
)

func launch(exe, file, _ string) error {
	dir := filepath.Dir(exe)
	if !strings.EqualFold(filepath.Base(exe), "LinkRadar.exe") {
		return invalid
	}
	if _, err := os.Stat(filepath.Join(dir, "manifest.json")); err != nil {
		return err
	}
	// NSIS expects its final /D= parameter to be unquoted, even for paths with spaces.
	cmd := exec.Command(file)
	cmd.SysProcAttr = &syscall.SysProcAttr{CmdLine: `"` + file + `" /S /UPDATE /D=` + dir}
	return cmd.Start()
}
