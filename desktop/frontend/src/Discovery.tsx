import { useQueries } from "@tanstack/react-query";
import {
  ArrowRight,
  Code2,
  Globe,
  Layers,
  PackageOpen,
  Radio,
} from "lucide-react";
import { api, type Activity, type Filter, type StoreApp } from "./bridge";
import { collectionLabel } from "./Collection";
import type { Translate } from "./i18n";

// Keep links, access codes and exact/hash lookups out of suggestions, history
// and device storage. The server independently validates every submission.
export function plainKeyword(value: string) {
  const q = value.normalize("NFKC").trim();
  return (
    q.length > 0 &&
    Array.from(q).length <= 60 &&
    !/[:/?&=\\@\u0000-\u001f]|www\.|提取[码碼]|访问码|解[压壓][码碼]|密[码碼]|password|passcode|access[_ -]?code|api[_ -]?key|bearer\s|secret|token|[a-f\d]{32,}/i.test(
      q,
    )
  );
}

export type Destination = "searches" | "software" | "sites" | "code";

export function useMatches(
  epoch: string,
  lang: string,
  keyword: string,
  store: boolean,
  initial: Filter,
) {
  // These three read-only requests go to the selected instance. Never start
  // another online search to populate counters or switch tabs.
  const [apps, sites, code] = useQueries({
    queries: (["apps", "sites", "code"] as const).map((section) => ({
      queryKey: ["matches", epoch, lang, section, keyword],
      queryFn: () =>
        api.List(epoch, section, "", {
          ...initial,
          provider: keyword,
          prefer: section === "apps" ? lang : lang.split("-")[0],
          per_page: section === "apps" ? 3 : 1,
        }),
      enabled: !!keyword && (section !== "apps" || store),
      staleTime: 60_000,
      retry: false,
    })),
  });
  return { apps: apps.data, sites: sites.data, code: code.data };
}

export function SearchTabs({
  t,
  current,
  select,
  counts,
  resources,
  softwareResources,
  softwareTotal,
}: {
  t: Translate;
  current: Destination;
  select: (key: Destination) => void;
  counts: ReturnType<typeof useMatches>;
  resources?: number;
  softwareTotal?: number;
  softwareResources: () => void;
}) {
  const tabs = [
    ["searches", "全部资源", Layers, resources],
    ["software", "开源软件", PackageOpen, counts.apps?.visible_total],
    ["sites", "网站", Globe, counts.sites?.visible_total],
    ["code", "代码", Code2, counts.code?.visible_total],
  ] as const;
  return (
    <div
      className="softwareTabs resultTabs"
      role="group"
      aria-label={t("搜索结果")}
    >
      {tabs.map(([key, name, Icon, n]) => (
        <button
          key={key}
          aria-pressed={key === current}
          onClick={() => select(key)}
        >
          <Icon />
          {t(name)}
          {n != null && <small>{n.toLocaleString()}</small>}
        </button>
      ))}
      {current === "software" && (
        <button onClick={softwareResources}>
          {t("软件资源")}
          {softwareTotal != null && (
            <small>{softwareTotal.toLocaleString()}</small>
          )}
          <ArrowRight />
        </button>
      )}
    </div>
  );
}

export function AppMatches({
  t,
  apps,
  select,
}: {
  t: Translate;
  apps: StoreApp[];
  select: (repo: string) => void;
}) {
  if (!apps.length) return null;
  return (
    <div className="appMatches" role="group" aria-label={t("开源软件")}>
      <PackageOpen />
      <strong>{t("开源软件")}</strong>
      {apps.map((app) => (
        <button key={app.repo} onClick={() => select(app.repo)}>
          <b>{app.name}</b>
          <small>{app.version}</small>
          <ArrowRight />
        </button>
      ))}
    </div>
  );
}

export function EmptyLibrary({
  t,
  local,
  activity,
  paused,
  status,
  action,
  canResume,
  canInspect,
  configure,
}: {
  t: Translate;
  local: boolean;
  activity?: Activity | null;
  paused: boolean;
  status: string;
  action: (where: string) => void;
  canResume: boolean;
  canInspect: boolean;
  configure?: () => void;
}) {
  const network = activity?.network_paused;
  const review = !!activity?.review;
  const disabled = activity?.enabled === 0;
  const detail = network
    ? t("后台联网已暂停")
    : paused
      ? t("自动采集已暂停")
      : review
        ? t("已有资源等待审核，发布后即可查看。")
        : disabled
          ? t("未启用采集来源")
          : canInspect
            ? collectionLabel(status, t)
            : "";
  return (
    <section className="libraryGuide">
      <div>
        <strong>{t(local ? "本地资源库为空" : "当前资源库为空")}</strong>
        {detail && <span>{detail}</span>}
      </div>
      <div>
        {canResume && network && (
          <button className="primary" onClick={() => action("network")}>
            {t("恢复后台联网")}
          </button>
        )}
        {canResume && !network && paused && !disabled && (
          <button className="primary" onClick={() => action("resume")}>
            <Radio />
            {t("开始采集")}
          </button>
        )}
        {review && (
          <button onClick={() => action("review")}>
            {t("待审核")} {activity?.review}
          </button>
        )}
        {canInspect && (disabled || (!paused && !network)) && (
          <button onClick={() => action("sources")}>
            {t(disabled ? "启用采集来源" : "查看来源")}
          </button>
        )}
        {configure && <button onClick={configure}>{t("配置联网搜索")}</button>}
      </div>
    </section>
  );
}
