import { useState } from "react";
import { SlidersHorizontal, BookOpen, ExternalLink, X } from "lucide-react";
import { languages, type Translate } from "./i18n";
import { drive } from "./Catalog";
import type { Item } from "./bridge";
import "./plan.css";

const categories = {
  software: "软件",
  video: "影视",
  movie: "电影",
  anime: "动漫",
  book: "书籍",
  music: "音乐",
  game: "游戏",
  dataset: "数据集",
  course: "课程",
  code: "代码",
  document: "文档",
  cloud: "网盘",
};
export const scopes = {
  online: "联网搜索",
  hybrid: "综合搜索",
  library: "收录库",
  dht: "DHT 索引",
};
export type Plan = {
  scope: keyof typeof scopes;
  language: string;
  category: string;
  provider: string;
};
const defaults: Plan = {
  scope: "library",
  language: "",
  category: "",
  provider: "",
};
export const contentLanguages = Object.fromEntries(
  Object.entries(languages)
    .filter(([code]) => code !== "zh-TW")
    .map(([code, label]) => [
      code.split("-")[0],
      code === "zh-CN" ? "中文" : label,
    ]),
);

export function usePlan(
  instance: string,
  hybrid = false,
  language = "",
  indexed = true,
  online = true,
) {
  const key = "search.preferences." + instance;
  const [plan, set] = useState<Plan>(() => {
    // Store only the explicit choices, never the search text or the target URL.
    try {
      const p = JSON.parse(localStorage.getItem(key) || "null");
      if (
        p &&
        Object.hasOwn(scopes, p.scope) &&
        (indexed || p.scope !== "hybrid")
      )
        return {
          scope:
            p.scope === "dht" || (online && p.sourceVersion === 2)
              ? p.scope
              : defaults.scope,
          language: Object.hasOwn(contentLanguages, p.language)
            ? p.language
            : "",
          category: Object.hasOwn(categories, p.category) ? p.category : "",
          provider: Object.hasOwn(drive, p.provider) ? p.provider : "",
        };
    } catch {
      /* damaged preferences */
    }
    return {
      ...defaults,
      scope: online && hybrid && indexed ? ("hybrid" as const) : defaults.scope,
      language: Object.hasOwn(contentLanguages, language) ? language : "",
    };
  });
  function change(v: Partial<Plan>) {
    const value = { ...plan, ...v };
    set(value);
    localStorage.setItem(key, JSON.stringify({ ...value, sourceVersion: 2 }));
  }
  // A shortcut can select the local library for the current query without
  // changing the user's persisted search preference.
  return [plan, change, set] as const;
}
export function PlanControls({
  configureEngines,
  onlineDisabled = false,
  indexed = true,
  onlineUnavailable = false,
  plan,
  change,
  t,
}: {
  onlineDisabled?: boolean;
  configureEngines?: () => void;
  indexed?: boolean;
  onlineUnavailable?: boolean;
  plan: Plan;
  change: (v: Partial<Plan>) => void;
  t: Translate;
}) {
  const [show, set] = useState(false);
  const local = plan.scope === "library" || plan.scope === "dht";
  const configured =
    plan.language || (!local && (plan.category || plan.provider));
  const opts = (values: Record<string, string>, scope = false) =>
    Object.entries(values).map(([key, label]) => (
      <option
        key={key}
        value={key}
        disabled={scope && onlineUnavailable && key === "online"}
      >
        {t(label)}
        {scope && onlineUnavailable && key === "online"
          ? " · " + t("不可用")
          : ""}
      </option>
    ));
  return (
    <>
      <select
        className="scopeSelect"
        value={
          onlineUnavailable && plan.scope === "online" ? "library" : plan.scope
        }
        aria-label={t("搜索范围")}
        onChange={(e) =>
          change({ scope: e.currentTarget.value as Plan["scope"] })
        }
      >
        {opts(
          indexed
            ? scopes
            : {
                online: scopes.online,
                library: scopes.library,
                dht: scopes.dht,
              },
          true,
        )}
      </select>
      <button
        type="button"
        className="planTrigger"
        aria-label={t("搜索偏好")}
        aria-haspopup="dialog"
        data-set={!!configured}
        onClick={() => set(true)}
      >
        <SlidersHorizontal />
        <span>
          {plan.language ? contentLanguages[plan.language] : t("偏好")}
        </span>
      </button>
      {!local && onlineDisabled && (
        <small className="searchGate" role="status">
          {t("联网搜索未开启")}
        </small>
      )}
      {show && (
        <dialog
          className="planDialog"
          ref={(el) => {
            if (el && !el.open) el.showModal();
          }}
          onCancel={() => set(false)}
        >
          <h3>
            <SlidersHorizontal />
            {t("搜索偏好")}
          </h3>
          <p>
            {t(
              local
                ? "仅查询当前实例已收录的内容，无需外部请求。"
                : "搜索词只发送给当前实例已启用并授权的来源。",
            )}
          </p>
          {configureEngines && (
            <button
              type="button"
              onClick={() => {
                set(false);
                configureEngines();
              }}
            >
              {t("联网搜索设置")}
            </button>
          )}
          <label>
            {t("优先语言")}
            <select
              value={plan.language}
              name="preference"
              onChange={(e) => change({ language: e.currentTarget.value })}
            >
              <option value="">{t("自动识别")}</option>
              {opts(contentLanguages)}
            </select>
          </label>
          {!local && (
            <>
              <label>
                {t("目标分类")}
                <select
                  value={plan.category}
                  name="intentCategory"
                  onChange={(e) => change({ category: e.currentTarget.value })}
                >
                  <option value="">{t("全部分类")}</option>
                  {opts(categories)}
                </select>
              </label>
              <label>
                {t("目标平台")}
                <select
                  value={plan.provider}
                  name="intentProvider"
                  onChange={(e) => change({ provider: e.currentTarget.value })}
                >
                  <option value="">{t("全部平台")}</option>
                  {opts(drive)}
                </select>
              </label>
            </>
          )}
          <p>{t("偏好从下次搜索生效。需要精确匹配时，请在结果中筛选。")}</p>
          <footer>
            <button
              type="button"
              onClick={() => change({ ...defaults, scope: plan.scope })}
            >
              {t("重置偏好")}
            </button>
            <button
              type="button"
              className="primary"
              onClick={() => set(false)}
            >
              {t("完成")}
            </button>
          </footer>
        </dialog>
      )}
    </>
  );
}

export function SearchTargets({
  plan,
  change,
  t,
}: {
  plan: Plan;
  change: (v: Partial<Plan>) => void;
  t: Translate;
}) {
  if (
    !["online", "hybrid"].includes(plan.scope) ||
    (!plan.category && !plan.provider)
  )
    return null;
  return (
    <div className="selection searchTargets">
      {plan.category && (
        <button onClick={() => change({ category: "" })}>
          {t("目标分类")} ·{" "}
          {t(categories[plan.category as keyof typeof categories])} <X />
        </button>
      )}
      {plan.provider && (
        <button onClick={() => change({ provider: "" })}>
          {t("目标平台")} · {t(drive[plan.provider])} <X />
        </button>
      )}
    </div>
  );
}

export function References({
  items,
  t,
  open,
}: {
  items: Item[];
  t: Translate;
  open: (url: string) => void;
}) {
  const [show, set] = useState(false);
  return (
    <>
      <button onClick={() => set(true)}>
        <BookOpen />
        {t("出版信息")} {items.length}
      </button>
      {show && (
        <dialog
          className="planDialog references"
          ref={(el) => {
            if (el && !el.open) el.showModal();
          }}
          onCancel={() => set(false)}
        >
          <h3>{t("出版信息")}</h3>
          <p>{t("仅供查阅，不计入资源数量。")}</p>
          {items.map((v, i) => (
            <button key={i} onClick={() => open(v.url)}>
              <ExternalLink />
              <span>
                {v.title}
                <small>{v.info}</small>
              </span>
            </button>
          ))}
          <footer>
            <button onClick={() => set(false)}>{t("关闭")}</button>
          </footer>
        </dialog>
      )}
    </>
  );
}
