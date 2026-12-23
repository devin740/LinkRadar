import { useState } from "react";
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { api, type Item, type Field } from "./bridge";
import type { Translate } from "./i18n";
import { reason } from "./ui";

export function LocalAccess({ epoch, t }: { epoch: string; t: Translate }) {
  const cache = useQueryClient();
  const queryKey = ["local-access", epoch];
  const [busy, wait] = useState(false);
  const [error, fail] = useState("");
  const [copied, notify] = useState(false);
  const state = useQuery({
    queryKey,
    queryFn: () => api.LocalAccess(epoch, "status", []),
    retry: false,
    refetchInterval: 15000,
  });
  const online = state.data?.status === "running",
    dht = state.data?.items?.[0],
    dns = state.data?.items?.find((x) => x.id === "dns");
  const [saved, setSaved] = useState(false);
  const [probes, showProbes] = useState<Item[]>([]);
  const [testing, setTesting] = useState(false);
  async function change(action: string, fields: Field[] = []) {
    if (busy || !dht) return;
    if (
      action === "dht-on" &&
      !window.confirm(
        t(
          "启用后将通过公网 UDP 和 TCP 获取种子元数据，会向其他节点暴露公网 IP。确认在重启后启用？",
        ),
      )
    )
      return;
    if (
      action === "start" &&
      !window.confirm(
        t(
          "密钥将复制到剪贴板。持有密钥的本机程序可以读取已发布资源、链接和提取码。继续？",
        ),
      )
    )
      return;
    wait(true);
    setTesting(action === "probe");
    showProbes([]);
    fail("");
    notify(false);
    try {
      await cache.cancelQueries({ queryKey });
      const result = await api.LocalAccess(epoch, action, fields);
      if (result.status === "invalid") {
        fail(t(result.message || "设置无效"));
        return;
      }
      if (action === "probe") {
        if (!result.recent?.length) fail(t("请先填写服务地址"));
        showProbes(result.recent || []);
        return;
      }
      setSaved(action === "integrations");
      cache.setQueryData(queryKey, result);
      notify(action === "start");
    } catch (e) {
      fail(reason(e));
      void state.refetch();
    } finally {
      setTesting(false);
      wait(false);
    }
  }
  return (
    <details className="local-access" id="local-access">
      <summary>{t("本机接入")} · MCP / API / RSS / DHT / DNS</summary>
      <div>
        <strong>
          {t("本机只读服务")} ·{" "}
          {online ? t("运行中") : state.data ? t("已关闭") : "…"}
        </strong>
        <p>
          {t(
            "仅监听本机，完全退出后关闭。每次启用都会生成新的密钥并复制到剪贴板。",
          )}
        </p>
        {online && (
          <>
            <code>{state.data?.message}</code>
            <p>
              <code>Authorization: Bearer &lt;{t("密钥")}&gt;</code>
            </p>
            <code>
              POST /mcp · GET /api/v1/search?q=… · /api/v1/categories ·
              /api/v1/resources · /api/v1/resources/&#123;id&#125; · /feed.xml ·
              /api/status
            </code>
          </>
        )}
        <div className="access-actions">
          <button
            type="button"
            disabled={!dht || busy}
            onClick={() => void change("start")}
          >
            {online ? t("重置端口并复制新密钥") : t("启动并复制密钥")}
          </button>
          {online && (
            <button
              type="button"
              disabled={busy}
              onClick={() => void change("stop")}
            >
              {t("停止服务")}
            </button>
          )}
          {online && copied && <span role="status">{t("已复制密钥")}</span>}
        </div>
        <hr />
        {dns && (
          <>
            <strong id="dns-option">{t("网络兼容性")}</strong>
            <p>
              {t(
                "仅当本机返回 198.18 或 198.19 段的虚拟地址时，向阿里公共 DNS 发送域名进行 HTTPS 解析。不会发送完整网址或搜索词。",
              )}
            </p>
            <label>
              <input
                name="dns"
                type="checkbox"
                disabled={busy}
                checked={dns.enabled}
                onChange={(e) =>
                  void change(e.target.checked ? "dns-on" : "dns-off")
                }
              />
              {t("允许备用 DNS 解析")}
            </label>
            {dns.enabled && <small>{t("将在下一次采集请求中生效。")}</small>}
            <hr />
          </>
        )}
        <strong>{t("DHT 公网采样")}</strong>
        <p>
          {t(
            "只采集元数据，会暴露公网 IP。开关在完全退出并重启后生效，来源和后台联网开关仍然有效。",
          )}
        </p>
        <label>
          <input
            type="checkbox"
            disabled={!dht || busy}
            checked={!!dht?.enabled}
            onChange={(e) =>
              void change(e.target.checked ? "dht-on" : "dht-off")
            }
          />
          {t("允许公网采样")}
        </label>
        {dht && dht.current !== dht.enabled && (
          <p role="status">{t("等待重启")}</p>
        )}
        <hr />
        <strong>{t("可选采集服务")}</strong>
        <p>
          {t(
            "仅连接自行部署的服务。浏览器必须独立隔离，不要连接日常使用的浏览器。SearXNG 会接收查询词，请仅填写可信服务。留空关闭，重启后生效。",
          )}
        </p>
        {state.data?.references?.length ? (
          <form
            key={JSON.stringify(state.data.references)}
            onChange={() => {
              setSaved(false);
              showProbes([]);
              fail("");
            }}
            onSubmit={(e) => {
              e.preventDefault();
              const fields: Field[] = [];
              new FormData(e.currentTarget).forEach((value, key) =>
                fields.push({ key, value: String(value) }),
              );
              const source = (e.nativeEvent as SubmitEvent)
                .submitter as HTMLButtonElement | null;
              void change(
                source?.value === "probe" ? "probe" : "integrations",
                fields,
              );
            }}
          >
            {state.data.references.map((v) => {
              const definitions: Record<string, [string, string]> = {
                browser: ["Chromium", "http://127.0.0.1:9222"],
                bitmagnet: ["Bitmagnet", "http://127.0.0.1:3333/graphql"],
                searx: ["SearXNG", "https://example.org/search"],
                engines: [t("引擎列表"), "engine1,engine2"],
                hosts: [t("允许的域名"), "docs.example.org,example.org"],
              };
              const [label, hint] = definitions[v.id] || [v.id, ""];
              return (
                <label key={v.id}>
                  <span>{label}</span>
                  <input
                    type={
                      ["browser", "bitmagnet", "searx"].includes(v.id)
                        ? "url"
                        : "text"
                    }
                    readOnly={busy}
                    maxLength={1024}
                    name={v.id}
                    placeholder={hint}
                    autoComplete="off"
                    defaultValue={v.title}
                  />
                </label>
              );
            })}
            <div className="access-actions">
              <button type="submit" disabled={busy}>
                {t("保存服务配置")}
              </button>
              <button type="submit" value="probe" disabled={busy}>
                {testing ? t("正在检测…") : t("测试连接")}
              </button>
              {state.data.restart_required ? (
                <span role="status">{t("等待重启")}</span>
              ) : (
                saved && <span role="status">{t("已保存")}</span>
              )}
            </div>
            <p>{t("测试只检查接口和引擎名称，不保存配置，不提交搜索词。")}</p>
            {probes.length > 0 && (
              <ul className="access-probes" aria-live="polite">
                {probes.map((v) => (
                  <li key={v.id}>
                    <strong>{v.title}</strong>
                    <span data-healthy={v.enabled}>{t(v.detail)}</span>
                  </li>
                ))}
              </ul>
            )}
          </form>
        ) : null}
        {(error || state.error) && (
          <p role="alert">{error || reason(state.error)}</p>
        )}
      </div>
    </details>
  );
}
