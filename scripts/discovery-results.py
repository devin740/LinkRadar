"""Build auditable tables from the catalog, test logs and two read-only SQL exports."""
import argparse
from collections import Counter
import csv
import json
from pathlib import Path
import re

ROOT = Path(__file__).resolve().parents[1]
parser = argparse.ArgumentParser()
parser.add_argument("catalog", type=Path)
parser.add_argument("evidence", type=Path, help="cn.cover, jp.cover, tests.tsv, before.txt and after.txt")
parser.add_argument("--cases", type=Path, default=ROOT / "testdata/global-cases.jsonl")
args = parser.parse_args()
out = args.evidence


def clean(value):
    value = " ".join(str(value).split())
    if value == "-":
        return "—"
    return "'" + value if value.startswith(("=", "@", "+", "-")) else value


def table(name, header, data):
    with (out / name).open("w", encoding="utf-8", newline="") as stream:
        writer = csv.writer(stream, delimiter="\t", lineterminator="\n")
        writer.writerow(header.split())
        writer.writerows([clean(v) for v in row] for row in data)


def pairs(name):
    raw = (out / name).read_text()
    return {key: (flag, ranks) for key, flag, ranks in re.findall(
        r'PAIR "([^"]+)" "[^"]+" (true|false) ([0-9/,]+)', raw)}


def reason(item):
    if item[0] == "true":
        return "通过"
    ranks = item[1].split(",")
    if set(ranks) == {"0/0"}:
        return "均未召回"
    if all(p.startswith("0/") for p in ranks):
        return "未召回正确项"
    return "干扰项领先或平分"


old, new = pairs("before.txt"), pairs("after.txt")
cases = [json.loads(line) for line in args.cases.read_text().splitlines() if line]
table("pairs.tsv", "ID 语言 特性 改前名次 改前结论 改后名次 改后结论", (
    [r["id"], r["language"], r["feature"], old[k][1], reason(old[k]), new[k][1], reason(new[k])]
    for r in cases for k in [r["id"]]))

records = json.loads(args.catalog.read_text())["records"]
routes = (ROOT / "internal/metadata/catalog.go").read_text().split("pages := map[string]string{")[1].split("}")[0]
paths = dict(re.findall(r'"([a-z0-9_-]+)":\s*"([^"]*)"', routes))
inv = dict((v[0], v[1:]) for line in (ROOT / "internal/metadata/inventory.tsv").read_text().splitlines()
           for v in [line.split("\t")])
with (out / "tests.tsv").open() as stream:
    trials = list(csv.DictReader(stream, delimiter="\t"))
adapters, sites, binding = {}, {}, {}
for region in ("cn", "jp"):
    for line in (out / (region + ".cover")).read_text().splitlines():
        if "|" not in line:
            continue
        kind, key, *row = line.split("|")
        if kind == "binding":
            if binding.setdefault(key, row[0]) != row[0]:
                raise ValueError("Inconsistent bindings " + key)
        elif kind == "site":
            sites[region, key] = row
        elif kind == "adapter":
            adapters[region, key] = row

table("adapters.tsv", "区域 适配器 通道 启用 状态 最近错误 资源数 近24h首见 参考数",
      ([region, k, *row] for (region, k), row in sorted(adapters.items())))
matrix, statuses = [], Counter()
for r in records:
    k, mode = r["id"], r["mode"]
    routes = binding[k].split(",") if binding[k] else []
    seed = paths.get(k, "") if inv[k][0] in ("F", "I", "B") else ""
    tests = [i for i in trials if i["adapter"] in routes]
    verified = any(int(i["matched"]) > 0 for i in tests)
    descriptions = []
    present = failure = seen = active = direct = False
    for region in ("cn", "jp"):
        state, crawled, hits, overlap = sites[region, k]
        seen |= int(crawled) > 0
        active |= int(hits) > 0
        descriptions.extend([state, crawled, hits, overlap])
        details = []
        for adapter in routes:
            kind, enabled, health, error, assets, day, refs = adapters[region, adapter]
            failure |= enabled == "t" and health in ("error", "failed", "cooldown")
            present |= int(assets) + int(refs) > 0
            direct |= int(assets) > 0
            details.append(f"{adapter} {enabled} {health} {error} 资源{assets} 参考{refs}")
        descriptions.append(" / ".join(details))
        region_tests = [t for t in tests if t["region"] == region]
        last = {t["adapter"]: t for t in region_tests}
        errors = [t["reason"] or t["status"] for t in last.values() if int(t["matched"]) == 0]
        if errors:
            outcome = "隔离失败 " + ", ".join(errors)
        elif last:
            outcome = "隔离可搜 " + str(sum(int(t["matched"]) for t in last.values()))
        elif any(adapters[region, a][2] in {"cooldown", "failed", "error"} for a in routes):
            outcome = "适配器异常或冷却"
        elif any(int(adapters[region, a][4]) or int(adapters[region, a][6]) for a in routes):
            outcome = "已有库证据"
        elif routes:
            outcome = "未完成验证"
        else:
            outcome = "未独立测试"
        descriptions.append(outcome)
    if mode in ("P", "V", "X", "O"):
        state = dict(P="待授权", V="待核验", X="排除", O="仅聚合映射")[mode]
    elif direct:
        state = "适配器有可搜资源"
    elif present:
        state = "适配器有目录参考"
    elif verified:
        state = "隔离验证通过"
    elif failure or tests:
        state = "接入失败或冷却"
    elif routes:
        state = "已有适配待验证"
    elif active:
        state = "仅同主机网页命中"
    elif seed or seen or mode == "I":
        state = "通用采集待验证"
    else:
        state = "已登记待适配"
    statuses[state] += 1
    test_text = ", ".join(i["region"] + " " + i["adapter"] + " " + i["status"] + " " +
                          i["matched"] + "/" + i["documents"] for i in tests)
    providers = ",".join(i["source"] + "/" + str(i["id"]) for i in r.get("providers") or [])
    matrix.append([k, r["group"], r["name"], r["locale"], r["category"], mode, r["api"], inv[k][1],
                   state, binding[k], seed, test_text, *descriptions, providers, r.get("conditions", ""),
                   r.get("crawler_needed", ""), r.get("evidence", "")])
header = ("ID 组 站点 语言地区 类别 模式 接口 主机 审核或实测结论 绑定 固定入口 隔离实测 "
          "国内站态 国内已爬页 国内同主机可搜 国内同主机配置数 国内适配器 国内验证 "
          "东京站态 东京已爬页 东京同主机可搜 东京同主机配置数 东京适配器 东京验证 机构映射 条件或障碍 适配提示 资料依据")
priority = [v for v in matrix if v[1] in ("core", "curated")]
table("sources.tsv", header, matrix)
table("priority-150.tsv", header, priority)
print("catalog", len(matrix), "priority", len(priority), "bound", sum(bool(v[9]) for v in matrix),
      "web seeds", sum(bool(v[10]) for v in matrix), "states", dict(statuses))
for region in ("cn", "jp"):
    print(region, "sites", sum(sites[region, v[0]][0] != "-" for v in matrix),
          "same-host-config", sum(int(sites[region, v[0]][3]) > 0 for v in matrix),
          "same-host-resource", sum(int(sites[region, v[0]][2]) > 0 for v in matrix),
          "multiple-products", sum(int(sites[region, v[0]][3]) > 1 for v in matrix))
