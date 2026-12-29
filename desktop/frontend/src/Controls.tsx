import { useEffect, useState } from "react";
import { useQuery } from "@tanstack/react-query";
import {
  BookMarked,
  Settings2,
  ShieldCheck,
  Monitor,
  KeyRound,
} from "lucide-react";
import {
  api,
  type Session,
  type Item,
  type Command,
  type Filter,
} from "./bridge";
import type { Translate } from "./i18n";
import { reason } from "./ui";

type Run = (
  action: string,
  item?: Item,
  params?: Partial<Command>,
) => Promise<boolean>;
type Props = {
  instance: Session;
  t: Translate;
  run: Run;
  fail: (s: string) => void;
  initial: Filter;
};
const fields: Record<string, string> = {
  show_hot_searches: "记录搜索统计（仅管理员可见）",
  hide_adult: "隐藏成人内容",
  auto_publish: "自动发布新资源",
  reuse_searches: "将热门搜索用作自动采集主题",
  check_batch: "每批检查链接数",
  retain_jobs_days: "任务保留天数",
  retain_runs_days: "采集记录保留天数",
  retain_events_days: "事件日志保留天数",
  online_search_enabled: "启用联网搜索",
  link_check_enabled: "链接检查",
  backup_auto: "自动备份",
  backup_interval_hours: "备份间隔（小时）",
  backup_keep: "保留份数",
  check_interval_days: "检查间隔（天）",
  search_budget_seconds: "搜索时限（秒）",
  online_search_per_minute: "每个 IP 每分钟联网搜索次数",
};

// Keep the same single list of controls, with each switch next to its limits.
const preferenceGroups: [string, string[]][] = [
  [
    "搜索与接入",
    ["online_search_enabled", "search_budget_seconds", "online_search_per_minute", "proxy_mode"],
  ],
  ["采集与发布", ["show_hot_searches", "reuse_searches", "hide_adult", "auto_publish"]],
  ["链接检查", ["link_check_enabled", "check_interval_days", "check_batch"]],
  ["数据备份", ["backup_auto", "backup_interval_hours", "backup_keep"]],
  ["数据保留", ["retain_jobs_days", "retain_runs_days", "retain_events_days"]],
];

export function Controls({ instance, t, run, fail, initial }: Props) {
  const [view, open] = useState("");
  const [code, setCode] = useState("");
  const [busy, wait] = useState(false);
  const epoch = instance.generation;
  const canManage = instance.permissions?.includes("preferences:manage");
  const canPair =
    !instance.local && instance.permissions?.includes("devices:manage");
  const q = useQuery({
    queryKey: [instance.instance_id, epoch, "controls", view],
    queryFn: () => api.List(epoch, view, "", initial),
    enabled: !!view,
  });
  useEffect(() => {
    if (!code) return;
    const timer = setTimeout(() => setCode(""), 300000);
    return () => clearTimeout(timer);
  }, [code]);
  function choose(v: string) {
    setCode("");
    open(view === v ? "" : v);
  }
  async function issue() {
    wait(true);
    try {
      const data = await api.Manage(epoch, "issue", {
        id: "",
        q: "",
        name: "",
        request_id: crypto.randomUUID(),
        through: "",
        revision: "",
        enabled: false,
        filter: initial,
      });
      setCode(data.items?.[0]?.code || "");
    } catch (e) {
      fail(reason(e));
    } finally {
      wait(false);
    }
  }
  async function save(name: string, opts: Partial<Command>) {
    if (
      !instance.local &&
      !confirm(t("会更改服务器上所有用户的设置，继续吗？"))
    )
      return false;
    wait(true);
    try {
      return await run("preference", undefined, {
        name,
        q: "",
        enabled: false,
        ...opts,
      });
    } finally {
      wait(false);
    }
  }
  if (!canManage && !canPair) return null;
  return (
    <section className="controls">
      <div className="actions">
        {canManage && (
          <button
            aria-expanded={view === "preferences"}
            onClick={() => choose("preferences")}
          >
            <Settings2 />
            {t("搜索、代理与备份")}
          </button>
        )}
        {canPair && (
          <button
            aria-expanded={view === "devices"}
            onClick={() => choose("devices")}
          >
            <ShieldCheck />
            {t("设备管理")}
          </button>
        )}
      </div>
      {view && (
        <div className="panel" aria-busy={busy}>
          {q.error ? (
            <button onClick={() => void q.refetch()}>
              {reason(q.error)} · {t("重试")}
            </button>
          ) : q.isLoading ? (
            <p>{t("正在连接…")}</p>
          ) : view === "devices" ? (
            <>
              <div className="actions">
                <button disabled={busy || !!code} onClick={() => void issue()}>
                  <KeyRound />
                  {t("生成只读配对码")}
                </button>
                {code && (
                  <>
                    <code>{code}</code>
                    <small>{t("5 分钟内有效，可搜索及浏览")}</small>
                    <button onClick={() => setCode("")}>{t("关闭")}</button>
                  </>
                )}
              </div>
              {q.data?.items?.map((v) => (
                <div className="pref" key={v.id}>
                  <Monitor />
                  <span>
                    {v.title} · {v.id.slice(0, 8)}
                    <small>
                      {v.date.slice(0, 16)} · {v.tags?.join(" · ")}
                    </small>
                  </span>
                  {v.current ? (
                    <small>{t("当前设备")}</small>
                  ) : (
                    <button
                      onClick={() => {
                        if (confirm(t("撤销设备") + " " + v.id + "?"))
                          void run("revoke", v);
                      }}
                    >
                      {t("撤销设备")}
                    </button>
                  )}
                </div>
              ))}
            </>
          ) : (
            preferenceGroups.map(([title, ids]) => {
              const items = ids.flatMap(
                (id) => q.data?.items?.filter((v) => v.id === id) ?? [],
              );
              if (!items.length) return null;
              return (
                <section
                  key={title}
                  className="preferenceGroup"
                  aria-label={t(title)}
                >
                  <h3>{t(title)}</h3>
                  {items.map((v) =>
                    v.id === "proxy_mode" ? (
                      <form
                        key={v.id + v.state}
                        className="proxy"
                        onSubmit={async (e) => {
                          e.preventDefault();
                          const form = e.currentTarget;
                          const data = new FormData(form);
                          if (
                            await save(v.id, {
                              q: String(data.get("mode")),
                              through: String(data.get("url")),
                              enabled: data.has("remove"),
                            })
                          )
                            form.reset();
                        }}
                      >
                        <label>
                          {t("代理")}
                          <select name="mode" defaultValue={v.state || "off"}>
                            <option value="off">{t("关闭")}</option>
                            <option value="fallback">{t("失败后使用代理")}</option>
                            <option value="all">{t("全部")}</option>
                          </select>
                        </label>
                        <input
                          type="password"
                          name="url"
                          autoComplete="off"
                          aria-label={t("代理地址")}
                          placeholder={
                            v.enabled ? t("已设置，留空保留") : "http:// / socks5://"
                          }
                        />
                        {v.enabled && (
                          <label>
                            <input type="checkbox" name="remove" />
                            {t("清除代理地址")}
                          </label>
                        )}
                        <button disabled={busy}>{t("保存")}</button>
                      </form>
                    ) : v.info ? (
                      <form
                        className="pref"
                        key={v.id + v.count}
                        onSubmit={(e) => {
                          e.preventDefault();
                          const q = String(
                            new FormData(e.currentTarget).get("number"),
                          );
                          if (
                            v.id.startsWith("retain_") &&
                            Number(q) < v.count &&
                            !window.confirm(
                              t(
                                "缩短保留时间后，过期记录会在下次清理时删除。继续吗？",
                              ),
                            )
                          )
                            return;
                          void save(v.id, { q });
                        }}
                      >
                        <label htmlFor={v.id}>{t(fields[v.id])}</label>
                        <input
                          id={v.id}
                          type="number"
                          min={v.info}
                          max={v.detail}
                          required
                          name="number"
                          defaultValue={v.count}
                        />
                        <button disabled={busy}>{t("保存")}</button>
                      </form>
                    ) : (
                      <label key={v.id} className="pref flag">
                        <span>{t(fields[v.id])}</span>
                        <input
                          type="checkbox"
                          checked={v.enabled}
                          disabled={busy}
                          onChange={(e) =>
                            void save(v.id, { enabled: e.target.checked })
                          }
                        />
                      </label>
                    ),
                  )}
                </section>
              );
            })
          )}
        </div>
      )}
    </section>
  );
}

export function ResourceEditor({
  id,
  instance,
  t,
  run,
  initial,
  close,
  error,
}: Omit<Props, "fail"> & { id: string; close: () => void; error: string }) {
  const [busy, wait] = useState(false);
  const editing = id !== "import";
  const metadata = useQuery({
    queryKey: [instance.instance_id, instance.generation, "library", id],

    gcTime: 0,
    retry: false,
    queryFn: async () => {
      const [data, categories] = await Promise.all([
        editing
          ? api.List(instance.generation, "library", id, initial)
          : undefined,
        api.List(instance.generation, "library", "categories", initial),
      ]);
      if (editing && !data?.items?.[0]) throw Error(t("暂无记录"));
      return { item: data?.items?.[0], categories: categories.items };
    },
  });
  const item = metadata.data?.item;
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
          if (busy || (editing && !item)) return;
          const data = new FormData(e.currentTarget);
          wait(true);
          const ok = await run(editing ? "metadata" : "import", item, {
            name: String(data.get("title")),
            q: String(data.get("links") || ""),
            filter: {
              ...initial,
              category: String(data.get("category") || ""),
              tag: String(data.get("tags") || ""),
            },
          });
          if (ok) close();
          else wait(false);
        }}
      >
        <h3>{t(editing ? "编辑资源" : "导入资源")}</h3>
        {metadata.error && <p role="alert">{reason(metadata.error)}</p>}
        {error && <p role="alert">{error}</p>}
        {(item || !editing) && (
          <>
            <label>
              {t("标题")}
              <input
                required
                autoFocus
                name="title"
                maxLength={300}
                defaultValue={item?.title}
              />
            </label>
            <label>
              {t("分类")}
              <select name="category" defaultValue={item?.detail || ""}>
                {!editing && <option value="">{t("自动分类")}</option>}
                {metadata.data?.categories?.map((x) => (
                  <option key={x.id} value={x.id}>
                    {x.info ? t(x.info) + " / " : ""}
                    {t(x.title)}
                  </option>
                ))}
              </select>
            </label>
            <label>
              {t("标签")}
              <input
                name="tags"
                defaultValue={item?.tags?.join(", ")}
                list="knownTags"
              />
            </label>
            <datalist id="knownTags">
              {[
                "4K",
                "1080P",
                "国语",
                "中字",
                "无损",
                "PDF",
                "EPUB",
                "开源",
              ].map((v) => (
                <option key={v}>{v}</option>
              ))}
            </datalist>{" "}
            <small>
              {t("标签用逗号分隔。手动修改的字段将锁定，避免采集覆盖。")}
            </small>
            {!editing && (
              <>
                <textarea
                  required
                  name="links"
                  rows={6}
                  maxLength={6500}
                  aria-label={t("链接")}
                  placeholder={t("同一资源的链接，每行一条")}
                />
                <small>
                  {t("按当前实例的发布规则入库。已有链接将自动去重。")}
                </small>
              </>
            )}
          </>
        )}
        <div className="actions">
          <button className="primary" disabled={busy || (editing && !item)}>
            {t(editing ? "保存" : "导入")}
          </button>
          <button type="button" onClick={close}>
            {t("取消")}
          </button>
        </div>
      </form>
    </dialog>
  );
}
