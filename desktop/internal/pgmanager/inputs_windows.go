package pgmanager

import (
	"errors"
	"os"
	"path/filepath"
	"unicode/utf8"

	"golang.org/x/sys/windows"
)

// initdb 16 sends its absolute input directory as ANSI bytes to a UTF-8
// backend during bootstrap. Only the bootstrap inputs need an ASCII path.
// Prefer an existing alias, otherwise stage the bundled share directory.
// Never copy credentials, executables or an existing cluster.
func initInputs(bin string) (string, func(), error) {
	noop := func() {}
	share := filepath.Join(filepath.Dir(bin), "share")
	if path := asciiAlias(share); path != "" {
		return path, noop, nil
	}
	tmp, err := os.MkdirTemp("", "lr-inputs-")
	if err != nil {
		return "", noop, err
	}
	release := func() { _ = os.RemoveAll(tmp) }
	if alias := asciiAlias(tmp); alias != "" {
		if err = os.CopyFS(tmp, os.DirFS(share)); err == nil {
			return alias, release, nil
		}
	} else {
		err = errors.New("初始化需要仅含英文字符的临时目录，请将程序安装在英文路径下")
	}
	release()
	return "", noop, err
}

func asciiAlias(path string) string {
	if utf8.RuneCountInString(path) == len(path) {
		return path
	}
	src, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return ""
	}
	buf := make([]uint16, 32768)
	n, err := windows.GetShortPathName(src, &buf[0], uint32(len(buf)))
	if err != nil || n == 0 || n >= uint32(len(buf)) {
		return ""
	}
	short := windows.UTF16ToString(buf[:n])
	if utf8.RuneCountInString(short) != len(short) {
		return ""
	}
	return short
}
