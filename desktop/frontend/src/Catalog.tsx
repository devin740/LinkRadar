export { pageSize } from "./Pager";
import { Avatar } from "./Avatar";
import { useState } from "react";
import {
  Film,
  Gamepad2,
  Boxes,
  BookOpen,
  GraduationCap,
  Files,
  Music2,
  FileText,
  LayoutGrid,
  List,
  ChevronDown,
  X,
  Layers,
} from "lucide-react";
import type { Facet, Filter, Item } from "./bridge";
import type { Translate } from "./i18n";

export const sections = [
  ["video", "影视", Film],
  ["game", "游戏", Gamepad2],
  ["software", "软件", Boxes],
  ["course", "课程", GraduationCap],
  ["book", "书籍", BookOpen],
  ["document", "文档", FileText],
  ["music", "音乐", Music2],
  ["files", "文件", Files],
] as const;
const fileCats = [
  "material",
  "dataset",
  "os-image",
  "source-archive",
  "binary-archive",
  "other",
  "uncategorized",
];
export function parentOf(v: Facet) {
  const p = v.parent || v.value;
  return fileCats.includes(p) ? "files" : p;
}
const languages: Record<string, string> = {
  zh: "中文",
  ja: "日本語",
  ko: "한국어",
  en: "English",
  de: "Deutsch",
  fr: "Français",
  es: "Español",
  pt: "Português",
  ru: "Русский",
  th: "ไทย",
  ar: "العربية",
  hi: "हिन्दी",
  vi: "Tiếng Việt",
  it: "Italiano",
  und: "未识别",
  unknown: "未知",
};
export const drive: Record<string, string> = {
  direct: "直接下载",
  doi: "DOI",
  arxiv: "arXiv",
  europepmc: "Europe PMC",
  jmlr: "JMLR",
  pmlr: "PMLR",
  acl: "ACL Anthology",
  gutenberg: "Project Gutenberg",
  standardebooks: "Standard Ebooks",
  librivox: "LibriVox",
  quark: "夸克网盘",
  baidu: "百度网盘",
  aliyun: "阿里云盘",
  pikpak: "PikPak",
  mobile: "移动云盘",
  guangya: "光鸭云盘",
  weiyun: "腾讯微云",
  jianguoyun: "坚果云",
  ctfile: "城通网盘",
  wenshushu: "文叔叔",
  cowtransfer: "奶牛快传",
  feiji: "小飞机网盘",
  feimao: "飞猫盘",
  unicom: "联通云盘",
  onedrive: "OneDrive",
  mega: "MEGA",
  dropbox: "Dropbox",
  uc: "UC 网盘",
  xunlei: "迅雷云盘",
  magnet: "磁力链接",
  ed2k: "电驴",
  lanzou: "蓝奏云",
  gdrive: "Google Drive",
  "115": "115 网盘",
  "123": "123 云盘",
  tianyi: "天翼云盘",
};
const state: Record<string, string> = {
  valid: "有效",
  unchecked: "未检查",
  invalid: "已失效",
  needs_code: "需要提取码",
  needs_login: "需要登录",
  restricted: "受限",
  unknown: "未知",
  unsupported: "不支持",
};
export function label(k: string, v: string, t: Translate, alt?: string) {
  const map =
    k === "language"
      ? languages
      : k === "provider"
        ? drive
        : k === "check"
          ? state
          : {};
  return t(map[v] || alt || v.replace(/^web:/, ""));
}
type Change = (patch: Partial<Filter>) => void;
type Shared = { filter: Filter; change: Change; t: Translate };
const clearTags = { genre: "", region: "", year: "", fmt: "", tag: "" };
const keys = [
  "category",
  "genre",
  "region",
  "year",
  "fmt",
  "tag",
  "language",
  "provider",
  "check",
  "days",
  "origin",
  "engine",
] as const;
export function hasFilters(f: Filter) {
  return !!f.topic || !!f.kind || keys.some((k) => f[k]);
}
export function ViewTools({
  filter,
  change,
  t,
  grid,
  layout,
  search,
  lang,
  resource,
}: Shared & {
  grid: boolean;
  layout: (g: boolean) => void;
  search: boolean;
  lang: string;
  resource: boolean;
}) {
  return (
    <div className="viewTools">
      {resource && (
        <select
          aria-label={t("排序")}
          value={filter.sort}
          onChange={(e) =>
            change({ sort: e.target.value, prefer: lang.split("-")[0] })
          }
        >
          {search && <option value="">{t("相关性")}</option>}
          <option value={search ? "new" : ""}>{t("最新")}</option>
          <option value="updated">{t("最近更新")}</option>
          <option value="language">{t("语言优先")}</option>
        </select>
      )}

      {([true, false] as const).map((v) => (
        <button
          key={String(v)}
          aria-label={t(v ? "网格视图" : "列表视图")}
          aria-pressed={grid === v}
          title={t(v ? "网格视图" : "列表视图")}
          onClick={() => {
            localStorage.setItem("catalog.view", v ? "grid" : "list");
            layout(v);
          }}
        >
          {v ? <LayoutGrid /> : <List />}
        </button>
      ))}
    </div>
  );
}

function Chips({
  title,
  kind,
  options,
  selected,
  choose,
  t,
}: {
  title: string;
  kind: string;
  options: Facet[];
  selected: string;
  choose: (v: string) => void;
  t: Translate;
}) {
  const [more, expand] = useState(false);
  const [needle, find] = useState("");
  if (!options.length && !selected && kind !== "tag") return null;
  const limit = kind === "tag" || kind === "origin" ? 7 : 10;
  const values = more
    ? options.filter((x) =>
        label(kind, x.value, t, x.label)
          .toLowerCase()
          .includes(needle.toLowerCase()),
      )
    : options.slice(0, limit);
  if (selected && !values.some((x) => x.value === selected))
    values.unshift(
      options.find((x) => x.value === selected) || {
        value: selected,
        label: selected,
        kind,
        count: 0,
      },
    );
  return (
    <div className="facetLine" data-kind={kind}>
      <b>{t(title)}</b>
      <div>
        <button aria-pressed={!selected} onClick={() => choose("")}>
          {t("全部")}
        </button>
        {values.slice(0, 120).map((x) => (
          <button
            key={x.value}
            aria-pressed={selected === x.value}
            title={label(kind, x.value, t, x.label)}
            onClick={() => choose(x.value === selected ? "" : x.value)}
          >
            {label(kind, x.value, t, x.label)}
            {x.count > 0 && <small>{x.count.toLocaleString()}</small>}
          </button>
        ))}
        {(options.length > limit || kind === "tag") && (
          <button
            className="showAll"
            aria-expanded={more}
            onClick={() => expand(!more)}
          >
            {t(more ? "收起" : "更多")}
            <ChevronDown />
          </button>
        )}
        {more && (options.length > 20 || kind === "tag") && (
          <input
            type="search"
            aria-label={t(title)}
            placeholder={t("筛选名称")}
            value={needle}
            onKeyDown={(e) => {
              if (
                e.key === "Enter" &&
                kind === "tag" &&
                needle.trim() &&
                !e.nativeEvent.isComposing
              )
                choose(needle.trim());
            }}
            onChange={(e) => find(e.target.value)}
          />
        )}
      </div>
    </div>
  );
}

type FacetProps = Shared & { options: Facet[]; clear: () => void };
export function Subcategories({
  filter,
  options,
  t,
  change,
  section,
}: Shared & { options: Facet[]; section: string }) {
  const subs = options.filter(
    (x) =>
      x.kind === "category" && parentOf(x) === section && x.value !== section,
  );
  if (section === "document") {
    for (const [value, label] of [
      ["paper", "论文"],
      ["report", "报告"],
    ]) {
      if (!subs.some((x) => x.value === value))
        subs.push({
          kind: "category",
          value,
          label,
          count: 0,
          parent: "document",
        } as Facet);
    }
  }
  return (
    <div className="sectionStrip subcategories" aria-label={t("分类")}>
      <button
        aria-pressed={filter.category === section}
        onClick={() => change({ category: section, ...clearTags })}
      >
        {t("全部")}
      </button>
      {subs.map((x) => (
        <button
          key={x.value}
          aria-pressed={x.value === filter.category}
          onClick={() => change({ category: x.value, ...clearTags })}
        >
          {t(x.label || x.value)}
          <small>{x.count.toLocaleString()}</small>
        </button>
      ))}
    </div>
  );
}
export function SectionStrip({
  filter: f,
  change,
  t,
  options,
  clear,
  visibleTotal,
}: FacetProps & { visibleTotal?: number }) {
  const cats = options.filter((x) => x.kind === "category");
  const section =
    sections.find((x) => x[0] === f.category)?.[0] ||
    cats.filter((x) => x.value === f.category).map(parentOf)[0] ||
    "";

  const sizes = new Map<string, number>();
  for (const c of cats) {
    const s = parentOf(c);
    sizes.set(s, (sizes.get(s) || 0) + c.count);
  }

  // The live list and the all-category aggregate are separate snapshots.
  // An unfiltered whole section is measured exactly by the list query.
  if (
    visibleTotal != null &&
    section &&
    section === f.category &&
    !hasFilters({ ...f, category: "", origin: "", engine: "" })
  ) {
    sizes.set(section, visibleTotal);
  }
  return (
    <div
      className="sectionStrip"
      onWheel={(e) => {
        if (
          e.deltaY &&
          e.currentTarget.scrollWidth > e.currentTarget.clientWidth
        )
          e.currentTarget.scrollLeft += e.deltaY;
      }}
    >
      <button onClick={() => clear()} aria-pressed={!f.category}>
        <Layers />
        {t("全部")}
      </button>
      {sections.map(([key, name, Icon]) => (
        <button
          key={key}
          aria-pressed={section === key}
          onClick={() => {
            change({ category: key, ...clearTags });
          }}
        >
          <Icon />
          {t(name)}
          <small>
            {cats.length || sizes.has(key)
              ? (sizes.get(key) || 0).toLocaleString()
              : "·"}
          </small>
        </button>
      ))}
    </div>
  );
}
export function ActiveConditions({
  filter: f,
  t,
  change,
  options,
  clear,
}: FacetProps) {
  const active = keys.filter(
    (k) =>
      f[k] && !(k === "category" && sections.some((x) => x[0] === f.category)),
  );
  const shortcuts = (k: (typeof keys)[number]) => {
    const v = String(f[k]);
    const opt = options.find((o) => o.kind === k && o.value === v);
    const caption =
      k === "days"
        ? v + " " + t("天内")
        : label(k, v, t, opt?.label || sections.find((x) => x[0] === v)?.[1]);
    return (
      <button
        key={k}
        className="activeFilter"
        onClick={() =>
          change(
            k === "category"
              ? { category: "", ...clearTags }
              : { [k]: k === "days" ? 0 : "" },
          )
        }
      >
        {caption}
        <X />
      </button>
    );
  };

  if (!active.length) return null;
  return (
    <div className="selection">
      {active.map(shortcuts)}
      <button aria-label={t("重置条件")} title={t("重置条件")} onClick={clear}>
        <X />
      </button>
    </div>
  );
}
export function Catalog({
  filter: f,
  change,
  t,
  options,
  clear,
  loading,
  error,
  retry,
  close,
  subcategories,
}: FacetProps & {
  loading: boolean;
  error: boolean;
  retry: () => void;
  close: () => void;
  subcategories?: boolean;
}) {
  const [extra, open] = useState(false);
  const group = (kind: string) => options.filter((x) => x.kind === kind);
  const cats = group("category");
  const section =
    sections.find((x) => x[0] === f.category)?.[0] ||
    cats.filter((x) => x.value === f.category).map(parentOf)[0] ||
    "";

  const optionsForCategory = section
    ? cats.filter((x) => parentOf(x) === section && x.value !== section)
    : cats.filter((x) => !sections.some((s) => s[0] === parentOf(x)));

  return (
    <section className="filterRail" aria-label={t("资源筛选")}>
      <div className="railHeader">
        <strong>{t("筛选条件")}</strong>
        <button onClick={clear}>{t("清除筛选")}</button>
        <button aria-label={t("收起筛选")} onClick={close}>
          <X />
        </button>
      </div>
      {error && (
        <button onClick={retry}>
          {t("加载筛选失败")} · {t("重试")}
        </button>
      )}
      <div className="railBusy" data-busy={loading} />
      <div className="facetPanel filters" aria-busy={loading} inert={loading}>
        {!subcategories && (
          <Chips
            title="分类"
            kind="category"
            options={optionsForCategory}
            selected={section === f.category ? "" : f.category}
            choose={(v) => change({ category: v || section, ...clearTags })}
            t={t}
          />
        )}
        {(["language", "genre", "region", "year", "fmt", "tag"] as const).map(
          (k, i) => {
            let opts = group(k);
            if (k === "year")
              opts = opts.sort((a, b) => b.value.localeCompare(a.value));
            return (
              <Chips
                key={k + section}
                kind={k}
                title={
                  opts[0]?.parent ||
                  ["资源语言", "题材", "地区", "年份", "格式", "标签"][i]
                }
                options={opts}
                selected={f[k] || ""}
                choose={(v) => change({ [k]: v })}
                t={t}
              />
            );
          },
        )}
        <div className="quickFilters">
          <select
            aria-label={t("平台")}
            value={f.provider}
            onChange={(e) => change({ provider: e.target.value })}
          >
            <option value="">{t("全部平台")}</option>
            {group("provider").map((x) => (
              <option key={x.value} value={x.value}>
                {label("provider", x.value, t)} · {x.count}
              </option>
            ))}
          </select>
          <select
            aria-label={t("链接状态")}
            value={f.check}
            onChange={(e) => change({ check: e.target.value })}
          >
            <option value="">{t("链接状态")}</option>
            {Object.keys(state).map((x) => (
              <option key={x} value={x}>
                {label("check", x, t)}
              </option>
            ))}
          </select>
          <select
            aria-label={t("时间")}
            value={f.days || 0}
            onChange={(e) => change({ days: Number(e.target.value) })}
          >
            {["不限时间", "24 小时内", "7 天内", "30 天内"].map((x, i) => (
              <option key={x} value={[0, 1, 7, 30][i]}>
                {t(x)}
              </option>
            ))}
          </select>
          <button aria-expanded={extra} onClick={() => open(!extra)}>
            {t("更多筛选")}
            <ChevronDown />
          </button>
        </div>
        {extra && (
          <>
            {(["provider", "check", "origin"] as const).map((k, i) => (
              <Chips
                key={k}
                title={["平台", "链接状态", "来源"][i]}
                kind={k}
                options={group(k)}
                selected={f[k] || ""}
                choose={(v) => change({ [k]: v })}
                t={t}
              />
            ))}
            <small>{t("多语言资源可同时属于多个语言筛选项。")}</small>
          </>
        )}
      </div>
    </section>
  );
}

export function relativeTime(
  value: string | undefined,
  now: number,
  t: Translate,
) {
  if (!value) return "";
  const d = new Date(value),
    seconds = (now - d.getTime()) / 1000;
  if (!Number.isFinite(seconds)) return "";
  if (seconds < 60) return t("刚刚");
  const format = new Intl.RelativeTimeFormat(
    document.documentElement.lang || "zh-CN",
    { numeric: "always", style: "short" },
  );
  if (seconds < 3600) return format.format(-Math.floor(seconds / 60), "minute");
  if (seconds < 86400)
    return format.format(-Math.floor(seconds / 3600), "hour");
  if (seconds < 604800)
    return format.format(-Math.floor(seconds / 86400), "day");
  return d.toLocaleDateString(document.documentElement.lang || "zh-CN");
}
export function Result({
  v,
  clock,
  iconEpoch,
  t,
  change,
  show,
  bytes,
  selected,
  category,
  tab,
  order,
}: {
  v: Item;
  clock: number;
  iconEpoch?: string;
  t: Translate;
  change: Change;
  show: () => void;
  bytes: (v: string) => string;
  selected: boolean;
  category?: Facet;
  tab: string;
  order?: string;
}) {
  const section = category ? parentOf(category) : v.detail;
  const Icon = sections.find((x) => x[0] === section)?.[2] || FileText;
  const dir = tab === "sites" || tab === "code";
  const kind = dir
    ? v.info
    : v.info.split(" · ")[0] || category?.label || v.detail;
  const dated =
    tab === "code" &&
    (order === "new" || order === "pushed" || order === "discovered");
  if (!dir) {
    // Older paired instances only supply mirror states, without the aggregate.
    const states = v.states || [];
    const status =
      v.check_state ||
      [
        "valid",
        "needs_code",
        "needs_login",
        "restricted",
        "unknown",
        ...(tab === "searches" && (v.origin || v.source_host)
          ? ["unchecked"]
          : []),
        ...(states.length === 1 ? ["invalid"] : []),
      ].find((key) => states.includes(key));
    const statusText = status ? label("check", status, t) : "";
    const proof = [
      v.source_host,
      tab === "searches" &&
        v.origin &&
        t(v.origin === "本轮复核" ? "本轮再次搜到" : v.origin),
      tab === "searches" &&
        v.observed_at &&
        relativeTime(v.observed_at, clock, t),
      tab === "searches" && v.current && t("DHT 元数据已验证"),
      v.cross_language && t("跨语言"),
    ]
      .filter(Boolean)
      .join(" · ");
    const langs = v.languages?.length
      ? v.languages
      : v.language
        ? [v.language]
        : [];
    const when = v.date || v.updated;
    const providers = v.providers || [];
    return (
      <article
        className={"result resourceCard" + (selected ? " selected" : "")}
        onClick={(e) => {
          if (!(e.target as Element).closest("button")) show();
        }}
      >
        <button className="rowMain" onClick={show} title={v.title}>
          <strong>
            <i>
              <Icon />
            </i>
            {!!v.editions?.length && (
              <em className="editionCount">
                {v.chapters
                  ? v.chapters + t("章")
                  : v.editions.length + t("版")}
              </em>
            )}{" "}
            {v.title}
          </strong>
          {v.description && !/^\s*(file|folder):/i.test(v.description) && (
            <span>{v.description}</span>
          )}
        </button>
        {proof && (
          <small className="proof" title={proof}>
            {proof}
          </small>
        )}
        <div className="driveLine">
          {providers.slice(0, 2).map((p) => (
            <button
              key={p}
              data-drive={p}
              title={label("provider", p, t)}
              onClick={() => change({ provider: p })}
            >
              {label("provider", p, t)}
            </button>
          ))}
          {providers.length > 2 && (
            <small
              title={providers.map((p) => label("provider", p, t)).join(" · ")}
            >
              +{providers.length - 2}
            </small>
          )}
          {status && (
            <small
              className={"checkState " + status}
              title={
                v.checked_at
                  ? statusText + " · " + new Date(v.checked_at).toLocaleString()
                  : statusText
              }
            >
              {status === "valid" && "✓ "}
              {statusText}
            </small>
          )}
          {langs.length ? (
            <button
              className="langChip"
              title={langs.map((x) => label("language", x, t)).join(" · ")}
              onClick={() => change({ language: langs[0] })}
            >
              {label("language", langs[0], t)}
              {langs.length > 1 ? " +" + (langs.length - 1) : ""}
            </button>
          ) : (
            <button
              className="langChip"
              onClick={() => change({ language: "und" })}
            >
              {t("未知")}
            </button>
          )}
        </div>
        <div className="cardBottom">
          <div className="tagGroup">
            {kind && (
              <button
                className="categoryTag"
                title={t(kind)}
                onClick={() => change({ category: v.detail, ...clearTags })}
              >
                {t(kind)}
              </button>
            )}
            {v.tags?.slice(0, 4).map((x) => (
              <button key={x} onClick={() => change({ tag: x })}>
                #{x.replace(/^#/, "")}
              </button>
            ))}
          </div>
          <time
            dateTime={when}
            title={when ? new Date(when).toLocaleString() : undefined}
          >
            {[bytes(v.size), relativeTime(when, clock, t)]
              .filter(Boolean)
              .join(" · ")}
          </time>
        </div>
      </article>
    );
  }
  return (
    <article className={"result" + (selected ? " selected" : "")}>
      <div className="meta">
        <Avatar
          name={tab === "sites" ? v.url : v.title}
          path={"/icon/" + (tab === "sites" ? "site" : "repo") + "/" + v.id}
          epoch={iconEpoch}
        />
        {kind && (
          <button
            onClick={() =>
              change({
                category: dir ? v.criteria.category : v.detail,
                ...clearTags,
              })
            }
          >
            {t(kind)}
          </button>
        )}
        {tab === "code" && v.state && (
          <button
            className="languageTag"
            onClick={() => change({ tag: v.state })}
          >
            {v.state}
          </button>
        )}
        {v.languages?.length ? (
          <small
            title={v.languages.map((x) => label("language", x, t)).join(" · ")}
          >
            {v.languages.map((x) => label("language", x, t)).join(" · ")}
          </small>
        ) : (
          v.language && <small>{label("language", v.language, t)}</small>
        )}
        <time className={dated ? "projectDate" : undefined} title={v.date}>
          {v.date
            ? new Date(v.date).toLocaleDateString(document.documentElement.lang)
            : dated
              ? "—"
              : ""}
        </time>
      </div>
      <button className="rowMain" onClick={show} title={v.title}>
        <strong>{v.title}</strong>
        {v.source_host && <small title={v.source_host}>{v.source_host}</small>}
        {v.description && !/^\s*(file|folder):/i.test(v.description) && (
          <span>{v.description}</span>
        )}
      </button>
      {tab === "sites" && !v.tags?.length && v.boundary && (
        <div className="tagGroup">
          <button
            title={v.boundary}
            onClick={() => change({ provider: v.boundary })}
          >
            {v.boundary}
          </button>
          {Number(v.detail) > 0 && (
            <button onClick={() => change({ check: "resources" })}>
              {t("仅资源站")}
            </button>
          )}
        </div>
      )}
      {!!v.tags?.length && (
        <div className="tagGroup">
          {v.tags.slice(0, 6).map((x) => (
            <button
              key={x}
              onClick={() => change(tab === "code" ? { topic: x } : { tag: x })}
            >
              #{x.replace(/^#/, "")}
            </button>
          ))}
        </div>
      )}
      <div className="driveLine">
        {tab === "code" ? (
          <small className="projectStats">
            <span data-active={!order}>★ {v.count.toLocaleString()}</span>
            <span data-active={order === "forks"}>
              {Number(v.revision).toLocaleString()} Forks
            </span>
            <span data-active={order === "growth"}>
              {t("7日净增")} {Number(v.detail) > 0 ? "+" : ""}
              {Number(v.detail).toLocaleString()}
            </span>
          </small>
        ) : (
          <small>
            {(Number(v.detail) > 0
              ? v.detail + " " + t("资源页") + " · "
              : "") + v.url}
          </small>
        )}
      </div>
    </article>
  );
}
