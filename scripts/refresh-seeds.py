"""Export optional URLs from administrator-provided files for manual review."""
import hashlib
import json
import re
import sys
import tarfile
from collections import Counter
from pathlib import Path
from urllib.parse import urlsplit

root = Path(__file__).resolve().parents[1]
inputs = Path(sys.argv[1])
crawler = root / "internal/crawler"
hosts = {}
domain = re.compile(r"(?:[a-z0-9](?:[a-z0-9-]{0,61}[a-z0-9])?\.)+[a-z]{2,63}")
blocked = {"localhost", "local", "example", "test", "internal", "invalid", "onion",
           "example.com", "example.org", "example.net", "bit.ly", "t.co", "tinyurl.com",
           "drive.google.com", "docs.google.com", "github.com", "raw.githubusercontent.com",
           "youtube.com", "youtu.be", "facebook.com", "twitter.com", "t.me", "discord.gg"}


# Keep the generator and the runtime exclusion list in sync.
excluded = (crawler / "urlnorm.go").read_text().split("var noCrawlHosts = []string{", 1)[1].split("}", 1)[0]
blocked.update(re.findall(r'"([^"]+)"', excluded))


def add(url, source):
    try:
        u = urlsplit(url)
    except ValueError:
        return
    h = u.netloc.lower()
    if u.scheme != "https" or len(h) > 253 or not domain.fullmatch(h):
        return
    if any(h == x or h.endswith("." + x) for x in blocked):
        return
    hosts.setdefault(h.removeprefix("www."), (h, source))


for host in re.findall(r'https://([^/"]+)', (crawler / "seeds.go").read_text()):
    add("https://" + host, "existing")
for item in json.loads((inputs / "arch").read_text())["urls"]:
    if item["active"] and (item["completion_pct"] or 0) >= .98 and item["last_sync"]:
        add(item["url"], "mirror")
with tarfile.open(inputs / "books.tar.gz") as books:
    for entry in books:
        if not entry.isfile() or not re.fullmatch(r"[^/]+/(books|courses|casts|more)/[^/]+\.md", entry.name):
            continue
        text = books.extractfile(entry).read(4_000_000).decode()
        for link in re.findall(r"\]\((https://[^)\s]+)", text):
            add(link, "learning")
with (inputs / "catalog").open() as f:
    for line in f:
        row = json.loads(line)
        if row["status"] == "active" and row["access_mode"] == ["open"] and row.get("api_status") != "inactive":
            add(row["link"], "catalog")

# Stable mixing keeps adjacent batches geographically diverse. Store domains only.
rows = [(h, source) for h, source in hosts.values() if source != "existing"]
rows.sort(key=lambda item: hashlib.sha256(item[0].encode()).digest())
print(Counter(source for h, source in rows))
if len(rows) < 5000:
    sys.exit("Unexpectedly small registry")
# Never write private source inventories into the repository or the release image.
with (inputs / "candidate-urls.txt").open("x", encoding="utf-8") as output:
    for host, _ in rows:
        output.write(f"https://{host}/\n")
