"""Read the complete log of one isolated fixture run, even while still in progress."""
import json
import re
import sys
from pathlib import Path

log = Path(sys.argv[1]).read_text(encoding="utf-8")
rows = [{k: int(v) for k, v in re.findall(r"(\w+)=(\d+)", line)}
        for line in log.splitlines() if "sample=" in line and "failed=" in line]
if not rows:
    raise SystemExit("No completed samples")
times = sorted(r["latency_ms"] for r in rows)
gap = max((b["elapsed_ms"] - a["elapsed_ms"] for a, b in zip(rows, rows[1:])), default=0)
duration = rows[-1]["elapsed_ms"]
ok = (duration >= 86400000 and gap <= 15000 and
      all(r["sample"] == i + 1 and not r["failed"] for i, r in enumerate(rows)) and
      "--- PASS: TestIsolatedSoak" in log and log.rstrip().endswith("PASS"))
print(json.dumps(dict(samples=len(rows), elapsed_ms=duration, max_gap_ms=gap,
                      p50_ms=times[len(times)//2], p95_ms=times[(len(times)-1)*95//100],
                      peak_queue=max(r["backlog"] for r in rows), last=rows[-1],
                      fixture_24h_pass=ok), indent=2))
