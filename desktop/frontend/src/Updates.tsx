import { useState } from "react";
import { useQuery } from "@tanstack/react-query";
import {
  Download,
  ExternalLink,
  RotateCw,
  RefreshCw,
  ShieldCheck,
} from "lucide-react";
import { api } from "./bridge";
import type { Translate } from "./i18n";
import license from "../../../LICENSE?raw";
import notices from "../../../NOTICE.md?raw";

const site = "https://linkradar.net";
const repo = "https://github.com/devin740/LinkRadar";
const labels: Record<string, string> = {
  idle: "自动检查更新已开启",
  checking: "正在检查更新",
  downloading: "正在下载更新",
  current: "已是最新版本",
  failed: "更新失败，请稍后重试",
  invalid: "更新校验失败，已阻止安装",
  ready: "更新已就绪",
  installing: "正在重启",
  disabled: "自动更新不可用",
};
export function useDesktopUpdates(t: Translate, settings: boolean) {
  const [snooze, later] = useState("");
  const [busy, wait] = useState(false);
  const [problem, warn] = useState(false);
  const status = useQuery({
    queryKey: ["desktop-update"],
    queryFn: () => api.UpdateStatus(false),
    refetchInterval: (q) =>
      ["checking", "downloading", "installing"].includes(
        q.state.data?.state ?? "",
      )
        ? 1000
        : settings
          ? 5000
          : 30000,
    refetchIntervalInBackground: true,
    refetchOnWindowFocus: "always",
    retry: false,
  });
  const data = status.data;
  const ready = data?.state === "ready";
  const loading =
    busy ||
    ["checking", "downloading", "installing"].includes(data?.state ?? "");
  async function act(install: boolean) {
    if (loading) return;
    wait(true);
    warn(false);
    try {
      if (install) await api.RestartForUpdate();
      else await api.UpdateStatus(true);
    } catch {
      warn(true);
    } finally {
      await status.refetch();
      wait(false);
    }
  }
  const restart = (
    <button
      className="primary"
      disabled={loading}
      onClick={() => void act(true)}
    >
      <RotateCw />
      {t("重启完成更新")}
    </button>
  );
  const hint = problem ? (
    <p role="alert">{t("无法启动更新，请从官网下载并安装")}</p>
  ) : null;
  const prompt = ready && snooze !== data.version && (
    <aside className="updatePrompt" aria-live="polite">
      <strong>
        <Download />
        {t("更新已就绪")} · {data.version}
      </strong>
      <p>{t("安装包已校验。重启时会暂时停止本机采集。")}</p>
      {hint}
      <footer>
        <button onClick={() => later(data.version)}>{t("稍后")}</button>
        {restart}
      </footer>
    </aside>
  );
  const about = (
    <article className="desktopAbout">
      <div className="versionRow">
        <strong>LinkRadar Desktop {data?.current}</strong>
        <button
          disabled={loading || data?.state === "disabled"}
          onClick={() => void act(false)}
        >
          <RefreshCw className={loading ? "spin" : ""} />
          {t("检查更新")}
        </button>
        {ready && restart}
      </div>
      <div className="updateInfo" role="status">
        <ShieldCheck />
        {t(labels[data?.state ?? (status.error ? "failed" : "checking")])}
        {data?.version && " · " + data.version}
        {!!data?.checked && (
          <small>{new Date(data.checked * 1000).toLocaleString()}</small>
        )}
      </div>
      {data?.state === "downloading" && data.size > 0 && (
        <progress
          value={data.received}
          max={data.size}
          aria-label={t("正在下载更新")}
        />
      )}
      {hint}
      <div className="aboutLinks">
        {[
          [site, "官方网站"],
          [site + "/app", "客户端下载"],
          [repo, "GitHub"],
          [repo + "/releases", "版本记录"],
        ].map(([url, name]) => (
          <button
            key={url}
            title={url}
            onClick={() => void api.OpenLink(url).catch(() => warn(true))}
          >
            {t(name)}
            <ExternalLink />
          </button>
        ))}
      </div>
      <details>
        <summary>{t("开源许可")} · GNU AGPL v3</summary>
        <pre>{license}</pre>
      </details>
      <details>
        <summary>{t("第三方声明")}</summary>
        <pre>{notices}</pre>
      </details>
      <details>
        <summary>{t("法律与免责声明")}</summary>
        <p>
          {t(
            "LinkRadar 索引公开页面的链接，第三方资源由原站提供。使用时请遵守当地法律、版权许可和来源网站条款，勿访问或传播未经授权的内容。",
          )}
        </p>
        <p>
          {t(
            "第三方链接的可用性、安全性及内容准确性由来源决定。下载前请核对发布者和签名。涉及侵权或下架请求，请联系原站及相应实例的运营者。",
          )}
        </p>
        <p>
          {t(
            "联网搜索会向启用的来源发送关键词。客户端定期访问官网检查版本并下载更新，安装前会请求确认。",
          )}
        </p>
      </details>
    </article>
  );
  return { prompt, about };
}
