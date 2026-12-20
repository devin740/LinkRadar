"""Verify internal cross-builds on Linux. Production builds still require the native toolchain."""
import hashlib
import json
from pathlib import Path
import struct
import subprocess
import sys

root = Path(sys.argv[1]).resolve()
platform = sys.argv[2]
versions = json.loads(Path(__file__).with_name("versions.json").read_text())
pg = root / "pgsql"
darwin = platform == "darwin"
assert darwin or platform == "linux"
for path in (root / "LICENSE", root / "NOTICE.md", pg / "share", pg / "lib",
             pg / ("server_license.txt" if darwin else "COPYRIGHT")):
    if not path.exists():
        raise ValueError(path)


def check_mach(path):
    data = path.read_bytes()
    base = 0
    if data[:4].hex() == "cafebabe":
        slices = [struct.unpack_from(">5I", data, 8 + 20*i)
                  for i in range(struct.unpack_from(">I", data, 4)[0])]
        base = next(a[2] for a in slices if a[0] == 0x0100000c)
    if struct.unpack_from("<II", data, base) != (0xfeedfacf, 0x0100000c):
        raise ValueError(f"arm64 missing in {path}")
    cursor = base + 32
    for _ in range(struct.unpack_from("<I", data, base+16)[0]):
        cmd, length = struct.unpack_from("<II", data, cursor)
        if cmd in (0xc, 0x80000018, 0x8000001f, 0x8000001c):
            offset = struct.unpack_from("<I", data, cursor+8)[0]
            dep = data[cursor+offset:cursor+length].split(b"\x00")[0].decode()
            if dep.startswith(("/opt/", "/Library/", "/usr/local/", "/Users/", "/private/")):
                raise ValueError(f"non-relocatable dependency {path} -> {dep}")
            if dep.startswith("@rpath/") and not (pg/"lib"/dep[7:]).exists():
                raise ValueError(f"missing dependency {path} -> {dep}")
        cursor += length


tools = [pg / "bin" / n for n in ("postgres", "pg_ctl", "pg_isready", "initdb", "pg_dump", "pg_restore")]
for binary in [root / "LinkRadar", root / "linkradar-agent", *tools]:
    if not binary.stat().st_mode & 0o111:
        raise ValueError(binary)
    if darwin:
        check_mach(binary)
    else:
        with binary.open("rb") as f:
            header = f.read(20)
        if not header.startswith(b"\x7fELF\x02") or header[18:20] != b">\x00":
            raise ValueError(binary)
        if binary in tools and versions["postgresql"] not in subprocess.check_output([binary, "--version"], text=True):
            raise ValueError(binary)
if darwin:
    if versions["postgresql"].encode() not in tools[0].read_bytes():
        raise ValueError("postgres version")
    for f in (pg/"lib").rglob("*"):
        if f.suffix in (".dylib", ".so"):
            check_mach(f)

manifest = root / "manifest.json"
hashes = {p.relative_to(root).as_posix(): hashlib.sha256(p.read_bytes()).hexdigest()
          for p in sorted(root.rglob("*")) if p.is_file() and p != manifest}
result = dict(versions=versions, platform=platform, arch="arm64" if darwin else "x64", hashes=hashes)
if "verify" in sys.argv:
    if result != json.loads(manifest.read_text()):
        raise ValueError("hash mismatch")
else:
    manifest.write_text(json.dumps(result, indent=2))
print(platform, len(hashes), "files checked")
