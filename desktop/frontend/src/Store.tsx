import { useEffect, useRef, useState, type ReactNode } from "react";
import { useQuery } from "@tanstack/react-query";
import {
  ArrowLeft,
  Copy,
  Download,
  ExternalLink,
  LoaderCircle,
  Search,
  Star,
  X,
  Globe,
} from "lucide-react";
import { api, clientHardware, type Filter, type StoreApp } from "./bridge";
import { matchesHost, packageLabel, packagesFor } from "./installers";
import type { Translate } from "./i18n";
import { Pager, pageSize } from "./Pager";
import { Software } from "./Software";

type Props = {
  t: Translate;
  lang: string;
  epoch: string;
  initial: Filter;
  open: (url: string) => void;
  copy: (s: string) => void;
  quickSearch?: ReactNode;
  keyword: string;
  input: (value: string) => void;
  initialRepo?: string;
  searchResources: () => void;
};
const marks = import.meta.glob("../../../web/static/apps/*.svg", {
  eager: true,
  import: "default",
  query: "?url",
}) as Record<string, string>;
const systems = ["Windows", "macOS", "Linux", "Android"];
const metaSize = (s: string) =>
  Number(s) >= 1048576
    ? (Number(s) / 1048576).toFixed(1) + " MB"
    : Math.ceil(Number(s) / 1024) + " KB";

function Mark({ app }: { app: StoreApp }) {
  const src = marks["../../../web/static/apps/" + app.icon + ".svg"];
  const hue = Array.from(app.repo).reduce(
    (n, c) => (n * 31 + c.charCodeAt(0)) % 360,
    0,
  );
  return src ? (
    <img src={src} alt="" className="releaseMark" />
  ) : (
    <span
      className="releaseMark"
      aria-hidden
      style={{ background: "hsl(" + hue + " 42% 34%)" }}
    >
      {Array.from(app.name)[0]?.toUpperCase()}
    </span>
  );
}
function Topics({
  app,
  choose,
}: {
  app: StoreApp;
  choose: (topic: string) => void;
}) {
  return (
    <div className="releaseTopics">
      {app.tags?.map((tag) => (
        <button key={tag} title={tag} onClick={() => choose(tag)}>
          #{tag}
        </button>
      ))}
    </div>
  );
}

function Release({
  app,
  platform,
  t,
  open,
  view,
  choose,
}: {
  app: StoreApp;
  platform: string;
  t: Translate;
  open: Props["open"];
  view: (repo: string, os: string) => void;
  choose: (topic: string) => void;
}) {
  const [choice, select] = useState("");
  const host = clientHardware();
  const options = app.packages || [];
  const platforms = [...new Set(options.map((p) => p.os))];
  const selected = choice || platform || host.os;
  const os = platforms.includes(selected) ? selected : platforms[0];
  const asset = packagesFor(options, os, host)[0];
  const detail = () => view(app.repo, os || host.os);
  const recommended = asset && matchesHost(asset, host);
  return (
    <article className="release">
      <div className="releaseHeading">
        <Mark app={app} />
        <div>
          <button onClick={detail} className="releaseName" title={app.name}>
            {app.name}
          </button>
          <small title={app.version}>
            {t(app.label)} · {app.version}
          </small>
        </div>
        <span title={app.stars.toLocaleString()}>
          <Star />
          {app.stars >= 1000 ? (app.stars / 1000).toFixed(1) + "k" : app.stars}
        </span>
      </div>
      <p title={app.description}>
        {app.alt && (
          <strong>
            {t("可替代")} {app.alt} ·{" "}
          </strong>
        )}
        {app.description}
      </p>
      <Topics app={app} choose={choose} />
      <div className="releaseOptions" role="group" aria-label={t("选择平台")}>
        {platforms.map((platform) => (
          <button
            key={platform}
            onClick={() => select(platform)}
            aria-pressed={os === platform}
          >
            {platform}
          </button>
        ))}
      </div>
      <div className="releaseActions">
        <button className="assetView" title={asset?.name} onClick={detail}>
          {asset ? packageLabel(asset) : t("查看发布页")} <ExternalLink />
        </button>
        {asset && (recommended || (os !== host.os && (choice || platform))) ? (
          <button
            className="releaseDownload"
            title={asset.name + " · " + metaSize(asset.size)}
            onClick={() => open(asset.url)}
          >
            <Download />
            {t("下载")}
          </button>
        ) : asset ? (
          <button onClick={detail}>{t("选择安装包")}</button>
        ) : null}
      </div>
    </article>
  );
}

function Packages({
  app,
  t,
  os,
  open,
  copy,
  choose,
}: {
  app: StoreApp;
  t: Translate;
  os: string;
  open: Props["open"];
  copy: Props["copy"];
  choose: (q: string) => void;
}) {
  const [selected, select] = useState(os);
  const host = clientHardware();
  const packages = app.packages || [];
  const platforms = systems.filter((s) => packages.some((p) => p.os === s));
  const current = platforms.includes(selected) ? selected : platforms[0];
  const available = packagesFor(packages, current, host);
  return (
    <section className="packageDetail">
      <div className="packageHeader">
        <Mark app={app} />
        <div>
          <h2>{app.name}</h2>
          <small>
            {app.repo} · {app.stars.toLocaleString()} stars
          </small>
        </div>
        <button
          onClick={() =>
            open(
              "https://github.com/" +
                app.repo +
                "/releases/tag/" +
                encodeURIComponent(app.version),
            )
          }
        >
          {t("查看发布页")}
          <ExternalLink />
        </button>
      </div>
      <div className="releaseFacts">
        <b>{t(app.label)}</b>
        <span>{app.version}</span>
        <time>{app.published}</time>
        <span>{app.license}</span>
        {app.alt && (
          <span>
            {t("可替代")} {app.alt}
          </span>
        )}
      </div>
      <p>{app.description}</p>
      <Topics app={app} choose={choose} />
      <div className="packageSystems">
        <h3>{t("下载选项")}</h3>
        {platforms.map((s) => (
          <button
            aria-pressed={s === current}
            key={s}
            onClick={() => select(s)}
          >
            {s}
          </button>
        ))}
      </div>
      {current === host.os &&
        available.length > 0 &&
        !matchesHost(available[0], host) && (
          <p>{t("请核对系统和处理器架构")}</p>
        )}
      {available.map((p, index) => (
        <div
          key={p.url}
          className="packageAsset"
          data-native={matchesHost(p, host)}
        >
          <b>
            {packageLabel(p)}
            {index === 0 && matchesHost(p, host) && (
              <span>{t("适合本机")}</span>
            )}
          </b>
          <div>
            <strong>{p.name}</strong>
            {p.digest ? (
              <button
                className="checksum"
                title={t("复制校验值")}
                onClick={() => copy(p.digest!)}
              >
                <Copy /> SHA-256 <code>{p.digest}</code>
              </button>
            ) : (
              <small>{t("未提供校验值")}</small>
            )}
          </div>
          <small>{metaSize(p.size)}</small>
          <button className="releaseDownload" onClick={() => open(p.url)}>
            <Download />
            {t("下载")}
          </button>
        </div>
      ))}
    </section>
  );
}

export function Store(props: Props) {
  const {
    t,
    open,
    epoch,
    initial,
    lang,
    quickSearch,
    copy,
    keyword,
    input,
    initialRepo,
    searchResources,
  } = props;
  const [legacy, picks] = useState(false),
    [size, resize] = useState(pageSize);
  const [filter, set] = useState({
    os: "",
    cat: "",
    query: keyword.trim(),
    page: 1,
  });
  const [detail, show] = useState(
    initialRepo ? { repo: initialRepo, os: clientHardware().os } : undefined,
  );
  const viewport = useRef<HTMLDivElement>(null),
    position = useRef(0);
  const change = (values: Partial<typeof filter>) => {
    position.current = 0;
    set((old) => ({ ...old, page: 1, ...values }));
  };
  const clear = () => {
    input("");
    change({ os: "", cat: "", query: "" });
  };
  const choose = (topic: string) => {
    show(undefined);
    input(topic);
    change({ query: topic, cat: "" });
  };
  useEffect(() => {
    if (keyword.trim() === filter.query) return;
    const timer = setTimeout(
      () => change({ query: keyword.trim(), cat: "" }),
      240,
    );
    return () => clearTimeout(timer);
  }, [keyword, filter.query]);
  useEffect(() => {
    if (!detail) return;
    const back = (e: KeyboardEvent) => {
      if (e.key === "Escape") show(undefined);
    };
    window.addEventListener("keydown", back);
    return () => window.removeEventListener("keydown", back);
  }, [detail]);
  const repo = detail?.repo || "";
  const params = {
    ...initial,
    prefer: lang,
    topic: repo,
    ...(!repo
      ? {
          page: filter.page,
          per_page: size,
          kind: filter.os,
          category: filter.cat,
          provider: filter.query,
        }
      : {}),
  };
  const result = useQuery({
    queryKey: ["shop", epoch, params],
    queryFn: () => api.List(epoch, "apps", "", params),
    enabled: !legacy,
    staleTime: 60000,
    gcTime: 180000,
    retry: 1,
  });
  const data = result.data;
  useEffect(() => {
    if (data && viewport.current) viewport.current.scrollTop = position.current;
  }, [filter, size, detail, !!data, legacy]);
  const view = (repo: string, os: string) => {
    position.current = viewport.current?.scrollTop || 0;
    show({ repo, os });
  };
  const picksToggle = (
    <button
      className="picksToggle"
      aria-pressed={legacy}
      onClick={() => picks(!legacy)}
    >
      {legacy ? <ArrowLeft /> : <Globe />}
      {t(legacy ? "返回软件库" : "官网精选")}
    </button>
  );
  if (legacy)
    return (
      <>
        {picksToggle}
        <Software {...{ t, open, quickSearch, keyword, input }} />
      </>
    );
  const notice = result.isError ? (
    <div className="shopNotice" role="alert">
      {t("获取软件列表失败")}{" "}
      <button onClick={() => void result.refetch()}>{t("重试")}</button>
    </div>
  ) : !data ? (
    <div className="shopNotice" role="status">
      <LoaderCircle className="spin" />
      {t("加载中")}
    </div>
  ) : data.reason_code === "catalog_cached" ? (
    <div role="status">{t("已显示缓存的应用目录")}</div>
  ) : null;
  if (detail)
    return (
      <>
        <div className="packageBack">
          <button onClick={() => show(undefined)}>
            <ArrowLeft />
            {t("返回软件库")}
          </button>
          {quickSearch}
        </div>
        {notice}
        {data?.apps?.[0] && (
          <Packages
            app={data.apps[0]}
            os={detail.os}
            {...{ t, copy, open, choose }}
          />
        )}
      </>
    );
  const facets = data?.options || [];
  const active = filter.os || filter.cat || keyword;
  return (
    <>
      <div className="shopToolbar">
        {picksToggle}
        <div className="storeFilters">
          <label>
            <Search />
            <input
              type="search"
              aria-label={t("搜索应用、用途或替代品")}
              value={keyword}
              placeholder={t("搜索应用、用途或替代品")}
              maxLength={120}
              onChange={(e) => input(e.target.value)}
            />
          </label>
        </div>
        <small aria-live="polite">
          {data ? data.visible_total.toLocaleString() : "…"} {t("条结果")}
        </small>
      </div>
      <div className="shopFilters">
        <div>
          <b>{t("平台")}</b>
          {["", ...systems].map((os) => (
            <button
              key={os}
              aria-pressed={filter.os === os}
              onClick={() => change({ os, cat: "" })}
            >
              {os || t("全部")}
            </button>
          ))}
          {active && (
            <button className="shopReset" onClick={clear}>
              <X />
              {t("清除筛选")}
            </button>
          )}
        </div>
        <div>
          <b>{t("分类")}</b>
          <button
            aria-pressed={!filter.cat}
            onClick={() => change({ cat: "" })}
          >
            {t("全部")}
          </button>
          {facets.map((x) => (
            <button
              key={x.value}
              aria-pressed={filter.cat === x.value}
              onClick={() => change({ cat: x.value })}
            >
              {t(x.label)} <small>{x.count}</small>
            </button>
          ))}
        </div>
      </div>
      {notice}
      {data && (
        <div ref={viewport} className="shopViewport">
          <div className="releases">
            {data.apps?.map((app) => (
              <Release
                key={app.repo + filter.os}
                app={app}
                {...{ t, view, open, choose }}
                platform={filter.os}
              />
            ))}
          </div>
          {!data.apps?.length && (
            <div className="shopNotice">
              {t("没有找到匹配的资源")}{" "}
              {keyword.trim() && (
                <button onClick={searchResources}>{t("软件资源")}</button>
              )}
              <button onClick={clear}>{t("清除筛选")}</button>
            </div>
          )}
          <Pager
            page={data.page}
            pages={data.pages}
            t={t}
            size={size}
            showSize
            resize={(n) => {
              resize(n);
              change({});
            }}
            next={(page) => change({ page })}
          />
        </div>
      )}
    </>
  );
}
