import { useState } from "react";
import { useQuery } from "@tanstack/react-query";
import {
  ArrowRight,
  Check,
  Globe,
  LoaderCircle,
  Network,
  Search,
} from "lucide-react";
import { api, type Session } from "./bridge";
import { Logo, Radar, reason } from "./ui";
import type { Translate } from "./i18n";

export type CollectionTarget = "engines" | "crawler";
export function guideKey(s: Session) {
  return "sources.guide.0058." + s.instance_id;
}
export function needsGuide(s: Session) {
  return !!(
    s.local &&
    s.independent_sources &&
    localStorage.getItem(guideKey(s)) !== "1"
  );
}

export function SourceSetup({
  session,
  t,
  finish,
  disconnected,
}: {
  session: Session;
  t: Translate;
  finish: (s: Session, target?: CollectionTarget) => void;
  disconnected: (message: string) => Promise<void>;
}) {
  const [choice, choose] = useState<boolean>();
  const [target, select] = useState<CollectionTarget>();
  const [busy, wait] = useState(false);
  const [error, fail] = useState("");
  const access = useQuery({
    queryKey: ["source-setup", session.generation],
    retry: false,
    queryFn: async () => {
      const p = await api.LocalAccess(session.generation, "status", []);
      return p.items?.find((item) => item.id === "dht") ?? null;
    },
  });
  const dht = access.data;
  const checked = choice ?? !!dht?.enabled;
  const changed = !!dht && checked !== !!dht.enabled;
  async function submit() {
    if (busy || access.isFetching) return;
    wait(true);
    fail("");
    let next = session;
    try {
      if (changed) {
        const p = await api.LocalAccess(
          session.generation,
          checked ? "dht-on" : "dht-off",
          [],
        );
        const updated = p.items?.find((item) => item.id === "dht");
        if (p.status === "invalid" || !updated || !!updated.enabled !== checked)
          throw Error(p.message || t("设置无效"));
        if (!!updated.current !== checked) {
          // Only the local worker reads DHT consent at startup. Stop it
          // through the bridge before opening a new session on the same DB.
          try {
            next = await api.StartLocal(!session.paused);
          } catch (e) {
            await disconnected(reason(e));
            return;
          }
        }
      }
      localStorage.setItem(guideKey(next), "1");
      finish(next, target);
    } catch (e) {
      fail(reason(e));
    } finally {
      wait(false);
    }
  }
  const options = [
    [
      "engines",
      Search,
      "联网搜索",
      "在「搜索来源」添加搜索网址，用 {q} 代替关键词，勾选并保存。",
    ],
    [
      "crawler",
      Globe,
      "网站采集",
      "在「自定义种子网址」每行添加一个允许采集的网址，保存后自动采集。",
    ],
  ] as const;
  return (
    <main className="languageSetup sourceSetup">
      <form
        onSubmit={(e) => {
          e.preventDefault();
          void submit();
        }}
        aria-busy={busy}
      >
        <div className="welcomeBrand">
          <Logo />
          <Radar />
        </div>
        <h1>{t("搜索与采集")}</h1>
        <p>{t("默认搜索本地资源。你可以随时在采集设置中调整以下选项。")}</p>
        <label className="discoverySwitch">
          <Network aria-hidden="true" />
          <span>
            <strong>{t("DHT 网络发现")}</strong>
            <small id="dhtInfo">
              {t(
                "从 DHT 网络自动发现磁力资源。开启后，其他节点可看到本机的公网 IP。",
              )}
            </small>
          </span>
          <input
            type="checkbox"
            role="switch"
            aria-label={t("DHT 网络发现")}
            aria-describedby="dhtInfo"
            checked={checked}
            disabled={busy || !dht}
            onChange={(e) => choose(e.target.checked)}
          />
        </label>
        {access.isError ? (
          <button
            type="button"
            disabled={busy}
            onClick={() => void access.refetch()}
          >
            {t("重试")}
          </button>
        ) : (
          access.data === null && (
            <p role="status">{t("此实例未提供 DHT 网络发现")}</p>
          )
        )}
        <h2>{t("完成后打开配置（可选）")}</h2>
        {options.map(([id, Icon, title, info]) => (
          <button
            type="button"
            key={id}
            className="guideOption"
            disabled={busy}
            aria-pressed={target === id}
            onClick={() => select(target === id ? undefined : id)}
          >
            <Icon aria-hidden="true" />
            <span>
              <strong>{t(title)}</strong>
              <small>{t(info)}</small>
            </span>
            {target === id ? (
              <Check aria-hidden="true" />
            ) : (
              <ArrowRight aria-hidden="true" />
            )}
          </button>
        ))}
        {error && <p role="alert">{error}</p>}
        <footer>
          <small role="status">
            {changed && t("应用选择时将重启本机采集服务。")}
          </small>
          <button className="primary" disabled={busy || access.isFetching}>
            {busy && <LoaderCircle className="spin" />}
            {t("完成")} <ArrowRight />
          </button>
        </footer>
      </form>
    </main>
  );
}
