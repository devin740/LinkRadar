import { useEffect, useState, useRef } from "react";
import { useQuery } from "@tanstack/react-query";
import {
  Activity as Pulse,
  CircleAlert,
  CalendarClock,
  ChevronRight,
  ChevronLeft,
  Database,
  ListChecks,
  Globe,
  History,
  ChartNoAxesCombined,
  Pause,
  Play,
  RotateCw,
  X,
  Clock,
  RefreshCw,
} from "lucide-react";
import {
  api,
  type Activity,
  type Filter,
  type Item,
  type Command,
  type Session,
} from "./bridge";
import type { Translate } from "./i18n";
import { Report } from "./Report";

type Props = {
  focusJob?: string;
  inspect?: (path: string) => void;
  instance: Session;
  initial: Filter;
  t: Translate;
  live?: Activity | null;
  describe: (value: string, t: Translate) => string;
  date: (v: string) => string;
  bytes: (v: string) => string;
  run: (action: string, v?: Item, opts?: Partial<Command>) => Promise<boolean>;
  handle: (e: unknown) => void;
  source: (name: string) => void;
  browse: (item: Item) => void;
  resource: (v: Item) => void;
};

const views = [
  ["queue", "任务队列", ListChecks],
  ["runs", "采集记录", History],
  ["staged", "入库条目", Database],
  ["frontier", "爬虫动态", Globe],
  ["metrics", "运行统计", ChartNoAxesCombined],
  ["events", "事件日志", CircleAlert],
] as const;
const states: Record<string, string[]> = {
  queue: [
    "running",
    "queued",
    "stalled",
    "issues",
    "succeeded",
    "partial",
    "failed",
    "dead",
    "cancelled",
  ],
  runs: ["running", "completed", "partial", "no_updates", "timeout", "failed"],
  staged: ["pending", "failed", "done"],
  frontier: ["done", "failed", "skipped"],
  events: ["info", "warn", "error"],
};
const jobKinds = [
  "discover",
  "ingest_staged",
  "check_links",
  "online_search",
  "saved_matches",
  "reclassify",
  "classify_model",
  "retention",
  "backup",
];
const modes = [
  "incremental",
  "backfill",
  "search",
  "sync",
  "reconcile",
  "topics",
];
const lanes = [
  "background",
  "interactive",
  "check",
  "maintenance",
  "native_dht",
];
const two = (n: number) => String(n).padStart(2, "0");
function duration(start: string, end?: string) {
  const s = Math.floor(
    ((end ? Date.parse(end) : Date.now()) - Date.parse(start)) / 1000,
  );
  if (!Number.isFinite(s)) return "—";
  if (s < 0) return "00:00";
  return (
    (s >= 3600 ? two(Math.floor(s / 3600)) + ":" : "") +
    two(Math.floor(s / 60) % 60) +
    ":" +
    two(s % 60)
  );
}
function Elapsed({ start, end }: { start: string; end?: string }) {
  const [, tick] = useState(0);
  useEffect(() => {
    if (end) return;
    const timer = setInterval(() => tick((n) => n + 1), 1000);
    return () => clearInterval(timer);
  }, [end]);
  return <time>{duration(start, end)}</time>;
}
export function TaskCenter({
  focusJob,
  inspect,
  instance,
  initial,
  t,
  live,
  describe,
  date,
  bytes,
  run,
  handle,
  source,
  browse,
  resource,
}: Props) {
  const base = { ...initial, category: "queue", per_page: 24 };
  const [filter, set] = useState<Filter>(base),
    [draft, type] = useState(""),
    [focus, select] = useState(focusJob || ""),
    [picked, pick] = useState<string[]>([]),
    [frozen, freeze] = useState(false),
    [busy, lock] = useState(false);
  const scope = filter.category,
    queue = scope === "queue",
    runs = scope === "runs",
    staged = scope === "staged",
    frontier = scope === "frontier",
    events = scope === "events",
    metrics = scope === "metrics";
  const manage = instance.permissions?.includes("jobs:manage");
  const [prompt, ask] = useState<{
    action: string;
    item?: Item;
    ids?: string[];
  }>();
  const area = useRef<HTMLDivElement>(null);
  const query = useQuery({
    queryKey: [instance.instance_id, instance.generation, "operations", filter],
    queryFn: () => api.List(instance.generation, "jobs", "", filter),
    placeholderData: (old, prev) =>
      JSON.stringify(prev?.queryKey.slice(0, 2)) ===
        JSON.stringify([instance.instance_id, instance.generation]) &&
      (prev?.queryKey[3] as Filter)?.category === scope
        ? old
        : undefined,
    refetchInterval:
      frozen || prompt ? false : metrics ? 30000 : queue ? 3000 : 6000,
    refetchOnWindowFocus: !frozen && !prompt,
    retry: 1,
  });
  const page = query.data,
    rows = page?.items ?? [],
    current = rows.find((r) => r.id === focus),
    eligible = rows.filter((r) => r.state === "failed").map((r) => r.id);
  const marked = eligible.filter((id) => picked.includes(id));
  useEffect(() => {
    if (query.error) handle(query.error);
  }, [query.error]);
  function change(f: Partial<Filter>, reset = false) {
    const next = { ...(reset ? base : filter), page: 1, ...f };
    set(next);
    type(next.tag);
    pick([]);
    select("");
    ask(undefined);
    area.current?.scrollTo(0, 0);
  }
  function jump(category: string, check = "", run_id = "") {
    change({ category, check, run_id }, true);
  }
  useEffect(() => {
    if (!query.isPlaceholderData && page?.page && page.page !== filter.page)
      change({ page: page.page });
  }, [page, query.isPlaceholderData]);
  useEffect(() => {
    const esc = (e: KeyboardEvent) => {
      if (e.key === "Escape") {
        if (prompt) ask(undefined);
        else select("");
      }
    };
    window.addEventListener("keydown", esc);
    return () => window.removeEventListener("keydown", esc);
  }, [prompt]);
  const text = (code: string) => describe(code, t);
  const state = (s: string) =>
    s === "issues"
      ? t("24 小时异常")
      : s === "pending" && staged
        ? t("待入库")
        : s === "done" && staged
          ? t("已入库")
          : text(s);
  const title = (v: Item) =>
    events
      ? text(v.title)
      : queue
        ? v.boundary || text(v.title)
        : staged && v.detail
          ? v.detail
          : v.title;
  const why = (v: Item) =>
    [v.description, v.run?.reason]
      .filter(Boolean)
      .map((k) => text(k!))
      .join(" · ");
  const sub = (v: Item) =>
    events
      ? v.title + " · #" + v.id
      : queue
        ? [
            v.boundary && text(v.title),
            v.job?.mode && text(v.job.mode),
            text(v.info),
          ]
            .filter(Boolean)
            .join(" · ")
        : staged
          ? (v.detail ? v.title + " · " : "") +
            "#" +
            v.id +
            " · " +
            t("尝试") +
            " " +
            v.count
          : frontier
            ? "HTTP " + (v.info === "0" ? "—" : v.info)
            : text(v.info) + " · #" + v.id;
  function options(
    key: "check" | "kind" | "lane" | "sort",
    label: string,
    list: string[],
  ) {
    return (
      <select
        aria-label={t(label)}
        value={filter[key] || ""}
        onChange={(e) => change({ [key]: e.target.value })}
      >
        <option value="">{t(label)}</option>
        {list.map((v) => (
          <option key={v} value={v}>
            {v === "new" ? t("最新") : v === "old" ? t("最早") : state(v)}
          </option>
        ))}
      </select>
    );
  }
  function metric(
    label: string,
    value: number | undefined,
    view: string,
    check: string,
    Icon: typeof Clock,
  ) {
    const active = view === scope && filter.check === check;
    return (
      <button
        aria-pressed={active}
        data-check={check}
        onClick={() => jump(view, active ? "" : check)}
      >
        <span>
          <Icon />
          {t(label)}
        </span>
        <strong>{value?.toLocaleString() ?? "—"}</strong>
      </button>
    );
  }
  async function apply() {
    if (!prompt || busy) return;
    lock(true);
    try {
      if (
        await run(prompt.action, prompt.item, {
          q: "",
          through: "",
          filter: initial,
          ids: prompt.ids,
        })
      ) {
        pick([]);
        select("");
      } else await query.refetch();
      ask(undefined);
    } finally {
      lock(false);
    }
  }
  function action(v: Item) {
    if (!manage) return;
    if (staged && v.state === "failed")
      return (
        <button onClick={() => ask({ action: "retryStaged", ids: [v.id] })}>
          <RotateCw />
          {t("重新入库")}
        </button>
      );
    if (!queue) return;
    if (
      v.state === "queued" ||
      (v.state === "running" && v.title === "online_search")
    )
      return (
        <button onClick={() => ask({ action: "cancelJob", item: v })}>
          {t("取消任务")}
        </button>
      );
    if (
      ["partial", "failed", "dead", "cancelled"].includes(v.state) &&
      v.title !== "online_search"
    )
      return (
        <button onClick={() => ask({ action: "retry", item: v })}>
          <RotateCw />
          {t("重试")}
        </button>
      );
  }
  function stats(v: Item) {
    const r = v.run,
      j = v.job;
    if (j?.total)
      return (
        <span className="taskProgress">
          {j.done} / {j.total}
          <progress max={j.total} value={j.done} />
        </span>
      );
    if (r && v.state !== "running")
      return (
        <>
          {t("新增")} <b>{r.created}</b> · {t("更新")} {r.updated}
        </>
      );
    if (frontier)
      return (
        <>
          {t("链接")} {v.count}
        </>
      );
    if (events) return v.info || why(v) || t("系统");
    if (staged)
      return why(v) || text(v.boundary || "") || t("尝试") + " " + v.count;
    if (v.state === "running")
      return (
        <>
          {t("已运行")} <Elapsed start={j?.started || v.date} />
        </>
      );
    if (v.state === "queued")
      return (
        <>
          {t("优先级")} {j?.priority}
        </>
      );
    return why(v) || t("尝试") + " " + v.count;
  }
  function details(v: Item) {
    const r = v.run,
      j = v.job;
    const line = (label: string, value?: string | number) =>
      value !== "" &&
      value != null && (
        <div>
          <dt>{t(label)}</dt>
          <dd>{value}</dd>
        </div>
      );
    return (
      <section className="taskInspect" aria-label={t("任务详情")}>
        <div className="taskCaption">
          <strong>{t("任务详情")}</strong>
          <button aria-label={t("关闭")} onClick={() => select("")}>
            <X />
          </button>
        </div>
        <h3>{title(v)}</h3>
        <p>{sub(v)}</p>
        {why(v) && <p className="taskReason">{why(v)}</p>}
        {v.state === "stalled" && (
          <p>{t("执行进程无响应或租约已到期，等待回收。")}</p>
        )}
        <dl>
          {line("状态", state(v.state))}
          {!frontier && line("编号", "#" + v.id)}
          {line(
            runs ? "开始时间" : frontier ? "抓取时间" : "创建时间",
            date(v.date),
          )}
          {queue && j && (
            <>
              {line("优先级", j.priority)}
              {line("尝试", v.count + " / " + j.max_attempts)}
              {line("开始时间", date(j.started))}
              {line("工作进程", j.worker)}
              {line("租约到期", date(j.lease))}
            </>
          )}
          {j &&
            ["pending", "queued"].includes(v.state) &&
            line("计划时间", date(j.scheduled))}
          {line("结束时间", date(j?.finished || v.updated || ""))}
          {r?.job && runs && line("关联任务", "#" + r.job)}
          {j?.run_id && line("采集记录", "#" + j.run_id)}
          {frontier && line("链接", v.count)}
          {staged && line("条目标识", v.info)}
          {staged && line("入库结果", text(v.boundary || ""))}
          {staged && j?.resource_id && line("资源编号", "#" + j.resource_id)}
          {events && line("来源", v.info || t("系统"))}
        </dl>
        {r && (
          <>
            <h4>
              {t("采集结果")} · {state(r.outcome)}
            </h4>
            {r.outcome === "running" && !r.candidates && !r.requests ? (
              <p>{t("执行中，完成后显示入库统计。")}</p>
            ) : (
              <dl className="runBreakdown">
                {line("请求", r.requests || 0)}
                {line("列表页", r.pages || 0)}
                {line("详情页", r.details || 0)}
                {line("跳过", r.skipped || 0)}
                {line("候选", r.candidates)}
                {line("新增链接", r.new_links || 0)}
                {line("新增", r.created)}
                {line("更新", r.updated)}
                {line("未变化", r.duplicates || 0)}
                {line("拒绝", r.rejected)}
                {line("入库失败", r.failed)}
              </dl>
            )}
          </>
        )}
        <div className="taskCommands">
          {action(v)}
          {inspect && (runs || j?.run_id) && (
            <button
              onClick={() =>
                inspect("/admin/runs/" + (runs ? v.id : j?.run_id))
              }
            >
              {t("运行详情")}
            </button>
          )}
          {!staged && (runs || j?.run_id) && (
            <button onClick={() => jump("staged", "", runs ? v.id : j?.run_id)}>
              {t("查看入库条目")}
            </button>
          )}
          {j?.run_id && (
            <button onClick={() => jump("runs", "", j.run_id)}>
              {t("采集记录")}
            </button>
          )}
          {v.origin && !frontier && (
            <button
              onClick={() =>
                source(events ? v.info : queue ? title(v) : v.title)
              }
            >
              {t("查看来源")}
            </button>
          )}
          {staged && j?.resource_id ? (
            <button
              className="openResource"
              onClick={() =>
                resource({
                  ...v,
                  id: j.resource_id!,
                  title: v.detail,
                  info: "",
                  detail: "",
                  description: "",
                  date: v.updated || v.date,
                  job: undefined,
                  state: "published",
                  boundary: "",
                })
              }
            >
              {t("打开资源")}
            </button>
          ) : (
            v.origin && (
              <button onClick={() => browse(v)}>{t("查看资源")}</button>
            )
          )}
        </div>
      </section>
    );
  }

  const confirmTitle =
    prompt?.action === "cancelJob"
      ? t("取消任务")
      : prompt?.action === "retry"
        ? t("重试")
        : t("重新入库");
  return (
    <section className="taskCenter">
      <div className="taskTotals">
        {metric("运行中", live?.active, "queue", "running", Pulse)}
        {metric("排队中", live?.waiting, "queue", "queued", CalendarClock)}
        {metric(
          "24 小时异常",
          live?.recent_failures,
          "queue",
          "issues",
          CircleAlert,
        )}
        {metric("待入库", live?.staged, "staged", "pending", Clock)}
        {metric("入库失败", live?.broken, "staged", "failed", Database)}
      </div>
      <div className="taskTabs">
        {views.map(([k, label, Icon]) => (
          <button
            key={k}
            aria-pressed={k === scope}
            onClick={() => jump(k, k === "staged" ? "failed" : "")}
          >
            <Icon />
            {t(label)}
          </button>
        ))}
        <button
          className="taskRefresh"
          title={t(frozen ? "继续自动刷新" : "暂停自动刷新")}
          aria-label={t(frozen ? "继续自动刷新" : "暂停自动刷新")}
          onClick={() => freeze((x) => !x)}
        >
          {frozen ? <Play /> : <Pause />}
          <span>{t(frozen ? "已暂停刷新" : "自动刷新")}</span>
        </button>
      </div>
      {!metrics && (
        <form
          className="taskFilters"
          onSubmit={(e) => {
            e.preventDefault();
            change({ tag: draft.trim() });
          }}
        >
          <input
            type="search"
            aria-label={t("筛选任务")}
            placeholder={t(
              frontier
                ? "搜索域名"
                : queue || events
                  ? "名称、类型或编号"
                  : "来源或编号",
            )}
            value={draft}
            onChange={(e) => {
              type(e.target.value);
              if (!e.target.value) change({ tag: "" });
            }}
          />
          <button type="submit">{t("筛选")}</button>
          {options("check", "全部状态", states[scope])}
          {(queue || runs) &&
            options(
              "kind",
              queue ? "全部类型" : "全部模式",
              queue ? jobKinds : modes,
            )}
          {events &&
            options(
              "kind",
              "全部类型",
              page?.options?.map((o) => o.value) || [],
            )}
          {queue && options("lane", "全部队列", lanes)}
          {queue && options("sort", "运行优先", ["new", "old"])}
          {filter.run_id && (
            <button type="button" onClick={() => change({ run_id: "" })}>
              #{filter.run_id}
              <X />
            </button>
          )}
          {(filter.check ||
            filter.tag ||
            filter.kind ||
            filter.lane ||
            filter.sort ||
            filter.run_id) && (
            <button type="button" onClick={() => jump(scope)}>
              {t("清除筛选")}
            </button>
          )}
          {staged && manage && eligible.length > 0 && (
            <>
              <label>
                <input
                  type="checkbox"
                  checked={marked.length === eligible.length}
                  onChange={(e) => pick(e.target.checked ? eligible : [])}
                />
                {t("本页失败")}
              </label>
              <button
                type="button"
                disabled={marked.length === 0 || query.isPlaceholderData}
                onClick={() => ask({ action: "retryStaged", ids: marked })}
              >
                {t("重新入库")} ({marked.length})
              </button>
            </>
          )}
        </form>
      )}
      {live && (
        <div className="taskMeta">
          <span data-online={live.healthy}>
            <i />
            {t("工作进程")} {live.workers ?? "—"}
          </span>
          <span>
            {t("近 1 分钟抓取")} {live.pages_min ?? "—"}
          </span>
          <span>
            {t("近 1 小时新增")} {live.new_hour ?? "—"}
          </span>
          {!!live.stuck && (
            <button onClick={() => jump("queue", "stalled")}>
              {t("失去响应")} {live.stuck}
            </button>
          )}
          {frontier && <span>{t("最近 500 次抓取")}</span>}
          {(live.paused || live.network_paused) && (
            <strong>
              {t(live.network_paused ? "网络已暂停" : "采集已暂停")}
            </strong>
          )}
          {instance.permissions?.includes("collection:manage") &&
            !live.network_paused && (
              <button
                onClick={() =>
                  void run("collection", undefined, { enabled: live.paused })
                }
              >
                {t(live.paused ? "恢复采集" : "暂停采集")}
              </button>
            )}
        </div>
      )}
      {query.isError && (
        <button onClick={() => void query.refetch()}>
          <RefreshCw />
          {t("加载失败，重试")}
        </button>
      )}
      {query.isLoading && <div className="taskEmpty">{t("加载中…")}</div>}
      {metrics && page && <Report {...{ page, t, date, bytes, describe }} />}
      {!metrics && page && (
        <>
          <div className={"taskBody" + (current ? " inspecting" : "")}>
            <div
              className="taskList"
              ref={area}
              aria-busy={query.isPlaceholderData}
              inert={query.isPlaceholderData}
            >
              {!rows.length && (
                <div className="taskEmpty">
                  <ListChecks />
                  {t(
                    staged && filter.check === "failed"
                      ? "暂无入库失败条目"
                      : "暂无匹配记录",
                  )}
                </div>
              )}
              {rows.map((v) => (
                <div
                  key={v.id}
                  className="taskRow"
                  data-state={v.state}
                  data-current={focus === v.id}
                >
                  {staged && manage && (
                    <input
                      type="checkbox"
                      aria-label={t("选择条目") + " " + v.id}
                      checked={marked.includes(v.id)}
                      disabled={v.state !== "failed"}
                      onChange={(e) =>
                        pick(
                          e.target.checked
                            ? [...picked, v.id]
                            : picked.filter((id) => id !== v.id),
                        )
                      }
                    />
                  )}
                  <button
                    className="taskEntry"
                    aria-expanded={focus === v.id}
                    onClick={() => select(focus === v.id ? "" : v.id)}
                  >
                    <div>
                      <strong title={title(v)}>{title(v)}</strong>
                      <small>{sub(v)}</small>
                    </div>
                    <span className="taskState">
                      <i />
                      {state(v.state)}
                    </span>
                    <span className="taskStat">{stats(v)}</span>
                    <div className="taskTime">
                      <small>
                        {queue ? (
                          "#" + v.id
                        ) : runs ? (
                          <Elapsed start={v.date} end={v.updated} />
                        ) : (
                          why(v)
                        )}
                      </small>
                      <time>
                        {date(
                          v.job?.finished ||
                            (v.state === "queued"
                              ? v.job?.scheduled
                              : v.job?.started) ||
                            v.updated ||
                            v.date,
                        )}
                      </time>
                    </div>
                    <ChevronRight />
                  </button>
                </div>
              ))}
            </div>
            {current && details(current)}
          </div>
          <div className="taskPager">
            <span>
              {page.visible_total.toLocaleString()} {t("条结果")}
            </span>
            <select
              aria-label={t("每页")}
              value={filter.per_page}
              onChange={(e) => change({ per_page: Number(e.target.value) })}
            >
              {[12, 24, 50, 100].map((n) => (
                <option key={n} value={n}>
                  {t("每页")} {n}
                </option>
              ))}
            </select>
            <button
              disabled={filter.page <= 1 || query.isPlaceholderData}
              aria-label={t("上一页")}
              onClick={() => change({ page: filter.page - 1 })}
            >
              <ChevronLeft />
            </button>
            <span>
              {page.page} / {Math.max(1, page.pages)}
            </span>
            <button
              disabled={filter.page >= page.pages || query.isPlaceholderData}
              aria-label={t("下一页")}
              onClick={() => change({ page: filter.page + 1 })}
            >
              <ChevronRight />
            </button>
          </div>
        </>
      )}
      {prompt && (
        <dialog
          className="taskScrim"
          ref={(el) => {
            if (el && !el.open) el.showModal();
          }}
          onCancel={(e) => {
            e.preventDefault();
            if (!busy) ask(undefined);
          }}
          onKeyDown={(e) => e.stopPropagation()}
        >
          <section
            role="alertdialog"
            aria-modal="true"
            aria-label={confirmTitle}
          >
            <h3>{confirmTitle}</h3>
            <p>
              {prompt.item
                ? title(prompt.item) + " · #" + prompt.item.id
                : t("选中条目") + " · " + prompt.ids?.length}
            </p>
            <div className="taskCommands">
              <button disabled={busy} autoFocus onClick={() => ask(undefined)}>
                {t("返回")}
              </button>
              <button
                className="primary"
                disabled={busy}
                onClick={() => void apply()}
              >
                {t("确认")}
              </button>
            </div>
          </section>
        </dialog>
      )}
    </section>
  );
}
