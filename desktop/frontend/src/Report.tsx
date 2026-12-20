import type { Page, Facet } from "./bridge";
import type { Translate } from "./i18n";

const diagnostics: Record<string, string> = {
  candidates: "候选",
  created: "新增",
  duplicates: "未变化",
  rejected: "拒绝",
  failed_runs: "失败运行",
  submissions: "搜索提交",
  terms: "关键词数",
  requests: "请求",
  started: "启动",
  offline: "离线搜索",
  replays: "复用",
  processed: "已处理",
  changed: "已变更",
  failures: "失败",
  locked: "锁定",
};
export function Report({
  page,
  t,
  describe,
  date,
  bytes,
}: {
  page: Page;
  t: Translate;
  describe: (s: string, t: Translate) => string;
  date: (s: string) => string;
  bytes: (s: string) => string;
}) {
  const pick = (k: string) => page.options?.filter((v) => v.kind === k) || [];
  const hours = page.hourly || [],
    max = Math.max(1, ...hours.map((v) => v.created + v.updated));
  const days = pick("origins"),
    dates = Array.from(new Set(days.map((d) => d.value))).sort();
  const format = (x: Facet) =>
    x.kind === "bytes" || x.kind === "speed"
      ? (bytes(String(x.count)) || "0 B") + (x.kind === "speed" ? "/s" : "")
      : x.count.toLocaleString() + (x.kind === "percent" ? "%" : "");
  function block(title: string, k: string, bars = false) {
    const data = k.split(" ").flatMap(pick);
    if (!data.length) return;
    const top = Math.max(1, ...data.map((x) => x.count));
    return (
      <section key={k}>
        <h3>{t(title)}</h3>
        <dl>
          {data.map((x, i) => (
            <div key={i}>
              <dt title={x.label}>
                {t(diagnostics[x.label] || describe(x.label, t))}
              </dt>
              <dd>{format(x)}</dd>
              {bars && <i style={{ width: (x.count * 100) / top + "%" }} />}
            </div>
          ))}
        </dl>
      </section>
    );
  }
  return (
    <div className="taskReport">
      <section className="trend">
        <div className="trendKey">
          <h3>{t("近 48 小时收录")}</h3>
          <span>{t("新增")}</span>
          <span>{t("更新")}</span>
          <time>{date(page.generated || "")}</time>
        </div>
        <div className="trendBars">
          {hours.map((h) => (
            <div
              key={h.start}
              title={
                date(h.start) +
                " · " +
                t("新增") +
                " " +
                h.created +
                " · " +
                t("更新") +
                " " +
                h.updated
              }
            >
              <i style={{ height: (100 * h.updated) / max + "%" }} />
              <i style={{ height: (100 * h.created) / max + "%" }} />
            </div>
          ))}
        </div>
        <div className="trendAxis">
          {[0, 12, 24, 36, hours.length - 1].map((n) => (
            <time key={n}>{hours[n] && date(hours[n].start)}</time>
          ))}
        </div>
      </section>
      {block("收录与采集", "summary")}
      {block("系统资源", "percent bytes speed system")}
      {block("资源分类", "category", true)}
      {block("链接平台", "provider", true)}
      {block("链接状态", "links", true)}
      {block("近 7 天链接检查", "checks", true)}
      {block("近 24 小时失败", "failures", true)}
      {block("网站来源", "sites", true)}
      {block("近 24 小时采集", "window24")}
      {block("近 7 天采集", "window168")}
      {block("近 24 小时搜索", "search")}
      {block("重新分类", "classifier")}
      {block("数据表", "tables", true)}
      {dates.length > 0 && (
        <section className="trend">
          <h3>{t("近 14 天资源来源")}</h3>
          <table>
            <thead>
              <tr>
                <th>{t("日期")}</th>
                {["网站", "全网爬虫", "联网搜索", "其他"].map((v) => (
                  <th key={v}>{t(v)}</th>
                ))}
              </tr>
            </thead>
            <tbody>
              {dates.reverse().map((d) => (
                <tr key={d}>
                  <td>{d}</td>
                  {days
                    .filter((x) => x.value === d)
                    .map((x) => (
                      <td key={x.label}>{format(x)}</td>
                    ))}
                </tr>
              ))}
            </tbody>
          </table>
        </section>
      )}
      {page.items?.length ? (
        <section className="trend">
          <h3>{t("在线工作进程")}</h3>
          <table>
            <thead>
              <tr>
                <th>{t("编号")}</th>
                <th>{t("开始时间")}</th>
                <th>{t("最近心跳")}</th>
              </tr>
            </thead>
            <tbody>
              {page.items.map((w) => (
                <tr key={w.id}>
                  <td>#{w.id}</td>
                  <td>{date(w.date)}</td>
                  <td>{date(w.updated || "")}</td>
                </tr>
              ))}
            </tbody>
          </table>
        </section>
      ) : null}
    </div>
  );
}
