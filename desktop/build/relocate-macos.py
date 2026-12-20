"""Make the bundled PostgreSQL runtime independent of the CI installation prefix."""
from pathlib import Path
import os
import subprocess
import sys

root = Path(sys.argv[1]).resolve()
for path in sorted(root.rglob("*")):
    if not path.is_file() or path.is_symlink():
        continue
    with path.open("rb") as file:
        if file.read(4) != b"\xcf\xfa\xed\xfe":
            continue
    args = []
    if path.suffix == ".dylib":
        args.extend(["-id", "@loader_path/" + path.name])
    listing = subprocess.check_output(["otool", "-L", path], text=True).splitlines()[1:]
    for line in listing:
        lib = line.strip().split(" (compatibility version", 1)[0]
        if lib.startswith(str(root) + "/"):
            dep = Path(lib)
            if not dep.exists() or not dep.resolve().is_relative_to(root):
                raise SystemExit(f"Missing bundled dependency for {path.name}: {lib}")
            if dep.resolve() != path:
                args.extend(["-change", lib, "@loader_path/" + os.path.relpath(dep, path.parent)])
    if args:
        subprocess.run(["install_name_tool", *args, path], check=True)
        subprocess.run(["codesign", "--force", "--sign", "-", path], check=True)
