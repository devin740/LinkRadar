"""Run in the Compose directory on the test host. Only query the local library."""

import argparse
from http.client import HTTPConnection, HTTPException
import json
import statistics
import subprocess
import time
from urllib.parse import urlencode


SOURCES = {"web": "web:%", "dht": "native-dht", "kiwix": "meta-kiwix"}


def sample(channel):
    sql = """
        SELECT json_build_array(r.id,r.title) FROM resources r
        WHERE r.created_at > (SELECT applied_at FROM schema_migrations
                              WHERE version='0046_crawl_language_yield')
          AND r.origin_source LIKE :'source'
          AND r.status='published' AND r.category<>'adult'
          AND r.search_tsv<>''::tsvector AND char_length(r.title) BETWEEN 8 AND 70
          AND r.title !~ '[[:cntrl:]]'
          AND EXISTS (SELECT FROM resource_links l WHERE l.resource_id=r.id
                      AND l.status='active' AND l.check_state<>'invalid')
        ORDER BY r.created_at,r.id LIMIT 10;
    """
    # SSH sessions do not necessarily use a UTF-8 locale.
    rows = subprocess.check_output(
        ["docker", "compose", "exec", "-T", "-e", "PGCLIENTENCODING=UTF8",
         "postgres", "psql", "-U", "linkradar", "-XAtq", "-v", "ON_ERROR_STOP=1",
         "-v", "source=" + SOURCES[channel]], input=sql, encoding="utf-8"
    )
    return [json.loads(row) for row in rows.split("\n") if row]


def check(channel):
    rows = sample(channel)
    hits = errors = 0
    elapsed = []
    for rid, title in rows:
        # No redirects or environment proxies. Keep titles out of test output.
        conn = HTTPConnection("127.0.0.1", 7373, timeout=10)
        start = time.monotonic()
        try:
            conn.request("GET", "/api/v1/resources?" + urlencode({"q": title}))
            resp = conn.getresponse()
            if resp.status != 200:
                errors += 1
                continue
            items = json.load(resp)["items"] or []
            elapsed.append(round(1000 * (time.monotonic() - start)))
            hits += any(item["ID"] == rid for item in items)
        except (HTTPException, OSError, ValueError, KeyError, TypeError):
            errors += 1
        finally:
            conn.close()
    print(json.dumps({"channel": channel, "sample": len(rows), "hits": hits,
                      "errors": errors, "median_ms": statistics.median(elapsed) if elapsed else None}))
    return hits == len(rows) == 10


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("channels", nargs="+", choices=SOURCES)
    results = [check(c) for c in dict.fromkeys(parser.parse_args().channels)]
    raise SystemExit(0 if all(results) else 1)
