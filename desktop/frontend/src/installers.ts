import type { Installer } from "./bridge";

type Host = { os: string; arch: string };

export function architecture(value: string) {
  if (/universal|noarch/i.test(value)) return "Universal";
  if (/arm64|aarch64|armv8|apple[ ._-]*silicon/i.test(value)) return "ARM64";
  if (/x86[_-]64|x64|amd64|intel|win64/i.test(value)) return "x64";
  if (/x86|win32|i[3-6]86/i.test(value)) return "x86";
  return "";
}

export function packageLabel(p: Installer) {
  const arch = architecture(p.arch || p.name);
  if (p.os === "macOS") {
    if (arch === "ARM64") return "Apple Silicon · ARM64";
    if (arch === "x64") return "Intel · x64";
  }
  return arch || p.arch || p.os;
}

export function matchesHost(p: Installer, host: Host) {
  const arch = architecture(p.arch || p.name);
  return (
    p.os === host.os &&
    (arch === "Universal" || (!!arch && arch === architecture(host.arch)))
  );
}

export function packagesFor(options: Installer[], os: string, host: Host) {
  const packages = options.filter((p) => p.os === os);
  // Preserve the publisher catalogue's ranking within each architecture.
  if (os !== host.os || !architecture(host.arch)) return packages;
  const score = (p: Installer) => {
    const arch = architecture(p.arch || p.name);
    return arch === architecture(host.arch)
      ? 3
      : arch === "Universal"
        ? 2
        : !arch
          ? 1
          : 0;
  };
  return packages.sort((a, b) => score(b) - score(a));
}
