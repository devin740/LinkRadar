import { Pager } from "./Pager";
import {
  ActiveConditions,
  SectionStrip,
  sections as categories,
  parentOf,
  Subcategories,
  Catalog,
  ViewTools,
  Result,
  pageSize,
  hasFilters,
} from "./Catalog";
import {
  OriginNav,
  DiscoveryDialog,
  SiteResult,
  siteTypes,
  seedTypes,
} from "./Origins";
import { IndexPanel } from "./IndexPanel";
import { saveLocalLanguage } from "./Welcome";
import {
  contentLanguages,
  PlanControls,
  SearchTargets,
  References,
  usePlan,
  scopes,
  type Plan,
} from "./SearchPlan";
import { LocalAccess } from "./LocalAccess";
import { Workbench } from "./Workbench";
import { TaskCenter } from "./TaskCenter";
import { useEffect, useRef, useState } from "react";
import { useQuery, useQueryClient } from "@tanstack/react-query";
import {
  Bookmark,
  PackageOpen,
  House,
  Activity as ActivityIcon,
  FileText,
  ChevronDown,
  Search,
  Layers,
  Globe,
  Code2,
  SquareCheck,
  Radio,
  Settings,
  RefreshCw,
  ChevronLeft,
  X,
  Copy,
  ExternalLink,
  Folder,
  Filter as FilterIcon,
  LoaderCircle,
} from "lucide-react";
import {
  api,
  type Command,
  type Filter,
  type Item,
  type Page,
  type Session,
} from "./bridge";
import { languages, type Translate } from "./i18n";
import {
  DirectoryFilters,
  ProjectTabs,
} from "./DirectoryFilters";
import { Dashboard, Metrics } from "./Dashboard";
import { Bookmarks, shortcut, useBookmarks } from "./Bookmarks";
import {
  AppMatches,
  EmptyLibrary,
  SearchTabs,
  plainKeyword,
  useMatches,
  type Destination,
} from "./Discovery";
import { appCount, Software } from "./Software";
import { useDesktopUpdates } from "./Updates";
import { Store } from "./Store";
import { ResourceView } from "./ResourceView";
import { Logo, Message, isMac, reason } from "./ui";
import { CollectionSummary, collectionLabel, FeedEditor } from "./Collection";
import { Controls, ResourceEditor } from "./Controls";
function bytes(value: string) {
  const n = Number(value);
  if (!Number.isFinite(n) || n <= 0) return "";
  const i = Math.min(4, Math.floor(Math.log2(n) / 10));
  return (
    (n / 1024 ** i).toLocaleString(undefined, { maximumFractionDigits: 1 }) +
    " " +
    ["B", "KB", "MB", "GB", "TB"][i]
  );
}
function date(value: string) {
  if (!value) return "";
  const d = new Date(value);
  return Number.isNaN(d.valueOf())
    ? value.slice(0, 16)
    : d.toLocaleString(document.documentElement.lang, {
        dateStyle: "medium",
        timeStyle: "short",
      });
}
const sections = [
  ["searches", "首页", House, "search:execute"],
  ["catalog", "资源库", Layers, "catalog:read"],
  ["software", "软件", PackageOpen, "catalog:read"],
  ["sites", "网站", Globe, "catalog:read"],
  ["code", "代码", Code2, "catalog:read"],
  ["jobs", "任务", SquareCheck, "operations:read"],
  ["sources", "来源", Radio, "operations:read"],
  ["status", "状态", ActivityIcon, "catalog:read"],
  ["settings", "设置", Settings, ""],
] as const;
const categoryNav = categories.map(
  ([key, title, Icon]) =>
    ["catalog", title, Icon, "catalog:read", key] as const,
);
const [homeNav, , , sitesNav, codeNav, ...management] = sections;
const navigation = [
  homeNav,
  ...categoryNav.slice(0, 3),
  codeNav,
  ...categoryNav.slice(3),
  sitesNav,
  ...management,
] as const;
type Section = (typeof sections)[number][0];
type Props = {
  initialCollection?: import("./SourceSetup").CollectionTarget;
  session: Session;
  t: Translate;
  leave: (msg?: string) => Promise<void>;
  lang: string;
  language: (s: string) => void;
  theme: string;
  appearance: (s: string) => void;
};
const initial: Filter = {
  page: 1,
  version: "",
  category: "",
  tag: "",
  provider: "",
  check: "",
  sort: "",
};
const status: Record<string, string> = {
  queued: "等待中",
  running: "正在搜索",
  completed: "已完成",
  partial: "部分来源未完成",
  cancelled: "已取消",
  failed: "搜索失败",
  timeout: "搜索超时",
};
const active = (v?: Page) => v?.status === "running" || v?.status === "queued";
function describe(value: string, t: Translate) {
  const labels: Record<string, string> = {
    interrupted: "已中断",
    search_ready: "可参与搜索",
    searx_unconfigured: "需配置 SearXNG",
    external_disabled: "待授权外部搜索",
    crawler_unavailable: "全网爬虫未就绪",
    unreachable: "无法连接",
    blocked: "受限",
    hidden: "已隐藏",
    issues: "来源异常",
    access_restricted: "来源限制访问",
    rate_limited: "请求过于频繁",
    login_required: "需要登录",
    network_error: "网络错误",
    source_error: "来源请求失败",
    no_links: "未找到可用链接",
    budget_exhausted: "已达请求上限",
    not_configured: "来源未配置",
    structure_changed: "来源结构变化",
    parse_error: "解析失败",
    no_updates: "暂无更新",
    no_links_in_details: "未发现可收录的链接",
    discover: "采集",
    ingest_staged: "资源入库",
    online_search: "联网搜索",
    check_links: "链接检查",
    saved_matches: "匹配提醒",
    retention: "数据清理",
    backup: "备份",
    reclassify: "重新分类",
    incremental: "增量采集",
    backfill: "回填",
    completed: "已完成",
    rss: "RSS",
    webcrawl: "资源采集",
    directory: "网站发现",
    netsearch: "关键词采集",
    github: "GitHub",
    search: "按需搜索",
    site: "网站",
    sitemap: "站点地图",
    background: "后台",
    interactive: "交互",
    maintenance: "维护",
    check: "检查",
    unchecked: "未检查",
    invalid: "无效",
    pending: "待审核",
    valid: "有效",
    enabled: "已启用",
    disabled: "已停用",
    dead: "重试耗尽",
    stalled: "失去响应",
    created: "新增",
    updated: "更新",
    unchanged: "未变化",
    rejected: "拒绝",
    info: "信息",
    warn: "警告",
    worker_start: "工作进程启动",
    worker_stop: "工作进程退出",
    lease_reaped: "回收过期租约",
    checker_anomaly: "链接检查异常",
    backup_failed: "备份失败",
    backup_done: "备份完成",
    source_cooldown: "来源进入冷却",
    source_updated: "修改来源配置",
    source_action: "来源操作",
    rules_changed: "规则已变更",
    sites_changed: "网站已变更",
    source_created: "添加来源",
    collect_settings: "修改采集设置",
    settings_changed: "修改系统设置",
    job_cancel: "取消任务",
    job_retry: "任务重试",
    staged_retry: "重新入库",
    skipped: "已跳过",
    done: "已完成",
    classify_model: "模型分类",
    sync: "同步",
    reconcile: "核对",
    topics: "主题",
    native_dht: "DHT",
    error: "异常",
    timeout: "超时",
    connection: "连接失败",
    unknown: "未知",
    restricted: "受限",
    needs_code: "需要提取码",
    needs_login: "需要登录",
    succeeded: "成功",
    queued: "等待中",
    running: "运行中",
    failed: "失败",
    partial: "部分成功",
    cancelled: "已取消",
    idle: "空闲",
    ok: "正常",
    cooldown: "冷却中",
    degraded: "部分异常",
    quark: "夸克网盘",
    baidu: "百度网盘",
    magnet: "磁力链接",
  };
  return value
    .split(/( · | \/ )/)
    .map((k) => (labels[k] ? t(labels[k]) : k))
    .join("");
}
function DeviceSettings(
  props: Omit<React.ComponentProps<typeof Workbench>, "initial" | "embedded">,
) {
  return props.instance.workbench ? (
    <Workbench {...props} initial="/device" embedded="settings" />
  ) : (
    <>{props.children}</>
  );
}
export function Workspace({
  initialCollection,
  session,
  t,
  leave,
  lang,
  language,
  theme,
  appearance,
}: Props) {
  const [tab, setTab] = useState<Section>("searches"),
    [text, input] = useState(""),
    [task, setTask] = useState(""),
    [term, submitted] = useState(""),
    [pending, wait] = useState(false);
  const [tool, tools] = useState(
    initialCollection === "crawler"
      ? "/admin/collect#seeds"
      : initialCollection
        ? "/admin/collect#engines"
        : "",
  );
  const [storeQuery, setStoreQuery] = useState("");
  const [storeRepo, setStoreRepo] = useState("");
  const [checking, setChecking] = useState("");
  const [checked, verified] = useState<{ title: string; rows: Item[] }>();
  const [editor, setEditor] = useState("");
  const [grid, layout] = useState(
    () => localStorage.getItem("catalog.view") !== "list",
  );
  const [discovery, configure] = useState("");
  const [feed, editFeed] = useState(false);
  const [review, setReview] = useState(false);
  const previousFocus = useRef<HTMLElement | null>(null);
  const [recent, remember] = useState<string[]>([]);
  const [plan, changePlan, selectPlan] = usePlan(
    session.instance_id,
    session.hybrid_default,
    session.local
      ? session.default_language
      : localStorage.getItem("language.default") || session.default_language,
    !!session.indexed_search,
    !session.independent_sources || !!session.online_search,
  );
  const [lastPlan, rememberPlan] = useState(plan);
  const locale = lang.split("-")[0];
  const [reports, toggleReports] = useState(false);
  const [item, select] = useState<Item>(),
    [filter, update] = useState(initial),
    [filters, expand] = useState(false);
  const [error, fail] = useState(""),
    [note, report] = useState(""),
    [savingLanguage, saving] = useState(false);
  const bookmarks = useBookmarks(session.instance_id, () =>
    fail(t("无法保存到本机")),
  );
  const field = useRef<HTMLInputElement>(null),
    seq = useRef(0),
    recovered = useRef(""),
    ime = useRef(false),
    last = useRef({ value: "", at: 0 });
  const updates = useDesktopUpdates(t, tab === "settings");
  const cache = useQueryClient(),
    epoch = session.generation,
    prefix = [session.instance_id, epoch];
  const caps = useQuery({
    queryKey: [...prefix, "session"],
    queryFn: () => api.GetCapabilities(epoch),
    initialData: session,
    refetchInterval: session.local ? 30000 : 10000,
  });
  const login = useQuery({
    queryKey: [...prefix, "login"],
    queryFn: () => api.LoginEnabled(),
    enabled: tab === "settings",
  });
  const instance = caps.data,
    can = (p: string) => !p || instance.permissions?.includes(p);
  const manageCollection = !!(instance.workbench && can("workspace:manage"));
  const openCollection = (section: string) => {
    fail("");
    tools("/admin/collect#" + section);
  };
  const onlineDisabled =
    !!instance.independent_sources && !instance.online_search;
  const activity = useQuery({
    queryKey: [...prefix, "activity"],
    queryFn: () => api.List(epoch, "activity", "", initial),
    enabled: !!can("operations:read"),
    refetchOnWindowFocus: true,
    refetchInterval: (q) =>
      q.state.error
        ? 30000
        : session.local
          ? q.state.data?.activity?.paused
            ? 7000
            : 3000
          : 10000,
  });
  const state = activity.error ? "unknown" : activity.data?.status || "loading";
  const networkPaused = activity.data?.activity?.network_paused ?? false;
  const paused = activity.data?.activity?.paused ?? instance.paused;
  const search = tab === "searches",
    home = search && !term && !pending,
    directory = tab === "sites" || tab === "code",
    resources = search || tab === "catalog";
  const diagnostics = useQuery({
    queryKey: ["local-access", epoch],
    queryFn: () => api.LocalAccess(epoch, "status", []),
    enabled: !!(
      instance.local &&
      instance.independent_sources &&
      (tab === "sources" || (home && activity.data?.activity?.failed))
    ),
    refetchInterval: 30000,
    retry: false,
  });
  const dnsBlocked = diagnostics.data?.items?.some(
    (d) => d.id === "dns" && d.current && !d.enabled,
  );
  function showLocalAccess(id?: string) {
    requestAnimationFrame(() => {
      const area = document.querySelector<HTMLDetailsElement>("#local-access");
      if (area) {
        area.open = true;
        (id ? document.getElementById(id) || area : area).scrollIntoView({
          block: "center",
        });
      }
    });
  }
  const section = sections.find((s) => s[0] === tab)!,
    allowed = can(section[3]);
  const RowIcon = section[2];
  const pendingList = tab === "catalog" && review && !!can("resources:manage");
  const id = search ? task : "";
  const seedList = tab === "sources" && seedTypes.includes(filter.category);
  const originList =
    seedList || (tab === "sources" && siteTypes.includes(filter.category));
  const catalog = (search && !!task) || (tab === "catalog" && !pendingList);
  const cards = catalog || directory;

  // A category is a view onto one result set. Never carry content across
  // instances, search intents, review boundaries, or different directories.
  const listScope = JSON.stringify([
    session.instance_id,
    epoch,
    tab,
    id,
    pendingList,
  ]);
  const list = useQuery<Page>({
    queryKey: [
      ...prefix,
      "list",
      listScope,
      filter,
      locale,
      search
        ? lastPlan.language
        : instance.local
          ? instance.default_language
          : plan.language,
    ],
    placeholderData: (old, query) =>
      cards && query?.queryKey[3] === listScope ? old : undefined,
    enabled:
      !!allowed &&
      tab !== "status" &&
      tab !== "settings" &&
      tab !== "software" &&
      tab !== "jobs" &&
      (!search || !!task),
    queryFn: async ({ queryKey }) => {
      const params = {
        ...filter,
        prefer:
          (search
            ? lastPlan.language
            : instance.local
              ? instance.default_language
              : plan.language) || locale,
      };
      // Look up this exact pair of query and filters. Placeholder rows from
      // another filter must never be reused for a progress-only response.
      const previous = cache.getQueryData<Page>(queryKey);
      if (
        instance.search_poll &&
        search &&
        task &&
        !filter.version &&
        previous &&
        active(previous) &&
        previous.result_version
      ) {
        const progress = await api.List(epoch, "searchProgress", task, params);
        if (
          active(progress) &&
          progress.result_version === previous.result_version &&
          progress.scope === previous.scope
        ) {
          return {
            ...previous,
            status: progress.status,
            completed: progress.completed,
            sources: progress.sources,
            options: progress.options,
            reason_code: progress.reason_code,
            latest_version: progress.latest_version,
          };
        }
      }
      return api.List(
        epoch,
        originList ? "origins" : pendingList ? "pending" : tab,
        id,
        params,
      );
    },
    refetchInterval: (q) => {
      const d = q.state.data;
      if (q.state.error) return false;
      if (item && resources) return false;
      if (search)
        return d?.scope === "offline" && !d.recovered
          ? 4000
          : active(d)
            ? d?.status === "queued"
              ? 700
              : 1250
            : false;
      if (seedList) return false;
      if (tab === "sources") return originList ? 12000 : 4000;
      if ((directory || tab === "catalog") && filter.page === 1 && !item)
        return d?.items?.length ? 12000 : 3000;
      return false;
    },
  });
  const page = list.data,
    items = page?.items || [];
  const overview = useQuery({
    queryKey: [...prefix, "overview", home, locale, instance.default_language],
    queryFn: () =>
      api.List(epoch, "overview", "", {
        ...initial,
        prefer: instance.default_language || locale,
        kind: home ? "" : "counts",
      }),
    placeholderData: (previous, q) =>
      q?.queryKey[0] === session.instance_id && q?.queryKey[1] === epoch
        ? previous
        : undefined,
    enabled: !!can("catalog:read"),
    refetchOnWindowFocus: true,
    refetchInterval: (q) =>
      q.state.error
        ? 12000
        : !home
          ? paused
            ? 30000
            : 12000
          : !q.state.data?.items?.[0]?.count
            ? 2500
            : paused
              ? 15000
              : 5000,
  });
  const total = overview.data?.items?.find((x) => x.id === "catalog")?.count;
  const emptyLibrary = total === 0 && !overview.error && !items.length;
  const keyword = (
    directory
      ? filter.provider
      : tab === "software"
        ? storeQuery
        : search
          ? term
          : ""
  ).trim();
  const discover =
    allowed &&
    can("catalog:read") &&
    can("search:execute") &&
    plainKeyword(keyword);
  const sharedKeyword = discover && keyword === term ? keyword : "";
  const matches = useMatches(
    epoch,
    lang,
    sharedKeyword,
    !!instance.app_store,
    initial,
  );
  const allFilter = { ...initial, per_page: pageSize() };
  const comparingApps = !!sharedKeyword && !!task && tab === "software";
  const softwareHits = useQuery({
    queryKey: [...prefix, "softwareHits", task, lastPlan.language, locale],
    queryFn: () =>
      api.List(epoch, "searches", task, {
        ...initial,
        category: "software",
        per_page: 1,
        prefer: lastPlan.language || locale,
      }),
    enabled: comparingApps,
    staleTime: 30_000,
  });
  const allResults = useQuery({
    queryKey: [
      ...prefix,
      "list",
      JSON.stringify([session.instance_id, epoch, "searches", task, false]),
      allFilter,
      locale,
      lastPlan.language,
    ],
    queryFn: () =>
      api.List(epoch, "searches", task, {
        ...allFilter,
        prefer: lastPlan.language || locale,
      }),
    enabled:
      comparingApps ||
      (!!sharedKeyword &&
        !!task &&
        !items.length &&
        !list.isPlaceholderData &&
        search &&
        !!page &&
        !active(page) &&
        hasFilters(filter)),
    staleTime: 30_000,
  });
  const resultCount = sharedKeyword
    ? search && !list.isPlaceholderData && !hasFilters(filter)
      ? page?.visible_total
      : allResults.data?.visible_total
    : undefined;

  const group = directory ? tab : "catalog";
  const scope = search ? page?.result_version || filter.version : "";

  const facetScope = JSON.stringify([
    session.instance_id,
    epoch,
    group,
    id,
    filter.origin,
    filter.kind,
    filter.engine,
  ]);
  const fetchFacets = (summary: boolean) =>
    api.List(
      epoch,
      search && task ? "searchFacets" : "facets",
      search && task ? task : group,
      {
        ...initial,
        version: scope,
        sections_only: summary,
        category: summary ? "" : filter.category,
        origin: filter.origin,
        kind: filter.kind,
        engine: filter.engine,
      },
    );
  // Section counts do not depend on the selected category. Keep the strip
  // mounted and fetch the more expensive per-section options on demand.
  const counts = useQuery({
    queryKey: [
      ...prefix,
      "sections",
      facetScope,
      scope,
      home
        ? overview.data?.items?.[0]?.count
          ? "populated"
          : "empty"
        : "results",
    ],
    queryFn: () => fetchFacets(true),
    enabled:
      (!!allowed && catalog && (!search || !!page)) ||
      (home && !!can("catalog:read")),
    staleTime: home ? 10000 : 0,
    refetchInterval: tab === "catalog" || home ? 30000 : false,
    placeholderData: (old, q) =>
      q?.queryKey[3] === facetScope ? old : undefined,
  });
  const facets = useQuery({
    queryKey: [...prefix, "facets", facetScope, scope, filter.category],
    queryFn: () => fetchFacets(false),
    enabled:
      !!allowed && cards && (directory || filters) && (!search || !!page),
    staleTime: 30000,
    refetchInterval: directory
      ? 60000
      : tab === "catalog" && filters
        ? 30000
        : false,
    placeholderData: (old, q) =>
      q?.queryKey[3] === facetScope ? old : undefined,
  });
  const navCounts = useQuery({
    queryKey: [...prefix, "navigation"],
    queryFn: () =>
      api.List(epoch, "facets", "catalog", { ...initial, sections_only: true }),
    enabled:
      !!can("catalog:read") &&
      !home &&
      (tab !== "catalog" || !!filter.origin || pendingList),
    staleTime: 30000,
  });
  const totals = new Map<string, number>();
  const sizes = (
    home || (tab === "catalog" && !filter.origin && !pendingList)
      ? counts.data
      : navCounts.data
  )?.options;
  for (const opt of sizes || [])
    if (opt.kind === "category") {
      const parent = parentOf(opt);
      totals.set(parent, (totals.get(parent) || 0) + opt.count);
    }
  for (const v of overview.data?.items || [])
    if (v.id === "code" || v.id === "sites") totals.set("nav-" + v.id, v.count);
  const directoryTotal =
    directory &&
    !filter.category &&
    !filter.tag &&
    !filter.topic &&
    !filter.provider &&
    !filter.check &&
    !filter.kind &&
    filter.sort !== "rising" &&
    filter.sort !== "growth" &&
    !list.isPlaceholderData &&
    page &&
    (filter.page === 1 || items.length > 0)
      ? page.visible_total
      : undefined;
  useEffect(() => {
    if (directoryTotal == null || list.dataUpdatedAt < overview.dataUpdatedAt)
      return;
    cache.setQueryData<Page>(
      [...prefix, "overview", home, locale, instance.default_language],
      (old) =>
        old && {
          ...old,
          items: (old.items || []).map((x) =>
            x.id === tab ? { ...x, count: directoryTotal } : x,
          ),
        },
    );
  }, [tab, directoryTotal, list.dataUpdatedAt]);
  if (directoryTotal != null && list.dataUpdatedAt >= overview.dataUpdatedAt)
    totals.set("nav-" + tab, directoryTotal);
  const storeCount = instance.app_store
    ? overview.data?.items?.find((x) => x.id === "apps")?.count
    : appCount;
  const softwareFilter = useRef<Filter | null>(null);
  function counter(key: string, category?: string) {
    const value = category
      ? (totals.get(category) ??
        (sizes ||
        (home || (tab === "catalog" && !filter.origin && !pendingList)
          ? counts
          : navCounts
        ).isSuccess
          ? 0
          : undefined))
      : totals.get("nav-" + key);
    return value == null ? "—" : value.toLocaleString(lang);
  }
  const currentCategory = counts.data?.options?.find(
    (x) => x.kind === "category" && x.value === filter.category,
  );
  const activeCategory =
    tab === "catalog" && !pendingList
      ? categories.find(
          ([id]) =>
            id === filter.category ||
            (currentCategory && id === parentOf(currentCategory)),
        )
      : undefined;
  const rootCategory = activeCategory?.[0] || "";
  if (
    rootCategory &&
    page &&
    !list.isPlaceholderData &&
    !hasFilters({ ...filter, category: "" })
  )
    totals.set(rootCategory, page.visible_total);
  const clearCatalog = () => {
    select(undefined);
    update({
      ...initial,
      category: rootCategory,
      sort: filter.sort,
      per_page: filter.per_page,
      version: search && !active(page) ? scope : "",
    });
  };
  // The full facets also include sibling counts. Prefer the latest
  // completed aggregate for this scope while live data is arriving.
  const sectionOptions =
    filters &&
    facets.data &&
    !facets.isPlaceholderData &&
    facets.dataUpdatedAt > counts.dataUpdatedAt
      ? facets.data.options
      : counts.data?.options;
  const catalogProps = {
    t,
    change,
    filter,
    clear: clearCatalog,
    options: sectionOptions || [],
  };
  const preferences = useQuery({
    queryKey: [...prefix, "controls", "preferences"],
    queryFn: () => api.List(epoch, "preferences", "", initial),
    enabled: !!can("preferences:manage") && (search || tab === "sources"),
    staleTime: 30_000,
  });
  const online = preferences.data?.items?.find(
    (x) => x.id === "online_search_enabled",
  );
  const coverage = useQuery({
    queryKey: [...prefix, "origins"],
    queryFn: () => api.List(epoch, "origins", "", initial),
    enabled:
      (tab === "sources" && !!allowed) ||
      (search && (!!task || !!online?.enabled) && !!can("operations:read")),
    staleTime: 12_000,
    refetchInterval: home ? 60_000 : 12_000,
  });
  const onlineUnavailable =
    onlineDisabled || online?.enabled === false || coverage.data?.inventory?.available === 0;
  const storage = useQuery({
    queryKey: [...prefix, "storage"],
    enabled: tab === "settings" && instance.local && !!can("backup:create"),
    queryFn: () => api.List(epoch, "storage", "", initial),
    refetchInterval: 8000,
  });
  async function rehearse(archive: Item) {
    if (
      !confirm(t("将此备份恢复到独立临时库并校验，完成后移除临时库。继续吗？"))
    )
      return;
    setChecking(archive.title);
    verified(undefined);
    try {
      const res = await api.Manage(epoch, "rehearse", {
        id: "",
        name: archive.title,
        request_id: crypto.randomUUID(),
        revision: "",
        through: "",
        q: "",
        enabled: false,
        filter: initial,
      });
      if (res.status === "verified" && res.items)
        verified({ title: archive.title, rows: res.items });
    } catch (e) {
      handle(e);
    } finally {
      setChecking("");
    }
  }
  const details = useQuery({
    queryKey: [
      ...prefix,
      "detail",
      tab,
      item?.id,
      task,
      page?.result_version,
      filter.kind,
      filter.engine,
    ],
    enabled: resources && !!item && !pendingList,
    queryFn: () =>
      api.GetResource(
        epoch,
        item!.id,
        search &&
          !(filter.kind === "mix" && !filter.engine && page?.scope === "hybrid")
          ? task
          : "",
        search ? page?.result_version || "" : "",
        search ? filter.engine || "" : "",
      ),
  });
  const invalidate = () => cache.invalidateQueries({ queryKey: prefix });
  function handle(e: unknown) {
    const msg = reason(e);
    if (/\b40[13]\b/.test(msg)) void leave(msg);
    else fail(msg);
  }
  useEffect(() => {
    const e = caps.error || list.error || details.error;
    if (e) handle(e);
  }, [caps.error, list.error, details.error]);
  useEffect(() => {
    if (!note) return;
    const timer = setTimeout(() => report(""), 2600);
    return () => clearTimeout(timer);
  }, [note]);
  useEffect(() => {
    if (item && tab === "sources" && page)
      select(items.find((x) => x.id === item.id));
  }, [page]);
  function closeItem() {
    select(undefined);
    const target = previousFocus.current;
    requestAnimationFrame(() => {
      if (target?.isConnected) target.focus({ preventScroll: true });
    });
  }
  function navigate(s: Section, category = "") {
    setReview(false);
    setEditor("");
    toggleReports(false);

    focusJob("");
    setTab(s);
    select(undefined);
    if (s === "software") {
      setStoreQuery("");
      setStoreRepo("");
    }

    update(
      ["searches", "catalog", "code", "sites"].includes(s)
        ? {
            ...initial,
            category,
            sort: s === "catalog" ? "language" : "",
            per_page: pageSize(),
          }
        : { ...initial, category },
    );
    expand(false);
    fail("");
    if (s === "searches") requestAnimationFrame(() => field.current?.focus());
  }
  function switchResults(destination: Destination, category = "", repo = "") {
    if (destination === "searches") {
      if (keyword === term && task) {
        navigate("searches", category);
        input(term);
      } else {
        void submit(
          keyword,
          category ? { ...allFilter, category } : undefined,
          false,
          "library",
        );
      }
    } else {
      navigate(destination);
      if (destination === "software") {
        setStoreQuery(keyword);
        setStoreRepo(repo);
      } else {
        update({ ...allFilter, provider: keyword });
      }
    }
  }
  function viewCollection(where: string) {
    if (where === "network") {
      void run("network", undefined, { enabled: true });
      return;
    }
    if (where === "resume") {
      void run("collection", undefined, { enabled: true });
      return;
    }
    if (where === "review") {
      navigate("catalog");
      setReview(true);
      return;
    }
    navigate("sources");
    if (where === "issues") update({ ...initial, check: "issues" });
  }
  async function submit(
    value: string,
    criteria?: Filter,
    reveal = true,
    scope?: Plan["scope"],
  ) {
    const q = value.trim();
    if (!q || ime.current) return;
    const intent = scope
      ? { ...plan, scope, category: "", provider: "" }
      : (plan.scope === "online" && onlineUnavailable) || (plan.scope === "hybrid" && onlineDisabled)
        ? { ...plan, scope: "library" as const, category: "", provider: "" }
        : plan;
    const now = Date.now();
    const fingerprint = JSON.stringify([q, intent, criteria]);
    if (
      last.current.value === fingerprint &&
      (pending || (now - last.current.at < 400 && (!page || active(page))))
    )
      return;
    last.current = { value: fingerprint, at: now };
    const n = ++seq.current;
    setTask("");
    input(q);
    submitted(q);
    if (intent !== plan) selectPlan(intent);
    rememberPlan(intent);
    wait(true);
    navigate("searches");
    if (criteria) {
      update({ ...initial, ...criteria, version: "", page: 1 });
      expand(reveal);
    }
    try {
      const result = await api.SubmitSearch(
        epoch,
        crypto.randomUUID(),
        q,
        intent.scope,
        {
          ...initial,
          prefer: locale,
          language: intent.language,
          category:
            intent.scope === "online" || intent.scope === "hybrid"
              ? intent.category
              : "",
          provider:
            intent.scope === "online" || intent.scope === "hybrid"
              ? intent.provider
              : "",
        },
      );
      if (n === seq.current) {
        setTask(result.search_id);
        if (result.scope !== "exact" && plainKeyword(q))
          remember((prev) => [q, ...prev.filter((x) => x !== q)].slice(0, 6));
      }
    } catch (e) {
      if (n === seq.current) {
        last.current = { value: "", at: 0 };
        handle(e);
      }
    } finally {
      if (n === seq.current) wait(false);
    }
  }
  useEffect(() => {
    function resume() {
      if (
        search &&
        task &&
        page?.scope === "offline" &&
        page.recovered &&
        plan === lastPlan &&
        !document.hidden &&
        document.hasFocus() &&
        term === text &&
        recovered.current !== task
      ) {
        recovered.current = task;
        void submit(term);
      }
    }
    resume();
    window.addEventListener("focus", resume);
    return () => window.removeEventListener("focus", resume);
  }, [search, task, page?.recovered, text, plan, lastPlan]);
  useEffect(() => {
    function keys(e: KeyboardEvent) {
      if (
        e.isComposing ||
        ime.current ||
        document.querySelector("dialog[open]") ||
        !!editor ||
        discovery ||
        feed ||
        e.target instanceof HTMLSelectElement
      )
        return;
      const slash =
        e.key === "/" &&
        !e.ctrlKey &&
        !e.metaKey &&
        !e.altKey &&
        !(
          e.target instanceof Element &&
          e.target.closest("input, textarea, [contenteditable]")
        );
      if (e.ctrlKey || e.metaKey || slash) {
        switch (e.key.toLowerCase()) {
          case "/":
          case "k":
            {
              if (!can("search:execute")) return;
              const inline = document.querySelector<HTMLInputElement>(
                "main:not([inert]) .quickSearch input, main.storeView:not([inert]) .storeFilters input",
              );
              if (inline) {
                inline.focus();
                inline.select();
              } else if (search && !viewing) {
                field.current?.focus();
                field.current?.select();
              } else navigate("searches");
            }
            break;
          case ",":
            navigate("settings");
            break;

          default:
            return;
        }
        e.preventDefault();
      } else if (e.key === "Escape") {
        if (item) closeItem();
        else if (filters) expand(false);
        else field.current?.focus();
      } else if (e.key === "ArrowDown" || e.key === "ArrowUp") {
        if (resources && item) return;
        const rows = Array.from(
          document.querySelectorAll<HTMLButtonElement>(".rowMain, .taskEntry"),
        );
        if (rows.length) {
          e.preventDefault();
          let i = rows.indexOf(document.activeElement as HTMLButtonElement);
          rows[
            Math.max(
              0,
              Math.min(rows.length - 1, i + (e.key === "ArrowDown" ? 1 : -1)),
            )
          ].focus();
        }
      }
    }
    window.addEventListener("keydown", keys);
    return () => window.removeEventListener("keydown", keys);
  });
  async function run(action: string, v?: Item, opts: Partial<Command> = {}) {
    fail("");
    const command: Command = {
      id: v?.id || "",
      request_id: crypto.randomUUID(),
      revision: v?.revision || instance.revision,
      name: "",
      q: term,
      through: v?.boundary || "",
      enabled: !v?.enabled,
      filter,
      ...opts,
    };
    try {
      const response = await api.Manage(epoch, action, command);
      if (
        [
          "metadata",
          "publish",
          "incremental",
          "backfill",
          "reset",
          "source",
        ].includes(action)
      )
        select(undefined);
      report(
        t(
          response.status === "running"
            ? "任务正在运行"
            : response.status === "review"
              ? "已处理，请检查待审核列表"
              : response.status === "unchanged"
                ? "链接已存在"
                : [
                      "backup",
                      "check",
                      "retry",
                      "incremental",
                      "backfill",
                      "reclassify",
                    ].includes(action)
                  ? "任务已加入队列"
                  : "操作已完成",
        ),
      );
      if (
        action === "import" &&
        !["review", "unchanged"].includes(response.status)
      )
        navigate("catalog", command.filter.category);
      await invalidate();
      return true;
    } catch (e) {
      handle(e);
      return false;
    }
  }
  function copy(value: string) {
    api
      .Copy(value)
      .then(() => report(t("复制成功")))
      .catch(handle);
  }
  function open(value: string) {
    if (window.confirm(t("打开链接") + "?\n" + value))
      api.OpenLink(value).catch(handle);
  }
  function change(delta: Partial<Filter>) {
    if (home) {
      navigate("catalog");
      update({ ...initial, per_page: pageSize(), ...delta });
      return;
    }
    if (rootCategory && delta.category === "")
      delta = { ...delta, category: rootCategory };
    select(undefined);
    update({
      ...filter,
      page: 1,
      version: search && !active(page) ? scope : "",
      ...delta,
    });
  }
  function next(n: number) {
    change({
      page: n,
      version: search && n > 1 ? page?.result_version || "" : "",
    });
  }
  function show(v: Item) {
    previousFocus.current = document.activeElement as HTMLElement;
    if (!resources && cards && window.innerWidth < 1080) expand(false);
    if (resources && !pendingList) bookmarks.remember(v.id);
    select(v);
  }
  function browseOrigin(v: Item) {
    navigate("catalog");
    update({ ...initial, origin: v.origin || v.id, per_page: pageSize() });
  }
  const ops = tab === "sources";
  const live = activity.error ? undefined : activity.data?.activity;
  const loading = (search && pending) || (list.isLoading && !!allowed);
  const waiting = loading || active(page) || list.isPlaceholderData;
  const filtered = hasFilters(filter);
  const explainEmpty =
    !waiting &&
    !error &&
    !pendingList &&
    emptyLibrary &&
    (search || tab === "catalog");
  const hint = error
    ? ""
    : loading
      ? "等待首批结果"
      : search && !task
        ? "搜索失败"
        : active(page)
          ? "等待首批结果"
          : search && (page?.status === "failed" || page?.status === "timeout")
            ? "联网搜索未完成，请检查来源状态或重试"
            : hasFilters(filter)
              ? "筛选后没有结果"
              : search && page?.status === "completed"
                ? "没有找到匹配的资源"
                : "暂无记录";
  const directoryPage =
    directory && item && instance.workbench
      ? tab === "sites"
        ? "/sites/" + item.id
        : "/code/" + item.title.split("/").map(encodeURIComponent).join("/")
      : "";
  const viewing = (resources && !!item) || !!directoryPage;
  const embeddedProps = {
    epoch,
    instance,
    t,
    locale: lang,
    close: closeItem,
    changed: () => void invalidate(),
    goNative: navigate,
  };

  const [jobFocus, focusJob] = useState("");
  const dashboard = useQuery({
    queryKey: [...prefix, "operations", "status"],
    queryFn: () =>
      api.List(epoch, "jobs", "", {
        ...initial,
        category: "metrics",
        per_page: 24,
      }),
    enabled:
      (home || (tab === "status" && !instance.workbench)) && !!can("operations:read"),
    staleTime: 10000,
    refetchInterval: (q) =>
      !q.state.data?.options?.some((x) => x.kind === "provider") &&
      !!overview.data?.items?.[0]?.count
        ? 12000
        : 30000,
    retry: 1,
  });
  const [clock, tick] = useState(Date.now);
  useEffect(() => {
    const timer = setInterval(() => tick(Date.now()), 30000);
    return () => clearInterval(timer);
  }, []);
  const quickSearch = can("search:execute") ? (
    <form
      className="quickSearch"
      role="search"
      onSubmit={(e) => {
        e.preventDefault();
        const q = String(new FormData(e.currentTarget).get("q") || "").trim();
        if (q)
          void submit(
            q,
            undefined,
            false,
            plan.scope === "hybrid" ? "hybrid" : "library",
          );
      }}
    >
      <Search />
      <input
        type="search"
        name="q"
        aria-label={t("搜索资源…")}
        placeholder={t("搜索资源…")}
        defaultValue={keyword}
        onKeyDown={(e) => {
          if (
            e.key === "Enter" &&
            (e.nativeEvent.isComposing || e.keyCode === 229)
          )
            e.preventDefault();
        }}
      />
      <button type="submit">{t("搜索")}</button>
    </form>
  ) : null;
  const engines = page?.options?.filter((o) => o.kind === "engine") || [];
  const requests = engines.reduce((n, o) => n + (o.requests || 0), 0);
  const networkScope =
    search && !!task && page && ["hybrid", "online"].includes(page.scope);
  const searchBox = (
    <>
      <form
        className="search"
        onSubmit={(e) => {
          e.preventDefault();
          void submit(text);
        }}
      >
        <div>
          <Search />
          <input
            autoFocus
            ref={field}
            aria-label={t("输入关键词")}
            value={text}
            onCompositionStart={() => (ime.current = true)}
            onCompositionEnd={() => (ime.current = false)}
            onKeyDown={(e) => {
              if (
                e.key === "Enter" &&
                (e.nativeEvent.isComposing || e.keyCode === 229)
              )
                e.preventDefault();
            }}
            onChange={(e) => input(e.target.value)}
            placeholder={t(home ? "输入片名、软件名、课程名…" : "输入关键词")}
          />
          <kbd>{isMac ? "⌘ K" : "Ctrl K"}</kbd>
        </div>
        <PlanControls
          indexed={!!instance.indexed_search}
          onlineUnavailable={onlineUnavailable}
          onlineDisabled={onlineDisabled}
          configureEngines={manageCollection ? () => openCollection("engines") : undefined}
          plan={plan}
          change={changePlan}
          t={t}
        />
        <button className="primary">{t("搜索")}</button>
      </form>
      <SearchTargets plan={plan} change={changePlan} t={t} />
    </>
  );
  const configureSearch =
    can("sources:manage") && can("operations:read")
      ? () => navigate("sources", "search")
      : undefined;
  const libraryGuide = emptyLibrary && (
    <EmptyLibrary
      t={t}
      local={instance.local}
      activity={live}
      paused={paused}
      status={state}
      action={viewCollection}
      canResume={!!can("collection:manage")}
      canInspect={!!can("operations:read")}
      configure={configureSearch}
    />
  );
  const softwareResources = () => switchResults("searches", "software");
  const savable =
    search &&
    task &&
    page &&
    !active(page) &&
    !list.isPlaceholderData &&
    !["dht", "exact"].includes(page.scope)
      ? shortcut(term, filter)
      : undefined;
  const showRelated = !!discover && (search || directory || tab === "software");
  const visit = (dest: Section, category?: string) => {
    navigate(dest, dest === "jobs" ? "" : category);
    if (dest === "jobs") focusJob(category || "");
  };

  const monitoring = (
    <Metrics
              {...{ t, lang, live, clock, bytes, describe, state, visit }}
              overview={overview.data}
              metrics={dashboard.data}
              action={viewCollection}
              resume={!!can("collection:manage")}
              sensors={activity.data?.options || []}
              statsError={!!dashboard.error}
              retry={() => void dashboard.refetch()}
              canMonitor={!!can("operations:read")}
              canBrowse={!!can("catalog:read")}
            />
  );
  return (
    <div className="app">
      {updates.prompt}
      {bookmarks.visible && (
        <Bookmarks
          {...{ t, epoch, bookmarks, recent }}
          categories={sizes || []}
          clearRecent={() => remember([])}
          show={(v) => {
            if (!home) navigate("catalog");
            bookmarks.remember(v.id);
            select(v);
          }}
          search={({ query, criteria }) =>
            void submit(query, { ...allFilter, ...criteria }, false, "library")
          }
        />
      )}
      {tool && (
        <Workbench
          initial={tool}
          epoch={epoch}
          locale={lang}
          t={t}
          instance={instance}
          close={() => tools("")}
          changed={() => void invalidate()}
          goNative={(dest, category) => {
            tools("");
            navigate(dest, category);
            if (dest === "settings") showLocalAccess();
          }}
        />
      )}
      {discovery && (
        <DiscoveryDialog
          independent={!!instance.independent_sources}
          id={discovery}
          epoch={epoch}
          t={t}
          initial={initial}
          run={run}
          error={error}
          close={() => {
            configure("");
            fail("");
          }}
        />
      )}
      {feed && (
        <FeedEditor
          t={t}
          local={instance.local}
          error={error}
          close={() => {
            editFeed(false);
            fail("");
          }}
          save={async (name, q, enabled) => {
            const ok = await run("rss", undefined, { name, q, enabled });
            if (ok) {
              select(undefined);
              update({ ...initial, tag: name });
            }
            return ok;
          }}
        />
      )}
      {editor && (
        <ResourceEditor
          {...{
            id: editor,
            instance,
            t,
            run,
            initial,
            error,
            close: () => setEditor(""),
          }}
        />
      )}
      <nav>
        <Logo />
        {navigation.map(([key, label, Icon, permission, category]) => (
          <div
            className={
              key === "jobs" ? "divide" : key === "settings" ? "bottom" : ""
            }
            key={category ? "group-" + category : key}
          >
            {can(permission) && (
              <button
                title={t(label)}
                aria-label={t(label)}
                data-group={category}
                aria-current={
                  (key === tab &&
                    (key !== "searches" || home) &&
                    (!category || category === rootCategory)) ||
                  (tab === "software" && category === "software")
                    ? "page"
                    : undefined
                }
                onClick={() => {
                  if (key === "searches") {
                    seq.current++;
                    wait(false);
                    setTask("");
                    input("");
                    submitted("");
                    last.current = { value: "", at: 0 };
                  }
                  navigate(key, category);
                }}
              >
                <Icon />
                <span>{t(label)}</span>
                {!showRelated &&
                  (category || ["sites", "code"].includes(key)) &&
                  Number(totals.get(category || "nav-" + key)) > 0 && (
                    <small aria-hidden="true">{counter(key, category)}</small>
                  )}
                {key === "jobs" && !!live?.active && (
                  <b className="taskBadge">{live.active}</b>
                )}
              </button>
            )}
            {key === "searches" && !!term && can("search:execute") && (
              <button
                aria-label={t("搜索结果")}
                title={plainKeyword(term) ? term : t("搜索结果")}
                aria-current={search ? "page" : undefined}
                onClick={() => {
                  if (!search) navigate("searches");
                  input(term);
                  field.current?.focus();
                }}
              >
                <Search />
                <span>{t("搜索结果")}</span>
              </button>
            )}
            {key === "searches" && tab === "catalog" && !rootCategory && (
              <button aria-current="page" onClick={() => navigate("catalog")}>
                <Layers />
                <span>{t(pendingList ? "待审核" : "资源库")}</span>
              </button>
            )}
          </div>
        ))}
      </nav>
      <main
        inert={viewing}
        className={
          (tab === "settings" || tab === "status") && instance.workbench
            ? "embeddedView"
            : home || tab === "status"
              ? "dashboardView"
              : tab === "software"
                ? "storeView"
                : cards
                  ? "browsing libraryView"
                  : tab === "sources"
                    ? "browsing"
                    : tab === "jobs"
                      ? "taskView"
                      : ""
        }
      >
        {!(tab === "status" && instance.workbench) && (
          <header>
            <h1>
              {t(search && !home ? "搜索" : activeCategory?.[1] || section[1])}
            </h1>{" "}
            {(tab === "catalog" || directory) && quickSearch}
            <div className="actions headerTools">
              {search && can("catalog:read") && (
                <button
                  onClick={() => bookmarks.open(true)}
                  aria-label={t("收藏与历史")}
                  title={t("收藏与历史")}
                >
                  <Bookmark />
                  {home && t("收藏与历史")}
                </button>
              )}
              {instance.workbench &&
                can("workspace:manage") &&
                tab === "catalog" && (
                  <button onClick={() => tools("/admin/resources")}>
                    {t("批量管理")}
                  </button>
                )}
              {instance.workbench &&
                can("workspace:manage") &&
                tab === "sites" && (
                  <button onClick={() => tools("/admin/sites")}>
                    {t("网站管理")}
                  </button>
                )}
              {instance.workbench &&
                can("workspace:manage") &&
                tab === "sources" && (
                  <button onClick={() => tools("/admin/collect")}>
                    {t("采集配置")}
                  </button>
                )}
              {can("operations:read") && !ops && (
                <button
                  className="live"
                  data-state={state}
                  title={t("运行状态")}
                  onClick={() =>
                    navigate(can("catalog:read") ? "status" : "sources")
                  }
                >
                  <Radio />
                  {collectionLabel(state, t)}
                </button>
              )}
              {search && term && !pending && (
                <button
                  onClick={() => {
                    last.current = { value: "", at: 0 };
                    setTask("");
                    input("");
                    submitted("");
                    navigate("searches");
                  }}
                >
                  {t("新搜索")}
                </button>
              )}
              <button
                title={t("刷新")}
                aria-label={t("刷新")}
                onClick={() => {
                  fail("");
                  void invalidate();
                }}
              >
                <RefreshCw className={list.isFetching ? "spin" : ""} />
              </button>
            </div>
          </header>
        )}
        {tab === "code" && <ProjectTabs {...{ t, filter, change }} />}
        {!showRelated &&
          (tab === "software" || rootCategory === "software") && (
            <div className="softwareTabs" role="group" aria-label={t("软件")}>
              <button
                aria-pressed={tab === "catalog"}
                onClick={() => {
                  if (tab === "catalog") return;
                  navigate("catalog", "software");
                  if (softwareFilter.current) update(softwareFilter.current);
                }}
              >
                {t("软件资源")}
                <small aria-hidden="true">
                  {counter("catalog", "software")}
                </small>
              </button>
              <button
                aria-pressed={tab === "software"}
                onClick={() => {
                  if (tab === "software") return;
                  softwareFilter.current = filter;
                  navigate("software");
                }}
              >
                {t("开源软件")}
                <small aria-hidden="true">
                  {storeCount?.toLocaleString(lang) ?? "—"}
                </small>
              </button>
            </div>
          )}
        <Message error={error} dismiss={() => fail("")} t={t} />
        {instance.local && (home || tab === "sources") && dnsBlocked && (
          <div role="status" className="dnsNotice">
            <span>{t("检测到虚拟 DNS 地址，部分来源无法访问。")}</span>
            <button
              onClick={() => {
                navigate("settings");
                showLocalAccess("dns-option");
              }}
            >
              {t("网络兼容性")} ↗
            </button>
          </div>
        )}
        {note && (
          <div role="status" className="toast">
            {note}
          </div>
        )}
        {search && !home && searchBox}
        {showRelated && (
          <SearchTabs
            t={t}
            current={
              directory ? tab : tab === "software" ? "software" : "searches"
            }
            select={(key) => switchResults(key)}
            counts={matches}
            resources={resultCount}
            softwareResources={softwareResources}
            softwareTotal={
              comparingApps ? softwareHits.data?.visible_total : undefined
            }
          />
        )}
        {search &&
          showRelated &&
          filter.page === 1 &&
          !filtered &&
          !!matches.apps?.apps?.length && (
            <AppMatches
              t={t}
              apps={
                items.length
                  ? matches.apps.apps.filter(
                      (app) => app.name.toLowerCase() === keyword.toLowerCase(),
                    )
                  : matches.apps.apps
              }
              select={(repo) => switchResults("software", "", repo)}
            />
          )}
        {!allowed ? (
          <p>{t("未授权")}</p>
        ) : home ? (
          <Dashboard
            {...{ t, lang, recent, searchBox, visit }}
            hot={instance.hot || []}
            overview={overview.data}
            empty={libraryGuide}
            monitoring={!emptyLibrary || live?.active || overview.data?.items?.some(x => x.id === "code" && x.count) ? monitoring : null}
            {...{ change, clock, bytes }}
            canBrowse={!!can("catalog:read")}
            options={counts.data?.options || []}
            show={show}
            search={(q) => void submit(q)}
            clear={() => remember([])}
          />
        ) : tab === "software" ? (
          instance.app_store ? (
            <Store
              {...{ t, epoch, open, copy, initial, lang, quickSearch }}
              keyword={storeQuery}
              input={setStoreQuery}
              initialRepo={storeRepo}
              searchResources={softwareResources}
            />
          ) : (
            <Software
              {...{ t, open, quickSearch }}
              keyword={storeQuery}
              input={setStoreQuery}
            />
          )
        ) : tab === "jobs" ? (
          <TaskCenter
            focusJob={jobFocus}
            inspect={
              instance.workbench && can("workspace:manage") ? tools : undefined
            }
            {...{
              instance,
              initial,
              t,
              live,
              describe,
              date,
              bytes,
              run,
              handle,
              browse: browseOrigin,
              resource: (v: Item) => {
                navigate("catalog");
                select(v);
              },
            }}
            source={(name) => {
              navigate("sources");
              update({ ...initial, tag: name });
            }}
          />
        ) : tab === "status" ? (
          instance.workbench ? (
            <Workbench
              key="status"
              {...embeddedProps}
              embedded="status"
              initial="/status"
            />
          ) : (
            monitoring
          )
        ) : tab === "settings" ? (
          <DeviceSettings {...embeddedProps}>
            <section className="settings">
              {updates.about}

              <div className="languageChoices">
                <label>
                  {t("界面语言")}
                  <select
                    value={lang}
                    onChange={(e) => language(e.target.value)}
                  >
                    {Object.entries(languages).map(([k, v]) => (
                      <option key={k} value={k}>
                        {v}
                      </option>
                    ))}
                  </select>
                </label>
                <label>
                  {t("资源语言偏好")}
                  <select
                    aria-label={t("资源语言偏好")}
                    value={
                      instance.local
                        ? instance.default_language || ""
                        : plan.language
                    }
                    disabled={savingLanguage}
                    onChange={async (e) => {
                      const value = e.currentTarget.value;
                      saving(true);
                      try {
                        if (instance.local) {
                          await saveLocalLanguage(instance, lang, value);
                          await caps.refetch();
                        }
                        changePlan({ language: value });
                        report(t("已保存"));
                      } catch (e) {
                        handle(e);
                      } finally {
                        saving(false);
                      }
                    }}
                  >
                    <option value="">{t("自动识别")}</option>
                    {Object.entries(contentLanguages).map(([k, name]) => (
                      <option key={k} value={k}>
                        {name}
                      </option>
                    ))}
                  </select>
                </label>
                <label>
                  {t("外观")}
                  <select
                    value={theme}
                    onChange={(e) => appearance(e.target.value)}
                  >
                    <option value="dark">{t("深色")}</option>
                    <option value="light">{t("浅色")}</option>
                  </select>
                </label>
              </div>
              <label>
                <input
                  type="checkbox"
                  checked={login.data ?? false}
                  disabled={login.data === undefined}
                  onChange={(e) =>
                    api
                      .SetLogin(e.target.checked)
                      .then(() => login.refetch())
                      .catch(handle)
                  }
                />
                {t("登录系统时启动")}
                {login.isError ? " · " + t("不可用") : ""}
              </label>
              <small>
                {t(
                  isMac
                    ? "关闭窗口或从程序坞退出后，采集仍在后台运行。点击菜单栏图标可重新打开或完全退出。"
                    : "关闭窗口后继续采集。要停止运行，请在托盘菜单中选择“完全退出”。",
                )}
              </small>
              <Controls {...{ instance, t, run, fail, initial }} />
              {instance.local && instance.workbench && (
                <LocalAccess key={epoch} epoch={epoch} t={t} />
              )}
              <div>
                {can("collection:manage") && (
                  <button
                    onClick={() =>
                      void run("collection", undefined, {
                        enabled: paused,
                      })
                    }
                  >
                    {t(paused ? "恢复采集" : "暂停采集")}
                  </button>
                )}
                {instance.local && can("collection:manage") && (
                  <button
                    title={t(
                      "暂停后台采集、链接检查和网络探测，保留主动搜索。",
                    )}
                    onClick={() =>
                      void run("network", undefined, { enabled: networkPaused })
                    }
                  >
                    {t(networkPaused ? "恢复后台联网" : "暂停后台联网")}
                  </button>
                )}
                {can("backup:create") && (
                  <button
                    onClick={() => {
                      if (
                        confirm(t("备份包含私有数据，确认在当前实例创建备份？"))
                      )
                        void run("backup");
                    }}
                  >
                    {t("创建备份")}
                  </button>
                )}
                {instance.local && (
                  <button
                    onClick={() =>
                      api
                        .ExportBackup(epoch)
                        .then(() => report(t("操作已完成")))
                        .catch(handle)
                    }
                  >
                    {t("导出最近的手动备份")}
                  </button>
                )}
              </div>
              {instance.local && (
                <section className="storage">
                  <h3>{t("本机存储与备份")}</h3>
                  {storage.error && (
                    <button onClick={() => void storage.refetch()}>
                      {reason(storage.error)} · {t("重试")}
                    </button>
                  )}
                  {storage.data?.items?.map((v) =>
                    v.id === "disk" ? (
                      <p key="disk">
                        {v.title} · {t("可用空间")} {bytes(v.size)}
                      </p>
                    ) : (
                      <details key={v.title}>
                        <summary>
                          {v.title} · {bytes(v.size)}
                        </summary>
                        {v.detail && <code>SHA-256 {v.detail}</code>}
                        {v.enabled && (
                          <button
                            disabled={!!checking}
                            onClick={() => void rehearse(v)}
                          >
                            {checking === v.title
                              ? t("正在校验备份…")
                              : t("恢复演练")}
                          </button>
                        )}
                        {checked?.title === v.title && (
                          <p role="status">
                            {t("恢复校验通过")} ·{" "}
                            {checked.rows
                              .map((row) => row.id + " " + row.count)
                              .join(" · ")}
                          </p>
                        )}
                      </details>
                    ),
                  )}
                  {storage.data?.items?.length === 1 && (
                    <small>{t("暂无备份")}</small>
                  )}
                </section>
              )}
              <div>
                <button
                  onClick={() => {
                    if (
                      !instance.local ||
                      confirm(t("切换将停止本机服务，是否继续？"))
                    )
                      void leave();
                  }}
                >
                  {t("切换实例")}
                </button>
                {!/Win/.test(navigator.platform) && (
                  <button onClick={() => void api.Quit()}>
                    {t("完全退出")}
                  </button>
                )}
              </div>
            </section>
          </DeviceSettings>
        ) : (
          <>
            {ops && activity.data && !activity.error && (
              <CollectionSummary
                data={activity.data}
                t={t}
                date={date}
                action={viewCollection}
                resume={!!can("collection:manage")}
              />
            )}
            {tab === "sources" && (
              <OriginNav
                progress={manageCollection ? () => tools("/admin/sources#seed-sites") : undefined}
                collect={
                  instance.independent_sources && manageCollection
                    ? openCollection
                    : undefined
                }
                independent={!!instance.independent_sources}
                online={!!instance.online_search}
                stats={coverage.data?.inventory}
                error={!!coverage.error}
                retry={() => void coverage.refetch()}
                category={filter.category}
                select={(key) => {
                  select(undefined);
                  update({
                    ...initial,
                    category: key,
                    per_page: filter.per_page,
                  });
                }}
                t={t}
                configure={(id) => {
                  fail("");
                  configure(id);
                }}
                manage={!!can("sources:manage")}
              />
            )}
            {ops && (
              <div className="bar filters opsFilters">
                {filter.category === "search" &&
                  online &&
                  can("preferences:manage") && (
                    <button
                      aria-pressed={online.enabled}
                      onClick={() => {
                        if (
                          !instance.local &&
                          !confirm(t("会更改服务器上所有用户的设置，继续吗？"))
                        )
                          return;
                        void run("preference", undefined, {
                          enabled: !online.enabled,
                          name: "online_search_enabled",
                          q: "",
                        });
                      }}
                    >
                      {t(online.enabled ? "关闭联网搜索" : "启用联网搜索")}
                    </button>
                  )}
                <input
                  type="search"
                  placeholder={t("筛选名称")}
                  aria-label={t("筛选名称")}
                  value={filter.tag}
                  onChange={(e) => change({ tag: e.target.value })}
                />
                {!seedList && (
                  <select
                    aria-label={t("状态")}
                    value={filter.check}
                    onChange={(e) => change({ check: e.target.value })}
                  >
                    <option value="">{t("全部")}</option>
                    {(originList
                      ? ["ok", "pending", "unreachable", "blocked", "hidden"]
                      : [
                          "issues",
                          "running",
                          "queued",
                          "enabled",
                          "disabled",
                          "cooldown",
                          "degraded",
                          "error",
                          "idle",
                          "ok",
                        ]
                    ).map((v) => (
                      <option key={v} value={v}>
                        {originList && v === "pending"
                          ? t("待访问")
                          : describe(v, t)}
                      </option>
                    ))}
                  </select>
                )}
                {tab === "sources" && (
                  <select
                    aria-label={t("每页")}
                    value={filter.per_page || 24}
                    onChange={(e) =>
                      change({ per_page: Number(e.target.value) })
                    }
                  >
                    {[
                      12, 20, 24, 30, 32, 48, 50, 60, 80, 100, 120, 144, 180,
                      200,
                    ].map((x) => (
                      <option key={x} value={x}>
                        {t("每页")} {x}
                      </option>
                    ))}
                  </select>
                )}
                {page && (
                  <small>
                    {page.visible_total.toLocaleString(lang)} {t("条结果")}
                  </small>
                )}
                {(filter.check || filter.tag) && (
                  <button onClick={() => change({ check: "", tag: "" })}>
                    {t("清除筛选")}
                  </button>
                )}
                {tab === "sources" &&
                  filter.category !== "search" &&
                  can("sources:manage") && (
                    <button
                      onClick={() => {
                        fail("");
                        editFeed(true);
                      }}
                    >
                      ＋ {t("添加 RSS 来源")}
                    </button>
                  )}
                {can("collection:manage") &&
                  !networkPaused &&
                  filter.category !== "search" && (
                    <button
                      onClick={() =>
                        void run("collection", undefined, {
                          enabled: paused,
                        })
                      }
                    >
                      {t(paused ? "恢复采集" : "暂停采集")}
                    </button>
                  )}
              </div>
            )}
            {catalog &&
              (rootCategory ? (
                <Subcategories {...catalogProps} section={rootCategory} />
              ) : (
                search && (
                  <SectionStrip
                    {...catalogProps}
                    visibleTotal={
                      list.isPlaceholderData ? undefined : page?.visible_total
                    }
                  />
                )
              ))}
            {directory && (
              <DirectoryFilters
                key={tab}
                code={tab === "code"}
                t={t}
                filter={filter}
                change={change}
                clear={clearCatalog}
                options={facets.data?.options || []}
                expanded={filters}
                retry={facets.error ? () => void facets.refetch() : undefined}
              />
            )}
            {((task && search) ||
              (tab === "catalog" && !pendingList) ||
              directory) && (
              <div className="bar browseTools">
                {search && page && (
                  <>
                    {!(explainEmpty && page.scope.startsWith("local_")) && (
                      <strong>
                        {t(
                          page.scope.startsWith("local_")
                            ? page.scope === "local_limited"
                              ? "联网受限 · 已收录资源"
                              : page.scope === "local_empty"
                                ? "无可用引擎 · 已收录资源"
                                : "联网关闭 · 已收录资源"
                            : page.scope === "offline"
                              ? "离线 · 已收录资源"
                              : page.scope === "library" || page.scope === "dht"
                                ? scopes[page.scope]
                                : page.scope === "exact"
                                  ? "精确匹配"
                                  : status[page.status] || page.status,
                        )}
                      </strong>
                    )}
                    {(lastPlan.scope === "hybrid" ||
                      (lastPlan.scope === "online" && instance.search_mix)) &&
                      (page.scope === "online" || page.scope === "hybrid") && (
                        <button
                          aria-pressed={page.scope === "online"}
                          disabled={!!filter.engine}
                          onClick={() =>
                            change({
                              kind:
                                page.scope === "online"
                                  ? lastPlan.scope === "online"
                                    ? "mix"
                                    : ""
                                  : lastPlan.scope === "online"
                                    ? ""
                                    : "round",
                              version: "",
                            })
                          }
                        >
                          {t(
                            page.scope === "online" ? "合并收录库" : "仅看本轮",
                          )}
                        </button>
                      )}
                    {instance.indexed_search &&
                      task &&
                      !filter.engine &&
                      page.scope !== "exact" &&
                      page.scope !== "dht" && (
                        <IndexPanel
                          key={task}
                          epoch={epoch}
                          id={task}
                          prefer={lastPlan.language || locale}
                          t={t}
                          open={open}
                        />
                      )}
                    {!!page.references?.length && (
                      <References items={page.references} t={t} open={open} />
                    )}
                    {!!page.sources && (
                      <button
                        aria-expanded={reports}
                        onClick={() => toggleReports(!reports)}
                      >
                        {page.completed}/{page.sources} {t("来源已完成")}{" "}
                        <ChevronDown />
                      </button>
                    )}
                    {active(page) ? (
                      <button
                        onClick={() =>
                          api
                            .CancelSearch(epoch, task)
                            .then(invalidate)
                            .catch(handle)
                        }
                      >
                        {t("停止")}
                      </button>
                    ) : (
                      <button
                        onClick={() => void submit(term, filter, filters)}
                      >
                        {t("重新搜索")}
                      </button>
                    )}
                  </>
                )}
                {savable && (
                  <button
                    aria-pressed={bookmarks.includes(savable)}
                    title={t(
                      "仅保存在本机。保存的搜索只查询收录库，不会发送通知。",
                    )}
                    onClick={() => bookmarks.toggleShortcut(savable)}
                  >
                    <Bookmark />
                    {t(bookmarks.includes(savable) ? "取消保存" : "保存搜索")}
                  </button>
                )}
                <button
                  aria-expanded={filters}
                  onClick={() => expand(!filters)}
                >
                  <FilterIcon />
                  {t("筛选")}
                </button>
                {page && !list.isPlaceholderData && (
                  <span aria-live="polite">
                    {page.visible_total} {t("条结果")}
                  </span>
                )}
                {catalog && <ActiveConditions {...catalogProps} />}
                {cards && (
                  <ViewTools
                    filter={filter}
                    change={change}
                    grid={grid}
                    layout={layout}
                    t={t}
                    search={search}
                    lang={lang}
                    resource={catalog}
                  />
                )}
              </div>
            )}
            {networkScope && page && (
              <div className="networkProgress" role="status">
                <Radio />
                <strong>
                  {t(
                    active(page)
                      ? "正在联网搜索"
                      : requests
                        ? "联网搜索"
                        : "本轮未发出请求",
                  )}
                </strong>
                <span>
                  {active(page) && !requests ? "…" : requests} {t("请求")} ·{" "}
                  {engines.reduce((n, o) => n + (o.count || 0), 0)} {t("命中")}
                </span>
                {page.scope === "hybrid" && <span>{t("包含收录库结果")}</span>}
                {engines.some((x) => x.value === "failed") && (
                  <button onClick={() => toggleReports(true)}>
                    {t("来源异常")}{" "}
                    {engines.filter((x) => x.value === "failed").length}
                  </button>
                )}
                {coverage.data?.inventory &&
                  !coverage.data.inventory.external_search && (
                    <span>{t("外部搜索未授权")}</span>
                  )}
                {manageCollection && (
                  <button
                    className="expandSearch"
                    disabled={active(page) || pending}
                    onClick={() => {
                      fail("");
                      openCollection("engines");
                    }}
                  >
                    {t("联网搜索设置")}
                  </button>
                )}
                {can("sources:manage") && (
                  <button onClick={() => configure("netsearch")}>
                    {t("采集主题")}
                  </button>
                )}
                {can("operations:read") && (
                  <button onClick={() => navigate("sources", "search")}>
                    {t("即时搜索")}
                  </button>
                )}
              </div>
            )}
            {reports && search && page && (
              <div className="bar report">
                {page.options?.map((x) => (
                  <button
                    key={x.label}
                    data-engine={x.label}
                    aria-pressed={filter.engine === x.label}
                    onClick={() =>
                      change({
                        engine: filter.engine === x.label ? "" : x.label,
                      })
                    }
                  >
                    {x.label === "origin"
                      ? t("原站搜索")
                      : x.label === "publishers"
                        ? t("发行目录")
                        : x.label}{" "}
                    · {describe(x.reason || x.value, t)} · {x.count} {t("命中")}{" "}
                    · {x.requests ?? 0} {t("请求")} · {x.stored ?? 0}{" "}
                    {t("写入")}
                  </button>
                ))}
                {page.reason_code &&
                  page.reason_code !== "origin_no_routes" && (
                    <small>{describe(page.reason_code, t)}</small>
                  )}
              </div>
            )}
            {list.error && (
              <button
                onClick={() => {
                  fail("");
                  void list.refetch();
                }}
              >
                {t("重试")}
              </button>
            )}
            <div className="body">
              {catalog && filters && (
                <Catalog
                  {...catalogProps}
                  subcategories={!!rootCategory}
                  options={facets.data?.options || []}
                  loading={facets.isPlaceholderData || facets.isLoading}
                  error={!!facets.error}
                  retry={() => void facets.refetch()}
                  close={() => expand(false)}
                />
              )}
              {catalog && counts.isError && (
                <button
                  className="countRetry"
                  onClick={() => void counts.refetch()}
                >
                  {t("加载筛选失败")} · {t("重试")}
                </button>
              )}
              {!items.length ? (
                <section className="empty">
                  {!explainEmpty &&
                    (waiting ? <LoaderCircle className="spin" /> : <Folder />)}
                  {!explainEmpty && hint && <h2>{t(hint)}</h2>}
                  {explainEmpty && libraryGuide}
                  {!waiting &&
                    !pendingList &&
                    filtered &&
                    (catalog || directory) && (
                      <button
                        onClick={() => {
                          if (
                            directory &&
                            filter.provider &&
                            hasFilters({ ...filter, provider: "" })
                          ) {
                            update({ ...allFilter, provider: filter.provider });
                          } else if (
                            tab === "catalog" &&
                            !hasFilters({ ...filter, category: "" })
                          ) {
                            navigate("catalog");
                          } else {
                            clearCatalog();
                          }
                        }}
                      >
                        {t(search && resultCount ? "查看全部结果" : "清除筛选")}
                        {search && resultCount
                          ? " · " + resultCount.toLocaleString(lang)
                          : ""}
                      </button>
                    )}
                  {search && !waiting && !filtered && (
                    <div className="emptyActions">
                      {(!task ||
                        lastPlan.scope === "online" ||
                        page?.scope === "dht") && (
                        <button
                          onClick={() =>
                            void submit(term, undefined, false, "library")
                          }
                        >
                          {t("搜索收录库")}
                        </button>
                      )}
                      {!explainEmpty &&
                        configureSearch &&
                        (error ||
                          onlineUnavailable ||
                          page?.scope.startsWith("local_")) && (
                          <button onClick={configureSearch}>
                            {t("配置联网搜索")}
                          </button>
                        )}
                      {task && !emptyLibrary && !error && (
                        <button
                          onClick={() => {
                            field.current?.focus();
                            field.current?.select();
                          }}
                        >
                          {t("修改关键词")}
                        </button>
                      )}
                    </div>
                  )}
                  {search &&
                    !loading &&
                    page?.reason_code === "origin_no_routes" && (
                      <p>
                        {t(
                          "索引中没有匹配的原站页面，本轮未发出请求。请先采集网站，或搜索收录库。",
                        )}
                      </p>
                    )}
                  {networkScope &&
                    page &&
                    !active(page) &&
                    !hasFilters(filter) &&
                    instance.indexed_search && (
                      <IndexPanel
                        key={task}
                        preview
                        epoch={epoch}
                        id={task}
                        prefer={lastPlan.language || locale}
                        t={t}
                        open={open}
                      />
                    )}
                  {search && !loading && page?.scope === "dht" && (
                    <p>
                      {t("仅检索当前实例已收录的 DHT 资源，不会启动节点。")}
                    </p>
                  )}
                  {!waiting &&
                    !explainEmpty &&
                    (tab === "catalog" || directory) &&
                    !pendingList &&
                    hint === "暂无记录" &&
                    activity.data &&
                    !activity.error && (
                      <CollectionSummary
                        data={activity.data}
                        t={t}
                        date={date}
                        action={viewCollection}
                        home
                        resume={!!can("collection:manage")}
                        empty={tab === "catalog"}
                      />
                    )}
                </section>
              ) : (
                <section
                  className={
                    "rows" +
                    (cards ? " results " + (grid ? "grid" : "compact") : "")
                  }
                  data-size={cards ? filter.per_page || 24 : undefined}
                  key={
                    tab +
                    "-" +
                    (list.isPlaceholderData ? page?.page : filter.page) +
                    "-" +
                    filter.per_page
                  }
                  aria-busy={list.isPlaceholderData}
                  inert={
                    list.isPlaceholderData ||
                    (!!item && !resources && !directoryPage)
                  }
                >
                  {items.map((v) =>
                    cards ? (
                      <Result
                        key={v.id}
                        v={v}
                        selected={item?.id === v.id}
                        clock={clock}
                        iconEpoch={instance.site_icons ? epoch : undefined}
                        t={t}
                        change={change}
                        show={() => show(v)}
                        bytes={bytes}
                        tab={tab}
                        order={filter.sort}
                        category={sectionOptions?.find(
                          (x) => x.kind === "category" && x.value === v.detail,
                        )}
                      />
                    ) : originList ? (
                      <SiteResult
                        key={v.id}
                        v={v}
                        t={t}
                        selected={item?.id === v.id}
                        seed={seedList}
                        iconEpoch={instance.site_icons ? epoch : undefined}
                        show={() => show(v)}
                        browse={() => browseOrigin(v)}
                      />
                    ) : (
                      <article
                        key={v.id}
                        className={item?.id === v.id ? "selected" : ""}
                      >
                        <span className="rowGlyph">
                          {resources ? <FileText /> : <RowIcon />}
                        </span>
                        <button className="rowMain" onClick={() => show(v)}>
                          <strong>{v.title}</strong>
                          <small>
                            {[
                              describe(v.info, t),
                              v.run?.job && ["ok", "idle"].includes(v.state)
                                ? ""
                                : describe(v.state, t),
                              v.run?.job ? describe(v.run.job, t) : "",
                              v.run?.outcome && v.info !== "search"
                                ? t("新增") + " " + v.run.created
                                : "",
                              tab === "sources"
                                ? describe(v.boundary || v.run?.reason || "", t)
                                : "",

                              bytes(v.size),
                              tab === "sources"
                                ? t(v.enabled ? "来源已启用" : "已停用")
                                : "",
                              v.date?.slice(0, 10),
                            ]
                              .filter(Boolean)
                              .join(" · ")}
                          </small>
                        </button>
                        {tab === "sources" &&
                          can("sources:manage") &&
                          !["native_dht", "bitmagnet"].includes(v.info) && (
                            <button onClick={() => void run("source", v)}>
                              {t(v.enabled ? "停用" : "启用")}
                            </button>
                          )}
                      </article>
                    ),
                  )}
                  {page && (cards || page.pages > 1) && (
                    <Pager
                      {...{
                        t,
                        next,
                        showSize: cards,
                        page: page.page,
                        pages: page.pages,
                        size: filter.per_page || 24,
                        resize: (per_page) => change({ per_page }),
                      }}
                    />
                  )}
                </section>
              )}
              {item && !resources && !directoryPage && (
                <aside className="sourcePage">
                  <button
                    className="close"
                    aria-label={t("返回")}
                    onClick={closeItem}
                  >
                    <ChevronLeft />
                    {t("返回")}
                  </button>
                  <h3>{item.title}</h3>
                  {instance.workbench && (
                    <div className="bar">
                      {tab === "code" && (
                        <button
                          onClick={() =>
                            tools(
                              "/code/" +
                                item.title
                                  .split("/")
                                  .map(encodeURIComponent)
                                  .join("/"),
                            )
                          }
                        >
                          {t("项目详情")}
                        </button>
                      )}
                      {tab === "sites" && (
                        <button onClick={() => tools("/sites/" + item.id)}>
                          {t("网站详情")}
                        </button>
                      )}
                      {can("workspace:manage") &&
                        tab === "sources" &&
                        !originList && (
                          <button
                            onClick={() =>
                              tools(
                                "/admin/sources/" + encodeURIComponent(item.id),
                              )
                            }
                          >
                            {t("高级配置")}
                          </button>
                        )}
                    </div>
                  )}
                  <small>
                    {describe(item.info, t)} {describe(item.state, t)}
                  </small>
                  {item.description && (
                    <p>
                      {tab === "sources"
                        ? t("冷却至") + " " + date(item.description)
                        : item.description}
                    </p>
                  )}
                  {item.tags?.length ? (
                    <div className="itemTags">
                      {item.tags.map((tag) =>
                        catalog || directory ? (
                          <button
                            key={tag}
                            onClick={() =>
                              change(tab === "code" ? { topic: tag } : { tag })
                            }
                          >
                            {tag}
                          </button>
                        ) : (
                          <span key={tag}>{tag}</span>
                        ),
                      )}
                    </div>
                  ) : null}
                  {tab === "sites" && Number(item.detail) > 0 && (
                    <button onClick={() => browseOrigin(item)}>
                      {t("查看资源")} · {item.detail} {t("资源页")}
                    </button>
                  )}
                  {tab === "sources" &&
                    ((originList && !!item.origin) ||
                      (!originList && item.info !== "search")) && (
                      <button onClick={() => browseOrigin(item)}>
                        {t("查看资源")}
                      </button>
                    )}
                  {tab === "sources" && !originList && (
                    <p>
                      {t("连续失败")} · {item.count}{" "}
                      {describe(item.boundary || item.run?.reason || "", t)}
                    </p>
                  )}
                  {tab === "sources" && item.run && item.info !== "search" && (
                    <div className="runDetails">
                      {item.run.job && (
                        <strong>
                          {describe(item.run.mode, t)} ·{" "}
                          {describe(item.run.job, t)}
                        </strong>
                      )}
                      {item.run.started && (
                        <small>
                          {t("最近启动")} · {date(item.run.started)}
                        </small>
                      )}
                      {!!item.run.next && !paused && !networkPaused && (
                        <small>
                          {t("下次增量采集")} · {date(item.run.next)}
                        </small>
                      )}
                      {item.run.outcome && (
                        <>
                          <h4>
                            {t("上次结果")} · {describe(item.run.outcome, t)}
                          </h4>
                          <dl>
                            {(
                              [
                                ["候选", item.run.candidates],
                                ["新增", item.run.created],
                                ["更新", item.run.updated],
                                ["已过滤", item.run.rejected],
                                ["入库失败", item.run.failed],
                              ] as const
                            ).map(([label, n]) => (
                              <div key={label}>
                                <dt>{t(label)}</dt>
                                <dd>{n}</dd>
                              </div>
                            ))}
                          </dl>
                        </>
                      )}
                    </div>
                  )}

                  {tab === "code" && (
                    <p>
                      ★ {item.count} · {item.revision} forks · {item.boundary} ·{" "}
                      {t("周增")} {item.detail}
                    </p>
                  )}
                  <small>
                    {item.date &&
                      (tab === "sources"
                        ? t(originList ? "最近抓取" : "上次成功") + " · "
                        : resources
                          ? t("收录时间") + " · "
                          : "")}
                    {date(item.date)} {!originList && bytes(item.size)}
                  </small>
                  {tab === "sources" &&
                    !originList &&
                    can("sources:manage") &&
                    !["native_dht", "bitmagnet"].includes(item.info) && (
                      <div className="actions manage">
                        {item.enabled &&
                          !networkPaused &&
                          item.info !== "search" &&
                          ["incremental", "backfill"]
                            .filter(
                              (mode) =>
                                mode !== "backfill" || item.run?.backfill,
                            )
                            .map((mode) => (
                              <button
                                key={mode}
                                onClick={() => {
                                  if (confirm(t("这将立即访问来源，继续吗？")))
                                    void run(mode, item);
                                }}
                              >
                                {t(mode === "backfill" ? "回填" : "立即采集")}
                              </button>
                            ))}
                        {item.description && (
                          <button onClick={() => void run("reset", item)}>
                            {t("清除冷却")}
                          </button>
                        )}
                      </div>
                    )}
                  {item.url && (
                    <div className="actions">
                      <button onClick={() => copy(item.url)}>
                        <Copy />
                        {t("复制")}
                      </button>
                      <button onClick={() => open(item.url)}>
                        <ExternalLink />
                        {t("打开链接")}
                      </button>
                    </div>
                  )}
                </aside>
              )}
            </div>
          </>
        )}
      </main>
      {directoryPage && (
        <main className="embeddedView">
          <Workbench
            key={directoryPage}
            {...embeddedProps}
            embedded="detail"
            quickSearch={quickSearch}
            initial={directoryPage}
          />
        </main>
      )}
      {viewing && item && resources && (
        <ResourceView
          favorite={bookmarks.ids.includes(item.id)}
          toggleFavorite={
            !pendingList && details.data?.resource
              ? () => bookmarks.toggleId(item.id)
              : undefined
          }
          edition={(id, title) =>
            select({
              ...item,
              id,
              title,
              description: "",
              tags: [],
              providers: [],
              size: "",
              date: "",
              info: "",
              languages: [],
            })
          }
          quickSearch={quickSearch}
          {...{
            item,
            t,
            date,
            bytes,
            copy,
            open,
            close: closeItem,
            describe,
            search: search && !!task,
            pendingList,
            details: details.data,
            loading: details.isLoading,
            failed: !!details.error,
            retry: () => void details.refetch(),
            note,
            error,
            change,
            backLabel: home ? "首页" : search ? "搜索结果" : "资源库",
          }}
          edit={can("resources:manage") ? () => setEditor(item.id) : undefined}
          publish={
            pendingList
              ? () => {
                  if (confirm(t("确认发布") + " " + item.title + "?"))
                    void run("publish", item);
                }
              : undefined
          }
          check={can("jobs:manage") ? (l) => void run("check", l) : undefined}
          manage={
            instance.workbench && can("workspace:manage")
              ? () => tools("/admin/resources/" + item.id)
              : undefined
          }
          full={
            instance.workbench && !pendingList && !search
              ? () => tools("/r/" + item.id)
              : undefined
          }
        />
      )}
    </div>
  );
}
