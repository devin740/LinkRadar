import type { ReactNode } from "react";
import {
  ArrowUpRight,
  ArrowRight,
  Clock3,
  History,
  X,
  ChartColumn,
  Activity as Pulse,
  Radio,
  Layers,
  Globe,
  Code2,
  Database,
  PackageOpen,
} from "lucide-react";
import type { Activity, Page, Item, Facet, Filter } from "./bridge";
import type { Translate } from "./i18n";
import { sections, parentOf, label, relativeTime } from "./Catalog";
import { Latest, collectionLabel } from "./Collection";
import crawler from "../../../web/static/crawler.webp";

type Place = "catalog" | "jobs" | "sites" | "code" | "sources" | "software";
type BrowseProps = {
  t: Translate;
  lang: string;
  overview?: Page;
  canBrowse: boolean;
  visit: (dest: Place, category?: string) => void;
};
type Props = BrowseProps & {
  recent: string[];
  searchBox: ReactNode;
  hot: string[];
  options: Facet[];
  show: (v: Item) => void;
  search: (s: string) => void;
  clear: () => void;
  empty: ReactNode;
  monitoring: ReactNode;
  clock: number;
  bytes: (s: string) => string;
  change: (patch: Partial<Filter>) => void;
};
type MetricsProps = BrowseProps & {
  live?: Activity | null;
  clock: number;
  bytes: (s: string) => string;
  describe: (v: string, t: Translate) => string;
  state: string;
  metrics?: Page;
  resume: boolean;
  action: (v: string) => void;
  statsError: boolean;
  retry: () => void;
  canMonitor: boolean;
  sensors?: Facet[];
};
function Graph({
  metrics,
  t,
  lang,
}: {
  metrics?: Page;
  t: Translate;
  lang: string;
}) {
  const rows = metrics?.hourly?.slice(-48) ?? [];
  const max = Math.max(2, ...rows.map((r) => r.created + r.updated));
  const ticks = rows.filter(
    (_, i) => i === 0 || i === rows.length - 1 || i % 12 === 0,
  );
  const stamp = (value: string) =>
    new Date(value).toLocaleString(lang, {
      hour: "2-digit",
      hourCycle: "h23",
      month: "numeric",
      day: "numeric",
    });
  return (
    <div className="monitorBox chartBox">
      <h3>
        <ChartColumn />
        {t("采集动态")}
        <small>{t("最近 48 小时")}</small>
      </h3>
      <div className="legend">
        {(["created", "updated"] as const).map((k) => (
          <span key={k}>
            <i />
            {t(k === "created" ? "新增" : "更新")}{" "}
            <b>
              {rows.length
                ? rows.reduce((sum, r) => sum + r[k], 0).toLocaleString()
                : "—"}
            </b>
          </span>
        ))}
      </div>
      {rows.length ? (
        <>
          <div className="histogram" role="img" aria-label={t("最近 48 小时")}>
            <div>
              <small>{max.toLocaleString()}</small>
              <small>{Math.round(max / 2).toLocaleString()}</small>
              <small>0</small>
            </div>
            {rows.map((r) => (
              <div
                key={r.start}
                title={
                  stamp(r.start) +
                  " · " +
                  t("新增") +
                  " " +
                  r.created +
                  " · " +
                  t("更新") +
                  " " +
                  r.updated
                }
              >
                <i style={{ height: (100 * r.created) / max + "%" }} />
                <i style={{ height: (100 * r.updated) / max + "%" }} />
              </div>
            ))}
          </div>
          <div className="timeScale">
            {ticks.map((r) => (
              <span key={r.start}>{stamp(r.start)}</span>
            ))}
          </div>
          <details>
            <summary>{t("查看数据表")}</summary>
            <table>
              <thead>
                <tr>
                  <th>{t("时间")}</th>
                  <th>{t("新增")}</th>
                  <th>{t("更新")}</th>
                </tr>
              </thead>
              <tbody>
                {rows
                  .slice()
                  .reverse()
                  .map((r) => (
                    <tr key={r.start}>
                      <td>{stamp(r.start)}</td>
                      <td>{r.created}</td>
                      <td>{r.updated}</td>
                    </tr>
                  ))}
              </tbody>
            </table>
          </details>
        </>
      ) : (
        <p>{t("暂无统计数据")}</p>
      )}
    </div>
  );
}
// Older agents do not expose the embedded status page.
export function Metrics({
  t,
  lang,
  live,
  clock,
  describe,
  bytes,
  state,
  overview,
  metrics,
  statsError,
  resume,
  action,
  retry,
  canMonitor,
  canBrowse,
  sensors,
  visit,
}: MetricsProps) {
  const stat = (key: string) =>
    sensors?.find((x) => x.kind === "percent" && x.value === key)?.count ??
    metrics?.options?.find(
      (x) =>
        x.value === key && ["summary", "percent", "bytes"].includes(x.kind),
    )?.count;
  const n = (value?: number) => value?.toLocaleString() ?? "—";
  const count = (id: string) =>
    overview?.items?.find((v) => v.id === id)?.count;
  const devices =
    metrics?.options
      ?.filter((x) => x.kind === "provider")
      .sort((a, b) => b.count - a.count) || [];
  const platforms = devices.slice(0, 5).map((x) => ({
    name: label("provider", x.value, t, x.label),
    value: x.count,
  }));
  if (devices.length > 5)
    platforms.push({
      name: t("其他"),
      value: devices.slice(5).reduce((a, b) => a + b.count, 0),
    });
  const limit = Math.max(1, ...platforms.map((p) => p.value));
  const checked = stat("7 天链接检查"),
    valid = stat("7 天有效链接");
  const ratio =
    checked && valid != null
      ? Math.min(100, Math.round((100 * valid) / checked))
      : null;
  const tasks = live?.now || [];
  // Keep catalog pagination independent. Web includes non-fork repositories once
  // in the headline and 24-hour figures, but excludes websites and app releases.
  const resources = count("catalog");
  const projects = count("code");
  const combined =
    resources == null || projects == null ? undefined : resources + projects;
  const stats: [string, number | undefined, Place, ReactNode][] = [
    ["已收录资源", combined, "catalog", <Layers />],
    ["已收录网站", count("sites"), "sites", <Globe />],
    ["开源项目", count("code"), "code", <Code2 />],
  ];
  if (canMonitor)
    stats.push(
      ["24 小时新增", stat("24 小时新增"), "jobs", <ChartColumn />],
      ["已启用来源", live?.enabled, "sources", <Radio />],
    );
  return (
    <>
      {canBrowse && (
        <section className="quick statRail">
          {stats.map(([name, value, dest, icon]) => (
            <button
              key={name}
              onClick={() => visit(dest)}
              title={
                dest === "catalog"
                  ? t("资源库") +
                    " " +
                    n(resources) +
                    " · " +
                    t("开源项目") +
                    " " +
                    n(projects)
                  : undefined
              }
            >
              <span>
                {icon}
                {t(name)}
              </span>
              <strong>{n(value)}</strong>
            </button>
          ))}
          {canMonitor && (
            <button
              className="reliability"
              onClick={() => visit("jobs")}
              title={t("7 天有效链接") + " " + n(valid) + " / " + n(checked)}
            >
              <i
                style={{
                  background:
                    "conic-gradient(#20bd83 " +
                    (ratio ?? 0) +
                    "%, var(--line) 0)",
                }}
              >
                <b>{ratio == null ? "—" : ratio + "%"}</b>
              </i>
              <span>
                {t("已检查链接有效率")}
                <small>
                  {t("近 7 天")} · {n(valid)} / {n(checked)}
                </small>
              </span>
            </button>
          )}
        </section>
      )}
      {canMonitor && (
        <>
          <section className="runningBox">
            <div className="liveLine">
              <b data-state={state}>
                <Pulse />
                {collectionLabel(state, t)}
              </b>
              <span>
                {t("运行中")} <strong>{n(live?.active)}</strong>
              </span>
              <span>
                {t("排队")} <strong>{n(live?.waiting)}</strong>
              </span>
              <span>
                {n(live?.pages_min)} {t("页/分钟")}
              </span>
              <span>
                {n(live?.new_hour)} {t("条新资源/小时")}
              </span>
              {!!live?.failed && (
                <button
                  className="fault issues"
                  onClick={() => action("issues")}
                >
                  {t("来源异常")} {live.failed}
                </button>
              )}
              {resume && live?.paused && (
                <button onClick={() => action("resume")}>
                  {t("恢复采集")}
                </button>
              )}
              {resume && live?.network_paused && (
                <button onClick={() => action("network")}>
                  {t("恢复后台联网")}
                </button>
              )}
              <button onClick={() => visit("jobs")}>
                {t("查看运行详情")} <ArrowRight />
              </button>
            </div>
            <div className="systemLine">
              {[
                ["cpu", "CPU"],
                ["memory", "内存"],
                ["disk", "磁盘"],
              ].map(([key, name]) => (
                <span key={key}>
                  {t(name)}
                  <meter value={stat(key) ?? 0} max={100} />
                  {stat(key) == null ? "—" : stat(key) + "%"}
                </span>
              ))}
              <span>
                <Database />
                {t("数据库")} {bytes(String(stat("database"))) || "—"}
              </span>
              <span>
                {t("上次成功")}{" "}
                {relativeTime(live?.last_success, clock, t) || "—"}
              </span>
            </div>
            <div className="jobLines">
              {tasks.length ? (
                tasks.map((j) => (
                  <button key={j.id} onClick={() => visit("jobs", j.id)}>
                    <i />
                    <strong>{j.source || describe(j.kind, t)}</strong>
                    <span>
                      {describe(j.kind, t)}{" "}
                      {j.mode && " · " + describe(j.mode, t)}
                    </span>
                    <time>
                      <Clock3 />
                      {relativeTime(j.started, clock, t)}
                    </time>
                    <ArrowUpRight />
                  </button>
                ))
              ) : (
                <p>{t(live ? "暂无运行中的任务" : "正在读取状态")}</p>
              )}
            </div>
          </section>
          {statsError && (
            <button onClick={retry}>
              {t("统计暂不可用")} · {t("重试")}
            </button>
          )}
          <section className="metricsGrid">
            <Graph {...{ metrics, lang, t }} />
            <div className="monitorBox platforms">
              <h3>
                <Layers />
                {t("链接平台")}
              </h3>
              {platforms.length ? (
                platforms.map((p) => (
                  <div key={p.name}>
                    <span>{p.name}</span>
                    <div>
                      <i style={{ width: (100 * p.value) / limit + "%" }} />
                    </div>
                    <b>{n(p.value)}</b>
                  </div>
                ))
              ) : (
                <p>{t("暂无统计数据")}</p>
              )}
            </div>
          </section>
        </>
      )}
    </>
  );
}
export function Dashboard({
  t,
  lang,
  recent,
  searchBox,
  hot,
  overview,
  canBrowse,
  options,
  show,
  visit,
  search,
  clear,
  empty,
  monitoring,
  clock,
  bytes,
  change,
}: Props) {
  const count = (id: string) =>
    overview?.items?.find((v) => v.id === id)?.count;
  const n = (value?: number) => value?.toLocaleString(lang) ?? "—";
  const cats = options.filter((x) => x.kind === "category");
  const totals = new Map<string, number>();
  cats.forEach((x) =>
    totals.set(parentOf(x), (totals.get(parentOf(x)) || 0) + x.count),
  );
  return (
    <>
      <section className="hero">
        <img src={crawler} alt="" draggable={false} />
        <h2>
          {t("资源雷达，一搜即达")}
          <em>。</em>
        </h2>
        {searchBox}
        <div className="hotline">
          {!!recent.length ? (
            <>
              <History />
              {recent.map((q) => (
                <button key={q} onClick={() => search(q)}>
                  {q}
                </button>
              ))}
              <button aria-label={t("清空记录")} onClick={clear}>
                <X />
              </button>
            </>
          ) : hot.length ? (
            <>
              <b>{t("热门搜索")}</b>
              {hot.slice(0, 6).map((q) => (
                <button key={q} onClick={() => search(q)}>
                  {q}
                </button>
              ))}
            </>
          ) : null}
        </div>
      </section>
      {empty}
      {monitoring}
      {canBrowse && (
        <>
          <div className="browseHeading">
            <h3 className="dashHeading">
              {t(count("catalog") === 0 ? "浏览" : "分类浏览")}
            </h3>
            {count("apps") != null && (
              <button onClick={() => visit("software")}>
                <PackageOpen />
                {t("开源软件")} <strong>{n(count("apps")!)}</strong>
                <ArrowRight />
              </button>
            )}
          </div>
          <section className="jumpTiles">
            {[
              ...sections.slice(0, 3),
              ["code", "代码", Code2] as const,
              ...sections.slice(3),
              ["sites", "网站", Globe] as const,
            ].map(([id, name, Icon]) => {
              const directory = id === "sites" || id === "code";
              const children = directory
                ? overview?.options?.filter((x) => x.kind === id) || []
                : cats.filter(
                    (x) => parentOf(x) === id && x.value !== id && x.count > 0,
                  );
              const total = directory
                ? count(id)
                : cats.length
                  ? (totals.get(id) ?? 0)
                  : undefined;
              const jump = (child?: string) =>
                directory ? visit(id, child) : visit("catalog", child || id);
              return (
                <article key={id}>
                  <button className="tileHead" onClick={() => jump()}>
                    <i>
                      <Icon />
                    </i>
                    {t(name)}
                    <small>{total == null ? "—" : n(total)}</small>
                  </button>
                  <div className="tileLinks">
                    {children.slice(0, 6).map((x) => (
                      <button key={x.value} onClick={() => jump(x.value)}>
                        {id === "code" && lang.startsWith("en") && x.parent
                          ? x.parent
                          : t(x.label)}
                      </button>
                    ))}
                  </div>
                </article>
              );
            })}
          </section>
          {!!overview?.recent?.length && (
            <Latest
              recent={overview.recent}
              go={() => visit("catalog")}
              open={show}
              t={t}
              {...{ clock, bytes, change, cats }}
            />
          )}
        </>
      )}
    </>
  );
}
