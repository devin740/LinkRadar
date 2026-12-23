import { Avatar } from "./Avatar";
import { useState } from "react";
import { useQuery } from "@tanstack/react-query";
import { ArrowUpRight, Globe2, Radio, Settings2, Sprout } from "lucide-react";
import {
  api,
  type Filter,
  type Inventory,
  type Item,
  type Command,
} from "./bridge";
import type { Translate } from "./i18n";
import { reason } from "./ui";

export const siteTypes = ["resources", "seeds", "websites"];
export const seedTypes = ["inventory", "custom"];
const descriptions: Record<string, string> = {
  "": "采集器与站点合并计数，同一站点只计一次。下方列出可管理的来源。",
  scheduled: "采集器定期运行。启用数量不含即时搜索引擎。",
  search: "原站搜索使用爬虫找到的公开页面。",
  rss: "包括手动添加和自动发现的 RSS 订阅。",
  auto: "爬虫发现的 RSS 订阅，已计入 RSS 总数。",
  inventory: "内置网址分批轮转，不代表已抓取或已有资源。",
  custom: "自定义种子优先参与每轮抓取。",
  resources: "发现过资源链接的站点。资源通过审核后才会在资源库显示。",
  seeds: "从种子网址进入的站点，可能同时也是资源站。",
  websites: "包括待访问、访问失败和已抓取的站点。",
};
export function OriginNav({
  t,
  stats: i,
  category,
  select,
  configure,
  manage,
  error,
  retry,
}: {
  t: Translate;
  stats?: Inventory | null;
  category: string;
  select: (key: string) => void;
  configure: (id: string) => void;
  manage: boolean;
  error: boolean;
  retry: () => void;
}) {
  const tabs = [
    ["", "全部来源", undefined],
    ["scheduled", "定时采集", i?.scheduled],
    ["search", "即时搜索", i?.engines],
    ["rss", "RSS", i?.rss],
    ["auto", "自动订阅", i?.feeds],
    ["resources", "资源站", i?.resources],
    ["seeds", "种子站", i?.seeds],
    ["websites", "发现网站", i?.websites],
    ["inventory", "内置种子", i?.builtin],
    ["custom", "自定义种子", i?.custom],
  ] as const;
  return (
    <section className="origins">
      <div className="inventory">
        <Globe2 />
        {t("收录来源")} <strong>{i?.total.toLocaleString() ?? "—"}</strong>
        <Radio />
        {t("已启用采集器")}{" "}
        <strong>{i?.sources.toLocaleString() ?? "—"}</strong>
        <Sprout />
        {t("配置种子")} <strong>{i?.configured.toLocaleString() ?? "—"}</strong>
        {manage && (
          <div>
            <button onClick={() => configure("webcrawl")}>
              <Settings2 />
              {t("种子设置")}
            </button>
            <button onClick={() => configure("netsearch")}>
              {t("采集主题")}
            </button>
          </div>
        )}
      </div>
      <div className="sourceTabs">
        {tabs.map(([k, title, n]) => (
          <button
            key={k}
            data-source={k}
            aria-pressed={category === k}
            onClick={() => select(k)}
          >
            {t(title)}
            {n != null && <small>{n.toLocaleString()}</small>}
          </button>
        ))}
      </div>
      <small className="explain">
        {t(descriptions[category] || "")}
        {category === "search" && i && (
          <>
            {" "}
            {t("引擎可用")} {i.available} / {i.adapters} ·{" "}
            {t(
              i.external_search
                ? "外部搜索已授权"
                : "外部搜索关闭，可在「采集主题」中授权。",
            )}
          </>
        )}
        {["scheduled", "rss", "auto"].includes(category) &&
          " " + t("页签数字为启用数，列表包含已停用来源。")}
        {category === "inventory" && i && (
          <>
            {" "}
            {i.rotation} {t("小时一轮")} ·{" "}
            {t(i.default_seeds ? "使用内置种子" : "不使用内置种子")} ·
          </>
        )}{" "}
        {i && !i.crawler && seedTypes.includes(category) && t("全网爬虫未启用")}
        {error && <button onClick={retry}>{t("重试")}</button>}
      </small>
    </section>
  );
}

export function SiteResult({
  iconEpoch,
  t,
  v,
  show,
  browse,
  selected,
  seed,
}: {
  t: Translate;
  v: Item;
  show: () => void;
  browse: () => void;
  selected: boolean;
  seed: boolean;
  iconEpoch?: string;
}) {
  return (
    <article className={"siteResult" + (selected ? " selected" : "")}>
      <Avatar
        name={v.url || v.info || v.title}
        path={!seed && v.state === "ok" ? "/icon/site/" + v.id : undefined}
        epoch={iconEpoch}
      />
      <button className="rowMain" onClick={show}>
        <strong>{v.title}</strong>
        {!seed && (
          <small>
            {v.info} · {t(v.detail)} ·{" "}
            {t(
              (
                {
                  pending: "待访问",
                  ok: "正常",
                  blocked: "受限",
                  unreachable: "无法连接",
                  hidden: "已隐藏",
                } as Record<string, string>
              )[v.state] || v.state,
            )}
            {v.current && " · " + t("种子站")}
          </small>
        )}
      </button>
      {!seed && (
        <small>
          {t("已抓取")} {v.size} · {t("资源页")} {v.count} · {t("链接")}{" "}
          {v.boundary}
        </small>
      )}
      {v.origin && v.count > 0 && (
        <button onClick={browse}>
          {t("查看资源")}
          <ArrowUpRight />
        </button>
      )}
    </article>
  );
}

const tuningLabels: Record<string, string> = {
  run_minutes: "每轮最长分钟",
  site_pages: "普通站页数",
  max_depth: "普通站深度",
  candidate_pages: "疑似资源站页数",
  candidate_max_depth: "疑似资源站深度",
  resource_site_pages: "资源站页数",
  resource_max_depth: "资源站深度",
  new_hosts_per_page: "每页新增域名",
  recrawl_hours: "普通站重访（小时）",
  resource_recrawl_hours: "资源站重访（小时）",
  queue_cap: "队列软上限",
};
export function DiscoveryDialog({
  id,
  epoch,
  t,
  initial,
  close,
  run,
  error,
}: {
  id: string;
  epoch: string;
  t: Translate;
  initial: Filter;
  close: () => void;
  run: (action: string, v: Item, opts: Partial<Command>) => Promise<boolean>;
  error: string;
}) {
  const [busy, setBusy] = useState(false);
  const { data, error: loadError } = useQuery({
    queryKey: [epoch, "discovery", id],
    queryFn: () => api.List(epoch, "discovery", id, initial),
    gcTime: 0,
    refetchOnWindowFocus: false,
  });
  const v = data?.items?.[0];
  const crawler = id === "webcrawl";
  return (
    <dialog
      ref={(el) => {
        if (el && !el.open) el.showModal();
      }}
      onCancel={close}
      onKeyDown={(e) => e.stopPropagation()}
    >
      <form
        className="editor"
        onSubmit={async (e) => {
          e.preventDefault();
          if (!v || busy) return;
          const form = new FormData(e.currentTarget);
          setBusy(true);
          if (
            await run(crawler ? "crawler" : "harvest", v, {
              q: String(form.get("entries") || ""),
              name: String(form.get("exclude") || ""),
              enabled: form.has("builtin"),
              ...(!crawler && { external_search: form.has("external") }),
              interval: Number(form.get("interval")),
              batch: Number(form.get("batch")),
              page_budget: Number(form.get("page_budget")),
              concurrency: Number(form.get("concurrency")),
              tuning: v.tuning?.map((limit) => ({
                ...limit,
                value: Number(form.get(limit.key)),
              })),
              no_render: form.has("no_render"),
            })
          )
            close();
          else setBusy(false);
        }}
      >
        <h3>
          <Settings2 />
          {t(crawler ? "种子设置" : "采集主题")}
        </h3>
        {v && (
          <>
            {!crawler && (
              <>
                <label className="feedChoice">
                  <input
                    type="checkbox"
                    name="external"
                    defaultChecked={v.enabled}
                  />
                  {t("允许外部搜索")}
                </label>
                <small>
                  {t(
                    "会向已启用的外部引擎发送搜索词和采集主题。请在「即时搜索」单独启用所需引擎。",
                  )}
                </small>
              </>
            )}
            {crawler && (
              <label className="feedChoice">
                <input
                  type="checkbox"
                  name="builtin"
                  defaultChecked={v.enabled}
                />
                {t("使用内置种子")}
              </label>
            )}
            <label>
              {t(crawler ? "自定义种子" : "主题词")}
              <textarea
                name="entries"
                rows={6}
                maxLength={16000}
                placeholder={t(crawler ? "每行一个公开网址" : "每行一个关键词")}
                defaultValue={v.tags?.join("\n")}
              />
            </label>
            {crawler ? (
              <label>
                {t("排除域名")}
                <textarea
                  name="exclude"
                  rows={3}
                  maxLength={5000}
                  defaultValue={v.description}
                />
              </label>
            ) : (
              <label>
                {t("每轮主题数")}
                <input
                  type="number"
                  min={1}
                  max={50}
                  required
                  name="batch"
                  defaultValue={v.count}
                />
              </label>
            )}
            <label>
              {t("间隔（秒）")}
              <input
                type="number"
                min={60}
                max={86400}
                required
                name="interval"
                defaultValue={v.interval}
              />
            </label>
            {crawler && !!v.page_budget && (
              <>
                <label>
                  {t("每轮页数上限")}
                  <input
                    name="page_budget"
                    type="number"
                    min={1}
                    max={3000}
                    defaultValue={v.page_budget}
                    required
                  />
                </label>
                <label>
                  {t("并发上限")}
                  <input
                    name="concurrency"
                    type="number"
                    min={1}
                    max={32}
                    defaultValue={v.concurrency}
                    required
                  />
                </label>
                <small>
                  {t(
                    "默认每轮 120 页、并发 4。调高会增加本机负载，仍遵循站点限速。",
                  )}
                </small>
              </>
            )}
            {crawler && !!v.tuning?.length && (
              <details className="crawlLimits">
                <summary>{t("采集深度与预算")}</summary>
                {v.tuning.map((x) => (
                  <label key={x.key}>
                    {t(tuningLabels[x.key] || x.key)}
                    <input
                      type="number"
                      name={x.key}
                      required
                      min={x.min}
                      max={x.max}
                      defaultValue={x.value}
                    />
                  </label>
                ))}
                <label>
                  {t("禁用浏览器渲染")}
                  <input
                    type="checkbox"
                    name="no_render"
                    defaultChecked={v.no_render}
                  />
                </label>
              </details>
            )}
            <small>{t("下次采集时生效，不会自动启用已停用的来源。")}</small>
          </>
        )}
        {(error || loadError) && (
          <p role="alert">{error || reason(loadError)}</p>
        )}
        <div className="actions">
          <button disabled={!v || busy} className="primary">
            {t("保存")}
          </button>
          <button type="button" onClick={close}>
            {t("取消")}
          </button>
        </div>
      </form>
    </dialog>
  );
}

// Engine consent is instance-wide. A user must see the recipients before
// enabling it. Never change background harvest topics or intervals here.
const suggested = new Set([
  "search-melost",
  "search-yunso",
  "search-torrentscsv",
]);
export function EngineDialog({
  epoch,
  t,
  initial,
  run,
  close,
  retry,
  error,
}: {
  epoch: string;
  t: Translate;
  initial: Filter;
  close: () => void;
  retry?: () => void;
  error: string;
  run: (action: string, v: Item, opts: Partial<Command>) => Promise<boolean>;
}) {
  const [busy, setBusy] = useState(false);
  const [selection, setSelection] = useState<Set<string>>();
  const { data, isError, isPending, refetch } = useQuery({
    queryKey: [epoch, "search-gate"],
    queryFn: () => api.List(epoch, "discovery", "netsearch", initial),
    gcTime: 0,
    staleTime: Infinity,
    refetchOnWindowFocus: false,
  });
  const v = data?.items?.[0];
  const options = (data?.options || []).filter((o) => o.kind === "engine");
  options.sort(
    (a, b) => Number(suggested.has(b.value)) - Number(suggested.has(a.value)),
  );
  const enabled = options.filter((o) => o.count).map((o) => o.value);
  const selected =
    selection ||
    new Set(
      options
        .filter((o) => o.count || (!v?.enabled && suggested.has(o.value)))
        .map((o) => o.value),
    );
  const changed = options.filter(
    (o) => selected.has(o.value) !== Boolean(o.count),
  );
  const save = async () => {
    if (!v || !selected.size || busy) return;
    setBusy(true);
    try {
      const ok = await run("harvest", v, {
        scope: "engine_selection",
        external_search: true,
        q: "",
        fields: changed.map((o) => ({ key: o.value, value: o.revision || "" })),
        ids: changed.filter((o) => selected.has(o.value)).map((o) => o.value),
      });
      if (ok) {
        close();
        retry?.();
      }
    } finally {
      setBusy(false);
    }
  };
  return (
    <dialog
      className="planDialog engineChooser"
      ref={(el) => {
        if (el && !el.open) el.showModal();
      }}
      onCancel={(e) => {
        e.preventDefault();
        if (!busy) close();
      }}
      onKeyDown={(e) => e.stopPropagation()}
    >
      <h3>
        <Radio />
        {t("扩展联网搜索")}
      </h3>
      <p>
        {t(
          "开启后，搜索词和采集主题可能发送至勾选的外部来源。此设置对当前实例持续生效，可在「采集主题」撤销授权。",
        )}
      </p>
      {isPending ? (
        <p>{t("加载中")}</p>
      ) : isError || !v || !options.length ? (
        <p>{t("无法读取来源，请检查连接或更新服务端。")}</p>
      ) : (
        <>
          <div className="engineChoices">
            <strong>
              {t("已选择")} {selected.size} / {options.length}
            </strong>
            <button
              disabled={busy}
              onClick={() =>
                setSelection(
                  new Set([
                    ...selected,
                    ...options
                      .filter((x) => suggested.has(x.value))
                      .map((x) => x.value),
                  ]),
                )
              }
            >
              {t("添加常用来源")}
            </button>
            <button
              disabled={busy}
              onClick={() => setSelection(new Set(enabled))}
            >
              {t("还原选择")}
            </button>
          </div>
          <div className="engineList">
            {options.map((o) => (
              <label key={o.value}>
                <input
                  type="checkbox"
                  checked={selected.has(o.value)}
                  disabled={busy}
                  onChange={(event) => {
                    const next = new Set(selected);
                    if (event.target.checked) next.add(o.value);
                    else next.delete(o.value);
                    setSelection(next);
                  }}
                />
                {o.label}
              </label>
            ))}
          </div>
          <small>{t("每次搜索会根据关键词、语言和来源可用性选择引擎。")}</small>
        </>
      )}
      {error && <p role="alert">{t(error)}</p>}
      <footer>
        <button disabled={busy} onClick={close}>
          {t("取消")}
        </button>
        {(isError || error) && (
          <button
            disabled={busy}
            onClick={() => {
              setSelection(undefined);
              void refetch();
            }}
          >
            {t("刷新")}
          </button>
        )}
        <button
          className="primary"
          disabled={!selected.size || busy || !v}
          onClick={() => void save()}
        >
          {t(
            retry
              ? v?.enabled
                ? "保存并重新搜索"
                : "授权并重新搜索"
              : v?.enabled
                ? "保存"
                : "授权并保存",
          )}
        </button>
      </footer>
    </dialog>
  );
}
