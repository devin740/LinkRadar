import { useEffect, useRef, useState } from "react";
import type { Filter, Facet } from "./bridge";
import type { Translate } from "./i18n";

import { Search } from "lucide-react";

const projectOrders = [
  ["", "星标最多"],
  ["forks", "Forks"],
  ["growth", "7日净增"],
  ["discovered", "新收录"],
  ["pushed", "最近更新"],
  ["new", "创建时间"],
] as const;
type DirectoryProps = Pick<Props, "filter" | "change" | "t">;
export function ProjectTabs({ filter, change, t }: DirectoryProps) {
  return (
    <div
      className="softwareTabs projectTabs"
      role="group"
      aria-label={t("项目排序")}
    >
      {projectOrders.map(([order, label]) => (
        <button
          type="button"
          key={order}
          aria-pressed={filter.sort === order}
          onClick={() => {
            if (filter.sort !== order) change({ sort: order });
          }}
        >
          {t(label)}
        </button>
      ))}
    </div>
  );
}

type Props = {
  code: boolean;
  t: Translate;
  filter: Filter;
  change: (delta: Partial<Filter>) => void;
  clear: () => void;
  options: Facet[];
  expanded: boolean;
  retry?: () => void;
};
export function DirectoryFilters({
  code,
  t,
  filter,
  change,
  clear,
  options,
  expanded,
  retry,
}: Props) {
  const [opened, setOpened] = useState<Record<string, boolean>>({});
  const group = (k: string) => options.filter((x) => x.kind === k);
  const cats = group("category"),
    byId = new Map(cats.map((x) => [x.value, x]));
  const path: string[] = [];
  for (
    let k = filter.category;
    k && !path.includes(k);
    k = byId.get(k)?.parent || ""
  )
    path.unshift(k);
  function row(
    title: string,
    key: "category" | "tag" | "kind" | "topic",
    items: Facet[],
    selected = "",
    base = "",
  ) {
    if (!items.length && !selected) return null;
    const values = items.slice();
    if (selected && !values.some((x) => x.value === selected))
      values.unshift({ kind: key, value: selected, label: selected, count: 0 });
    const id = key + ":" + base;
    const more = opened[id] ?? expanded;
    const limit = key === "category" ? 8 : 10;
    const shown = more ? values : values.slice(0, limit);
    const active = values.find((x) => x.value === selected);
    if (active && !shown.includes(active)) shown[shown.length - 1] = active;
    const choose = (value: string) =>
      change({
        [key]: value,
        ...(key === "category" ? { tag: "", topic: "" } : {}),
      });
    return (
      <div className="directoryRow" key={key + base} data-filter={key}>
        <b>{t(title)}</b>
        <div>
          <button aria-pressed={!selected} onClick={() => choose(base)}>
            {t("全部")}
          </button>
          {shown.map((x) => (
            <button
              key={x.value}
              aria-pressed={x.value === selected}
              onClick={() => choose(x.value === selected ? base : x.value)}
            >
              {t(x.label || x.value)}
              {x.count > 0 &&
                !filter.provider &&
                !filter.check &&
                !filter.tag &&
                !filter.topic &&
                !filter.kind && <small>{x.count.toLocaleString()}</small>}
            </button>
          ))}
        </div>
        {values.length > limit && (
          <button
            className="moreTags"
            aria-expanded={more}
            onClick={() => setOpened({ ...opened, [id]: !more })}
          >
            {t(more ? "收起" : "更多")}
          </button>
        )}
      </div>
    );
  }
  const names = [
    ["", "引用最多"],
    ["new", "最新"],
    ["resource", "资源最多"],
  ];
  return (
    <section className={"directoryPanel" + (expanded ? " expanded" : "")}>
      {retry && (
        <button onClick={retry}>
          {t("加载筛选失败")} · {t("重试")}
        </button>
      )}
      {["", ...path].map((k, i) =>
        row(
          !i ? (code ? "领域" : "分类") : "子分类",
          "category",
          cats.filter((x) =>
            k ? x.parent === k : !x.parent || !byId.has(x.parent),
          ),
          path[i],
          k,
        ),
      )}
      {row(code ? "语言" : "标签", "tag", group("tag"), filter.tag)}
      {code && row("平台", "kind", group("platform"), filter.kind)}
      {code && row("标签", "topic", group("topic"), filter.topic)}
      <div className="directorySearch">
        <DirectorySearch {...{ t, code, filter, change }} />
          {code && filter.sort === "growth" && (
            <small>{t("仅显示近 7 天星标净增为正的项目")}</small>
          )}
          {expanded && code && (
            <input
              aria-label={t("项目标签")}
              placeholder={t("项目标签")}
              value={filter.topic || ""}
              onChange={(e) => change({ topic: e.target.value })}
            />
          )}
          {!code && (
            <select
              aria-label={t("排序")}
              value={filter.sort}
              onChange={(e) => change({ sort: e.target.value })}
            >
              {names.map(([key, name]) => (
                <option value={key} key={key}>
                  {t(name)}
                </option>
              ))}
            </select>
          )}
          {!code && (
            <button
              aria-pressed={filter.check === "resources"}
              onClick={() => change({ check: filter.check ? "" : "resources" })}
            >
              {t("仅资源站")}
            </button>
          )}
          {(!code ||
            filter.provider ||
            filter.topic ||
            filter.category ||
            filter.kind ||
            filter.tag) && <button onClick={clear}>{t("清除筛选")}</button>}
      </div>
    </section>
  );
}

export function DirectorySearch({
  code,
  t,
  filter,
  change,
}: DirectoryProps & { code: boolean }) {
  const latest = useRef(change);
  useEffect(() => {
    latest.current = change;
  }, [change]);
  const [text, setText] = useState(filter.provider);
  const [composing, compose] = useState(false);
  useEffect(() => setText(filter.provider), [filter.provider]);
  useEffect(() => {
    if (composing || text === filter.provider) return;
    const timer = setTimeout(() => latest.current({ provider: text }), 320);
    return () => clearTimeout(timer);
  }, [text, filter.provider, composing]);
  const label = t(code ? "搜索项目" : "搜索网站");
  return (
    <form
      className="quickSearch"
      role="search"
      onSubmit={(e) => {
        e.preventDefault();
        if (!composing && text !== filter.provider) change({ provider: text });
      }}
    >
      <Search />
      <input
        type="search"
        aria-label={t("筛选名称")}
        value={text}
        placeholder={label}
        onCompositionStart={() => compose(true)}
        onCompositionEnd={() => compose(false)}
        onChange={(e) => setText(e.target.value)}
      />
      <button type="submit">{t("搜索")}</button>
    </form>
  );
}
