import { useState } from "react";
import {
  ArrowRight,
  Radio,
  Rss,
  Clock3,
  Layers,
  CircleAlert,
} from "lucide-react";
import { Result } from "./Catalog";
import type { Item, Page, Filter, Facet } from "./bridge";
import type { Translate } from "./i18n";

const states: Record<string, string> = {
  network_paused: "后台联网已暂停",
  running: "采集中",
  ingesting: "正在入库",
  paused: "采集已暂停",
  idle: "等待下次采集",
  queued: "等待调度",
  staged: "等待入库",
  disabled: "未启用采集来源",
  cooldown: "来源冷却中",
  failed: "来源异常",
  unavailable: "采集服务未就绪",
  unknown: "采集状态不可用",
  loading: "正在读取状态",
};
export function collectionLabel(state: string, t: Translate) {
  return t(states[state] || states.unknown);
}
export function CollectionSummary({
  data,
  t,
  action,
  date,
  home,
  resume,
  empty,
}: {
  data: Page;
  t: Translate;
  action: (key: string) => void;
  date: (s: string) => string;
  home?: boolean;
  resume?: boolean;
  empty?: boolean;
}) {
  const v = data.activity;
  if (!v) return null;
  const status = data.status;
  const active = status === "running" || status === "ingesting";
  const next = v.next && new Date(v.next).valueOf() > Date.now();
  return (
    <div className={home ? "collectionStrip" : "collectionStrip full"}>
      <div className="activityLine">
        {active ? <Radio size={16} /> : <Clock3 size={16} />}
        <strong>{collectionLabel(status, t)}</strong>
        {v.running > 0 && (
          <span>
            {t("运行中")} {v.running}
          </span>
        )}
        {v.queued > 0 && (
          <span>
            {t("排队")} {v.queued}
          </span>
        )}
        {v.staged > 0 && (
          <span>
            {t("等待入库")} {v.staged}
          </span>
        )}
        {!home && (v.paused || v.network_paused) && (
          <span>{t("暂停期间保留来源设置。")}</span>
        )}
        {(!home || !active) && v.last_success && (
          <span>
            {t("上次成功")} {date(v.last_success)}
          </span>
        )}
        {!v.paused && !v.network_paused && !active && next && (
          <span>
            {t("下次调度")} {date(v.next)}
          </span>
        )}
        {v.failed > 0 && (
          <button className="issues" onClick={() => action("issues")}>
            <CircleAlert size={15} />
            {t("来源异常")} {v.failed}
          </button>
        )}
        {v.review > 0 && (
          <button onClick={() => action("review")}>
            {t("待审核")} {v.review}
          </button>
        )}
        {v.network_paused && resume && (
          <button className="resume" onClick={() => action("network")}>
            {t("恢复后台联网")}
          </button>
        )}
        {home && !v.network_paused && v.paused && resume && (
          <button className="resume" onClick={() => action("resume")}>
            {t("恢复采集")}
          </button>
        )}
        {home && (
          <button className="sourceJump" onClick={() => action("sources")}>
            {t("查看来源")}
            <ArrowRight size={15} />
          </button>
        )}
      </div>
      {empty && (
        <small>
          {t(
            v.review
              ? "已有资源等待审核，发布后即可查看。"
              : v.network_paused
                ? "已暂停后台请求，仍可主动搜索。"
                : v.paused
                  ? "恢复后将按已启用的来源自动采集。"
                  : !v.enabled
                    ? "请先在来源页启用自动采集来源。"
                    : !v.healthy
                      ? "暂未收到采集服务的心跳，请稍后重试。"
                      : v.failed
                        ? "部分来源未成功，请查看原因或检查代理设置。"
                        : "首批资源入库后会自动显示在这里。",
          )}
        </small>
      )}
    </div>
  );
}
export function Latest({
  recent,
  go,
  open,
  t,
  clock,
  bytes,
  change,
  cats,
}: {
  clock: number;
  bytes: (value: string) => string;
  change: (patch: Partial<Filter>) => void;
  cats: Facet[];
  recent: Item[];
  go: () => void;
  open: (v: Item) => void;
  t: Translate;
}) {
  return (
    <section className="latest">
      <div>
        <h2>
          <Layers size={19} />
          {t("最近收录")}
        </h2>
        <button onClick={go}>
          {t("全部资源")}
          <ArrowRight size={16} />
        </button>
      </div>
      <section className="results grid recentCards" data-size="32">
        {recent.map((v) => (
          <Result
            key={v.id}
            {...{ v, clock, t, bytes, change }}
            tab="catalog"
            selected={false}
            show={() => open(v)}
            category={cats.find((x) => x.value === v.detail)}
          />
        ))}
      </section>
    </section>
  );
}
export function FeedEditor({
  t,
  close,
  save,
  error,
  local,
}: {
  t: Translate;
  close: () => void;
  save: (name: string, url: string, enabled: boolean) => Promise<boolean>;
  error: string;
  local: boolean;
}) {
  const [busy, setBusy] = useState(false);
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
          if (busy) return;
          const fields = new FormData(e.currentTarget);
          setBusy(true);
          const ok = await save(
            String(fields.get("name")).trim(),
            String(fields.get("url")).trim(),
            fields.get("enabled") === "on",
          );
          setBusy(false);
          if (ok) close();
        }}
      >
        <h2>
          <Rss size={20} /> {t("添加 RSS 来源")}
        </h2>
        {!local && <strong>{t("更改将影响此服务器的所有用户。")}</strong>}
        <label>
          {t("名称")}
          <input autoFocus required name="name" maxLength={80} />
        </label>
        <label>
          {t("公开订阅地址")}
          <input
            type="url"
            required
            maxLength={2048}
            name="url"
            placeholder="https://example.org/feed.xml"
          />
        </label>
        <small>
          {t(
            "仅支持公开 HTTPS 订阅。每 30 分钟检查一次，收录可识别的资源链接。",
          )}
        </small>
        <label className="feedChoice">
          <input name="enabled" type="checkbox" defaultChecked />
          {t("启用此来源，遵循自动采集开关")}
        </label>
        {error && <small role="alert">{error}</small>}
        <div className="actions">
          <button type="button" onClick={close}>
            {t("取消")}
          </button>
          <button disabled={busy} className="primary">
            {t("添加")}
          </button>
        </div>
      </form>
    </dialog>
  );
}
