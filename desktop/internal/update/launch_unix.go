//go:build darwin || linux

package update

import (
	"errors"
	"golang.org/x/sys/unix"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"syscall"
)

func launch(exe, file, hash string) error {
	script, target := linuxInstall, exe
	if runtime.GOOS == "darwin" {
		target = filepath.Dir(filepath.Dir(filepath.Dir(exe)))
		if filepath.Ext(target) != ".app" || filepath.Join(target, "Contents", "MacOS", "LinkRadar") != exe || unix.Access(filepath.Dir(target), unix.W_OK) != nil {
			return errors.New("move LinkRadar to a writable Applications folder")
		}
		script = macInstall
	} else if exe != "/opt/linkradar/LinkRadar" || unix.Access("/usr/bin/pkexec", unix.X_OK) != nil {
		return errors.New("installer requires the Debian package and PolicyKit")
	}
	// No variable is substituted into shell source. The helper outlives the agent shutdown.
	cmd := exec.Command("/bin/sh", "-c", waitForExit+script, "linkradar-update", strconv.Itoa(os.Getpid()), file, target, hash)
	cmd.Dir = "/"
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	return cmd.Start()
}

const waitForExit = `
set -eu
export PATH=/usr/bin:/bin:/usr/sbin:/sbin
i=0
while kill -0 "$1" 2>/dev/null; do
  i=$((i+1))
  [ "$i" -lt 100 ] || exit 1
  sleep 1
done
`
const linuxInstall = `
if [ "$(sha256sum < "$2" | cut -d ' ' -f1)" = "$4" ]; then
  /usr/bin/pkexec /usr/bin/dpkg --install "$2" || true
fi
exec "$3"
`
const macInstall = `
app=$3
stage=$(mktemp -d "$(dirname "$app")/.linkradar.XXXXXXXX") || { open "$app"; exit 1; }
finish() {
  hdiutil detach "$stage/volume" -quiet || true
  if [ ! -d "$app" ] && [ -d "$stage/old.app" ]; then mv "$stage/old.app" "$app"; fi
  if open "$app"; then
    if [ -d "$stage/old.app" ]; then rm -rf "$stage/old.app"; fi
  elif [ -d "$stage/old.app" ]; then
    mv "$app" "$stage/failed.app"
    mv "$stage/old.app" "$app"
    open "$app"
  fi
  rmdir "$stage" 2>/dev/null || true
}
trap finish EXIT
[ "$(shasum -a 256 < "$2" | cut -d ' ' -f1)" = "$4" ]
hdiutil attach "$2" -nobrowse -readonly -mountpoint "$stage/volume" -quiet
ditto "$stage/volume/LinkRadar.app" "$stage/new.app"
[ -x "$stage/new.app/Contents/MacOS/LinkRadar" ]
[ "$(/usr/libexec/PlistBuddy -c 'Print :CFBundleIdentifier' "$stage/new.app/Contents/Info.plist")" = net.linkradar.desktop ]
mv "$app" "$stage/old.app"
mv "$stage/new.app" "$app"
`
