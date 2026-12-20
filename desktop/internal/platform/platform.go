// Package platform owns the per-user data and private control channel.
package platform

import (
	"errors"
	"github.com/gofrs/flock"
	"github.com/google/uuid"
	"os"
	"path/filepath"
	"runtime"
)

type Paths struct{ ID, Dir string }

func Root() (string, error) {
	home, e := os.UserHomeDir()
	if e != nil {
		return "", e
	}
	switch runtime.GOOS {
	case "windows":
		home = os.Getenv("LOCALAPPDATA")
	case "darwin":
		home = filepath.Join(home, "Library", "Application Support")
	default:
		if x := os.Getenv("XDG_DATA_HOME"); filepath.IsAbs(x) {
			home = x
		} else {
			home = filepath.Join(home, ".local", "share")
		}
	}
	if !filepath.IsAbs(home) {
		return "", errors.New("找不到用户数据目录")
	}
	return filepath.Join(home, "LinkRadar"), nil
}
func Instance(root, id string) (Paths, error) {
	u, e := uuid.Parse(id)
	if e != nil || u.String() != id || u == uuid.Nil || !filepath.IsAbs(root) {
		return Paths{}, errors.New("invalid instance")
	}
	p := Paths{id, filepath.Join(root, "instances", id)}
	for _, dir := range []string{"", "logs", "backups", "run", "cache"} {
		if e := os.MkdirAll(filepath.Join(p.Dir, dir), 0700); e != nil {
			return Paths{}, e
		}
	}
	return p, nil
}
func (p Paths) Lock() (*flock.Flock, error) {
	l := flock.New(filepath.Join(p.Dir, "run", "agent.lock"))
	ok, e := l.TryLock()
	if e != nil {
		return nil, e
	}
	if !ok {
		return nil, errors.New("实例正在运行")
	}
	return l, nil
}
