import { readFileSync, readdirSync, writeFileSync, statSync } from "node:fs";
import { join, relative } from "node:path";
import { createHash } from "node:crypto";
import { execFileSync } from "node:child_process";
const [dir, mode] = process.argv.slice(2);
const versions = JSON.parse(
  readFileSync(new URL("./versions.json", import.meta.url)),
);
const resources =
  process.platform === "darwin" ? join(dir, "../Resources") : dir;
const ext = process.platform === "win32" ? ".exe" : "";
function verifyBinary(name) {
  const file = join(name.startsWith("pgsql/") ? resources : dir, name + ext);
  const b = readFileSync(file);
  const valid = ext
    ? b.toString("ascii", 0, 2) === "MZ" &&
      b.readUInt16LE(b.readUInt32LE(60) + 4) === 0x8664
    : process.platform === "darwin"
      ? b.readUInt32LE(0) === 0xfeedfacf &&
        b.readUInt32LE(4) === (process.arch === "x64" ? 0x01000007 : 0x0100000c)
      : b.readUInt32LE(0) === 0x464c457f && b.readUInt16LE(18) === 62;
  if (!valid) throw Error("Wrong architecture: " + name);
  if (
    name.startsWith("pgsql/") &&
    !execFileSync(file, ["--version"], { encoding: "utf8" }).includes(
      " " + versions.postgresql,
    )
  )
    throw Error("Wrong PostgreSQL version");
}
for (const file of [
  "LinkRadar",
  "linkradar-agent",
  ...[
    "postgres",
    "initdb",
    "pg_ctl",
    "pg_isready",
    "pg_dump",
    "pg_restore",
  ].map((x) => "pgsql/bin/" + x),
])
  verifyBinary(file);
for (const f of [
  "LICENSE",
  "NOTICE.md",
  "pgsql/lib",
  "pgsql/share",
  ext ? "pgsql/server_license.txt" : "pgsql/COPYRIGHT",
])
  statSync(join(resources, f));
function files(d) {
  return readdirSync(d, { withFileTypes: true }).flatMap((e) => {
    const p = join(d, e.name);
    return e.isDirectory() ? files(p) : [p];
  });
}
const manifest = join(resources, "manifest.json");
const allFiles =
  resources === dir ? files(dir) : [...files(dir), ...files(resources)];
const hashes = Object.fromEntries(
  allFiles
    .filter(
      (p) =>
        p !== manifest &&
        !(
          mode === "installed" &&
          [".isolated", "Uninstall.exe"].includes(relative(dir, p))
        ),
    )
    .sort()
    .map((p) => [
      relative(dir, p).replaceAll("\\", "/"),
      createHash("sha256").update(readFileSync(p)).digest("hex"),
    ]),
);
const data = JSON.stringify(
  { versions, platform: process.platform, arch: process.arch, hashes },
  null,
  2,
);
if (mode === "verify" || mode === "installed") {
  if (readFileSync(manifest, "utf8") !== data)
    throw Error("File hash mismatch");
} else writeFileSync(manifest, data);
