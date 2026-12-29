import { Avatar } from "./Avatar";
import {
  useEffect,
  useLayoutEffect,
  useRef,
  useState,
  type ReactNode,
  type FormEvent,
} from "react";
import {
  Activity,
  ArrowLeft,
  BookOpen,
  Boxes,
  Check,
  ChevronRight,
  CircleAlert,
  Database,
  FolderTree,
  Globe2,
  Layers,
  LayoutDashboard,
  Link2,
  PanelsTopLeft,
  Radio,
  RefreshCw,
  ScrollText,
  Settings2,
  SquareCheck,
  X,
  ExternalLink,
} from "lucide-react";
import {
  api,
  type Session,
  type Control,
  type Page,
  type Field,
} from "./bridge";
import type { Translate } from "./i18n";
import { RegistryActions } from "./RegistryActions";
import { SettingsFinder } from "./SettingsFinder";
import { captureDrafts, restoreDrafts, type Drafts } from "./settingDrafts";
import "./workbench.css";

const destinations = [
  ["/admin", "仪表盘", LayoutDashboard],
  ["/admin/resources", "资源管理", Layers],
  ["/admin/categories", "分类与规则", FolderTree],
  ["/admin/sites", "网站管理", Globe2],
  ["/admin/add-site", "添加网站", Link2],
  ["/admin/collect", "采集配置", Settings2],
  ["/admin/sources", "来源管理", Radio],
  ["/admin/registry", "来源登记", BookOpen],
  ["/admin/jobs", "任务队列", SquareCheck],
  ["/admin/events", "事件日志", ScrollText],
  ["/admin/integrations", "集成状态", Boxes],
  ["/admin/backups", "数据备份", Database],
  ["/admin/settings", "系统设置", Settings2],
  ["/status", "运行状态", Activity],
  ["/ai", "AI 接入", Boxes],
] as const;
type Props = {
  quickSearch?: ReactNode;
  embedded?: "settings" | "detail" | "status";
  children?: ReactNode;
  initial: string;
  epoch: string;
  instance: Session;
  locale: string;
  t: Translate;
  close: () => void;
  changed: () => void;
  goNative: (
    dest: "settings" | "searches" | "code" | "sites",
    category?: string,
  ) => void;
};
type Visit = { route: string; y: number };

// Track each edited group independently. Saving the last edited group must
// still warn about drafts elsewhere on the same workbench page.
function hasChanges(form: HTMLFormElement) {
  return Array.from(form.elements).some((node) => {
    if (node instanceof HTMLInputElement) {
      if (node.disabled || node.type === "hidden") return false;
      if (node.type === "radio" || node.type === "checkbox")
        return node.checked !== node.defaultChecked;
      return node.validity.badInput || node.value !== node.defaultValue;
    }
    if (node instanceof HTMLTextAreaElement)
      return node.value !== node.defaultValue;
    if (node instanceof HTMLSelectElement) {
      const initial = Array.from(node.options).findIndex(
        (o) => o.defaultSelected,
      );
      return node.selectedIndex !== Math.max(0, initial);
    }
    return false;
  });
}

export function Workbench({
  quickSearch,
  initial,
  embedded,
  children: deviceSettings,
  epoch,
  instance,
  locale,
  t,
  close,
  changed,
  goNative,
}: Props) {
  const [page, setPage] = useState<Page>();
  const [route, setRoute] = useState(initial);
  const [pending, wait] = useState(false);
  const [error, fail] = useState("");
  const [notice, notify] = useState("");
  const [render, reset] = useState(0);
  const history = useRef<Visit[]>([]);
  const sequence = useRef(0),
    panel = useRef<HTMLDivElement>(null),
    modal = useRef<HTMLDialogElement>(null);
  const editing = useRef(new Set<HTMLFormElement>());
  const [automatic, setAutomatic] = useState(true);
  const [period, setPeriod] = useState("hours"),
    [series, setSeries] = useState("");
  const guideField =
    initial === "/admin/collect#seeds" || initial === "/admin/collect#crawler"
      ? "seeds"
      : initial === "/admin/collect#engines"
        ? "custom_search"
        : "";
  const landed = useRef(false);
  // Wait for React to commit the workspace fields. The response can arrive
  // before the dialog content mounts, especially during first-run setup.
  useLayoutEffect(() => {
    if (!guideField || landed.current || pending || !page || !panel.current)
      return;
    landed.current = true;
    const input = panel.current.querySelector<HTMLTextAreaElement>(
      "textarea[name=" + guideField + "]",
    );
    if (!input) {
      jump(initial, 0);
      return;
    }
    const fold = input.closest("details");
    if (fold) fold.open = true;
    input.scrollIntoView({ block: "center" });
    input.focus({ preventScroll: true });
  }, [guideField, initial, page, pending]);
  const tickPath = route.split(/[?#]/)[0];
  const prefs = ["/admin/settings", "/admin/collect"].includes(tickPath);
  const seedView =
    tickPath === "/admin/sources" || tickPath === "/admin/add-site";
  const restoring = useRef<Drafts | undefined>(undefined);
  function track(form: HTMLFormElement) {
    if (hasChanges(form)) {
      editing.current.add(form);
      form.dataset.pending = t("未保存");
    } else {
      editing.current.delete(form);
      delete form.dataset.pending;
    }
  }
  useLayoutEffect(() => {
    const drafts = restoring.current;
    restoring.current = undefined;
    if (drafts && panel.current && !restoreDrafts(panel.current, drafts, track))
      fail(t("设置项已变化，请检查未保存的内容"));
  }, [render]);
  const interval = seedView
    ? 15
    : ["/admin/jobs", "/admin/events", "/admin/backups"].includes(tickPath) ||
        tickPath.startsWith("/admin/runs/")
      ? 10
      : ["/admin", "/status"].includes(tickPath)
        ? 30
        : 0;
  const managing = instance.permissions?.includes("workspace:manage");
  const allowLeave = () =>
    editing.current.size === 0 || window.confirm(t("放弃未保存的修改？"));
  function dismiss() {
    if (!pending && allowLeave()) {
      sequence.current++;
      close();
    }
  }
  function jump(target: string, y: number) {
    const box = panel.current;
    if (!box) return;
    const anchor = target.split("#")[1];
    const el =
      anchor &&
      Array.from(box.querySelectorAll<HTMLElement>("[data-anchor]")).find(
        (v) => v.dataset.anchor === anchor,
      );
    if (el) {
      for (let p = el.parentElement; p && p !== box; p = p.parentElement) {
        if (p instanceof HTMLDetailsElement) p.open = true;
      }
      const fold = el.querySelector(":scope > details");
      if (fold instanceof HTMLDetailsElement) fold.open = true;
      el.scrollIntoView({ block: "start" });
    } else box.scrollTop = y;
  }
  async function load(
    target: string,
    mode: "open" | "back" | "refresh" | "apply" | "auto" | "first" = "open",
    fields: Field[] = [],
    drafts?: Drafts,
  ) {
    if (mode === "open" && target.startsWith("#")) {
      if (!pending) jump(target, 0);
      return;
    }
    const passive = mode === "auto";
    if (
      mode !== "first" &&
      (pending || (mode !== "apply" && !passive && !allowLeave()))
    )
      return;
    // Keep catalog navigation in the native list, including links from details.
    const [path, query] = target.split(/[?#]/);
    if (path === "/code" || path === "/code/rank" || path === "/sites") {
      goNative(
        path === "/sites" ? "sites" : "code",
        new URLSearchParams(query).get("cat") || "",
      );
      return;
    }
    if (target === "/device") {
      sequence.current++;
      history.current = [];
      editing.current.clear();
      fail("");
      notify("");
      setPage(undefined);
      setRoute(target);
      wait(false);
      return;
    }
    if (instance.local && target === "/ai") {
      if (embedded === "settings") {
        void load("/device");
        requestAnimationFrame(() => {
          const box =
            document.querySelector<HTMLDetailsElement>("#local-access");
          if (box) {
            box.open = true;
            box.scrollIntoView();
          }
        });
        return;
      }
      goNative("settings");
      return;
    }
    const y = panel.current?.scrollTop || 0;
    const ticket = ++sequence.current;
    if (!passive) {
      fail("");
      notify("");
      wait(true);
    }
    try {
      const result = await api.Workbench(
        epoch,
        target,
        locale,
        mode === "apply",
        fields,
      );
      if (
        sequence.current !== ticket ||
        (passive &&
          (editing.current.size > 0 ||
            (seedView && Array.from(panel.current?.querySelectorAll("form") || []).some(hasChanges)) ||
            document.hidden ||
            (panel.current?.contains(document.activeElement) &&
              document.activeElement?.matches("input,textarea,select"))))
      )
        return;
      if (result.status === "invalid")
        throw new Error(result.message || t("设置无效"));
      if (passive) fail("");
      const next = result.route || target;
      if (
        page &&
        next !== route &&
        (mode === "open" ||
          (mode === "apply" && next.split("#")[0] !== route.split("#")[0]))
      ) {
        history.current.push({ route, y });
        if (history.current.length > 40) history.current.shift();
      }
      const offset =
        mode === "back"
          ? history.current.pop()?.y || 0
          : passive
            ? panel.current?.scrollTop || 0
            : mode === "refresh" || (mode === "apply" && route === next)
              ? y
              : 0;
      restoring.current = drafts;
      editing.current.clear();
      setPage(result);
      setRoute(next);
      reset((v) => v + 1);
      if (mode === "apply") {
        notify(result.message || t("操作已完成"));
        changed();
      }
      requestAnimationFrame(() => {
        if (sequence.current !== ticket) return;
        if (mode === "first" && guideField) return;
        if (mode === "open" && next.includes("?") && !next.includes("#")) {
          if (next.startsWith("/admin/categories?")) {
            jump("#rules", 0);
            return;
          }
          if (next.startsWith("/admin/collect?")) {
            jump("#sites", 0);
            return;
          }
        }
        if (
          mode === "back" ||
          mode === "refresh" ||
          passive ||
          (mode === "apply" && route === next)
        ) {
          if (panel.current) panel.current.scrollTop = offset;
        } else jump(next, offset);
      });
    } catch (e) {
      if (sequence.current === ticket) fail(String(e));
    } finally {
      if (!passive && sequence.current === ticket) wait(false);
    }
  }
  useEffect(() => {
    const dialog = modal.current;
    if (dialog && !dialog.open) dialog.showModal();
    void load(initial, "first");
    return () => {
      sequence.current++;
    };
  }, [initial, epoch, locale]);

  useEffect(() => {
    if (!page || !automatic || !interval || pending) return;
    let refreshing = false;
    const timer = setInterval(async () => {
      const focused =
        panel.current?.contains(document.activeElement) &&
        document.activeElement?.matches("input,textarea,select");
      if (
        refreshing ||
        editing.current.size > 0 ||
        document.hidden ||
        focused ||
        (seedView &&
          Array.from(panel.current?.querySelectorAll("form") || []).some(
            hasChanges,
          ))
      )
        return;
      refreshing = true;
      try {
        await load(route, "auto");
      } finally {
        refreshing = false;
      }
    }, interval * 1000);
    return () => clearInterval(timer);
  }, [route, page, pending, automatic, interval]);
  useEffect(() => {
    if (!embedded) return;
    const protect = (e: MouseEvent) => {
      if (
        (e.target as Element)?.closest?.(".app>nav button") &&
        !allowLeave()
      ) {
        e.stopPropagation();
        e.preventDefault();
      }
    };
    document.addEventListener("click", protect, true);
    return () => document.removeEventListener("click", protect, true);
  }, [embedded, t]);
  const all = page?.controls || [];
  const branches = new Map<number, number[]>();
  all.forEach((c, i) => {
    if (c.parent >= i) return;
    const list = branches.get(c.parent) || [];
    list.push(i);
    branches.set(c.parent, list);
  });
  function submit(e: FormEvent<HTMLFormElement>, c: Control) {
    e.preventDefault();
    const button = (e.nativeEvent as SubmitEvent)
      .submitter as HTMLButtonElement | null;
    const drafts =
      prefs && c.value === "apply"
        ? captureDrafts(editing.current, e.currentTarget)
        : undefined;
    if (
      c.value === "apply" &&
      !drafts &&
      [...editing.current].some((form) => form !== e.currentTarget) &&
      !allowLeave()
    )
      return;
    const data = new FormData(e.currentTarget);
    if (button?.name) data.append(button.name, button.value);
    const target = c.target || route.split("?")[0];
    const fields: Field[] = [];
    data.forEach((v, key) => fields.push({ key, value: String(v) }));
    if (c.value !== "apply") {
      const q = new URLSearchParams();
      fields.forEach((x) => q.append(x.key, x.value));
      const [path, hash] = target.split("#");
      void load(path.split("?")[0] + "?" + q + (hash ? "#" + hash : ""));
      return;
    }
    if (target === "/admin/resources/bulk" && !data.getAll("id").length) {
      fail(t("请先选择资源"));
      return;
    }
    const question =
      button?.dataset.confirm ||
      c.confirm ||
      (["reset", "split"].includes(String(data.get("section"))) ||
      target.endsWith("/split") ||
      data.has("clear_ai_token") ||
      data.has("clear_token")
        ? t("确认执行此操作？")
        : "");
    if (
      (question ||
        [
          "merge",
          "delete",
          "hide",
          "split",
          "reset",
          "reclassify_all",
          "delete_rule",
          "delete_category",
        ].includes(String(data.get("action")))) &&
      !window.confirm(question || t("确认执行此操作？"))
    )
      return;
    if (target === "/admin/categories" || target === "/admin/collect")
      fields.push({ key: "_view", value: route });
    void load(target, "apply", fields, drafts);
  }

  function renderNode(i: number, depth = 0): ReactNode {
    if (depth > 56) return null;
    const c = all[i],
      ids = branches.get(i) || [];
    const children = () => ids.map((n) => renderNode(n, depth + 1));
    const cls = "wb-" + (c.style || "plain");
    const hint = c.hint || undefined;

    const label = hint || c.text || undefined;
    const field = {
      name: c.name,
      required: c.required,
      disabled: c.disabled,
      "aria-label": label,
    };
    switch (c.role) {
      case "series": {
        const data = ids.map((id) => all[id]),
          points = data.filter((x) => x.role === "points");
        const current = points.find((x) => x.name === series) || points[0];
        const labels =
          data
            .find((x) => x.role === "axis" && x.name === period)
            ?.value?.split("|") || [];
        const values = (
          (period === "days" ? current?.hint : current?.value) || ""
        )
          .slice(1, -1)
          .trim()
          .split(/\s+/)
          .map(Number);
        const peak = Math.max(1, ...values);
        return (
          <section key={i} className="wb-panel timePanel">
            <div className="wb-panel-head">
              <div className="wb-title h2">{c.text}</div>
              <small>UTC+8</small>
              <select
                aria-label={t("资源语言")}
                value={current?.name || ""}
                onChange={(e) => setSeries(e.target.value)}
              >
                {points.map((p) => (
                  <option key={p.name || "all"} value={p.name || ""}>
                    {p.text}
                  </option>
                ))}
              </select>
            </div>
            <div className="periodSwitch">
              {["hours", "days"].map((k) => (
                <button
                  key={k}
                  aria-pressed={period === k}
                  onClick={() => setPeriod(k)}
                >
                  {t(k === "hours" ? "按小时" : "按天")}
                </button>
              ))}
            </div>
            <div className="periodRows" key={period + series} tabIndex={0}>
              {labels.map((stamp, n) => (
                <div key={stamp}>
                  <time>{stamp}</time>
                  <i className="wb-meter">
                    <i
                      style={{ width: ((values[n] || 0) * 100) / peak + "%" }}
                    />
                  </i>
                  <strong>{(values[n] ?? 0).toLocaleString()}</strong>
                </div>
              ))}
            </div>
          </section>
        );
      }
      case "avatar":
        return (
          <Avatar
            key={i}
            path={c.target}
            epoch={instance.site_icons ? epoch : undefined}
            name={c.text || ""}
          />
        );
      case "text":
        return c.text + " ";
      case "heading":
        return (
          <div key={i} className={"wb-title " + c.value}>
            {children()}
          </div>
        );
      case "bold":
        return (
          <strong key={i} className={cls}>
            {children()}
          </strong>
        );
      case "inline":
        return (
          <span
            key={i}
            title={hint}
            className={cls}
            data-level={c.style === "live-badge" ? c.name : undefined}
          >
            {children()}
          </span>
        );
      case "break":
        return <br key={i} />;
      case "code":
        return <pre key={i}>{c.text}</pre>;
      case "details":
        return (
          <details key={i} className={cls} open={c.checked}>
            {children()}
          </details>
        );
      case "summary":
        return <summary key={i}>{children()}</summary>;
      case "table":
        return (
          <div
            key={i}
            className="wb-scroll"
            tabIndex={embedded === "status" ? 0 : undefined}
          >
            <table>
              <tbody>{children()}</tbody>
            </table>
          </div>
        );
      case "record":
        return <tr key={i}>{children()}</tr>;
      case "cell":
        return c.checked ? (
          <th key={i}>{children()}</th>
        ) : (
          <td key={i} colSpan={Number(c.max) || 1} className={cls}>
            {children()}
          </td>
        );
      case "label":
        return (
          <label key={i} className={cls}>
            {children()}
          </label>
        );
      case "copy":
        return (
          <button
            type="button"
            key={i}
            onClick={() =>
              api
                .Copy(c.value || "")
                .then(() => notify(t("复制成功")))
                .catch((e) => fail(String(e)))
            }
          >
            {c.text || t("复制")}
          </button>
        );
      case "external":
        return (
          <button
            key={i}
            type="button"
            className="wb-link"
            title={c.target}
            onClick={() => {
              if (c.target && confirm(t("打开链接") + "?\n" + c.target))
                void api.OpenLink(c.target).catch((e) => fail(String(e)));
            }}
          >
            {children()}
            <ExternalLink />
          </button>
        );
      case "link": {
        const dest = c.target || "";
        if (dest.split("?")[0] === "/admin/saved") return null;
        const download = dest.match(/^\/admin\/(backups|samples)\/([^/]+)$/);
        if (download && managing) {
          return (
            <button
              key={i}
              type="button"
              className="wb-link"
              onClick={async () => {
                try {
                  const kind = download[1] === "backups" ? "backup" : "sample";
                  await api.SaveArchive(
                    epoch,
                    kind,
                    decodeURIComponent(download[2]),
                  );
                  notify(t("导出完成"));
                } catch (e) {
                  fail(String(e));
                }
              }}
            >
              {children()}
            </button>
          );
        }
        if (dest.startsWith("#"))
          return (
            <button
              type="button"
              key={i}
              className="wb-link"
              onClick={() => void load(dest)}
            >
              {children()}
            </button>
          );
        if (dest === "/search")
          return (
            <button
              key={i}
              type="button"
              className="wb-link"
              onClick={() => {
                if (!pending && allowLeave()) goNative("searches");
              }}
            >
              {children()}
            </button>
          );
        if (
          !/^\/(admin(?:\/|$|\?)|sites\b|code\b|c\/|r\/|status\b|ai\b)/.test(
            dest,
          ) ||
          /^\/admin\/(login|logout|password|samples|backups\/)/.test(dest)
        )
          return <span key={i}>{children()}</span>;
        return (
          <button
            key={i}
            type="button"
            title={hint}
            className={"wb-link " + cls}
            onClick={() => void load(dest)}
          >
            {children()}
          </button>
        );
      }
      case "form":
        return (
          <form
            key={i}
            className={cls}
            data-target={c.target}
            autoComplete="off"
            onSubmit={(e) => submit(e, c)}
            onChange={(e) => {
              if (c.value === "apply" && c.target !== "/admin/resources/bulk") {
                track(e.currentTarget);
              }
            }}
          >
            {children()}
          </form>
        );
      case "input": {
        if (c.style === "hidden")
          return (
            <input key={i} type="hidden" name={c.name} value={c.value || ""} />
          );
        if (c.style === "checkbox" || c.style === "radio")
          return (
            <input
              key={i}
              {...field}
              type={c.style}
              value={c.value}
              defaultChecked={c.checked}
              onChange={(e) => {
                if (!c.target) return;
                const box = e.currentTarget;
                box.form
                  ?.querySelectorAll<HTMLInputElement>('input[type="checkbox"]')
                  .forEach((v) => {
                    if (v.name === c.target && !v.disabled)
                      v.checked = box.checked;
                  });
              }}
            />
          );
        return (
          <input
            key={i}
            {...field}
            autoComplete={c.style === "password" ? "new-password" : "off"}
            defaultValue={c.value || ""}
            type={
              ["password", "number", "url", "email", "date", "search"].includes(
                c.style || "",
              )
                ? c.style
                : "text"
            }
            min={c.min}
            max={c.max}
            step={c.step || undefined}
            pattern={c.pattern || undefined}
            placeholder={c.text}
          />
        );
      }
      case "textarea":
        return (
          <textarea
            key={i}
            {...field}
            rows={c.name === "config" ? 8 : 4}
            placeholder={c.text}
            defaultValue={c.value}
          />
        );
      case "select": {
        const select = ids.map((n) => all[n]).find((x) => x.checked);
        return (
          <select key={i} {...field} defaultValue={select?.value}>
            {children()}
          </select>
        );
      }
      case "option":
        return (
          <option key={i} value={c.value || ""} disabled={c.disabled}>
            {c.text}
          </option>
        );
      case "submit":
        return (
          <button
            key={i}
            type="submit"
            name={c.name}
            value={c.value}
            className={cls}
            data-confirm={c.confirm}
            title={hint}
            disabled={pending || c.disabled}
          >
            {c.text || t("确定")}
          </button>
        );
      case "trend": {
        const points = c.value || "";
        return /^[0-9., ]+$/.test(points) ? (
          <svg
            key={i}
            className="wb-trend"
            viewBox="-4 -2 104 32"
            aria-label={c.text}
            role="img"
          >
            <title>{c.text}</title>
            <polyline
              fill="none"
              stroke="currentColor"
              strokeWidth={1.7}
              points={points}
            />
          </svg>
        ) : null;
      }
      case "meter":
        return (
          <i key={i} className="wb-meter">
            <i
              style={{
                width: Math.min(100, Math.max(0, Number(c.value))) + "%",
              }}
            />
          </i>
        );
      case "group":
        if (c.style === "gauge") {
          const pct = Number.parseFloat(c.value || "0");
          return (
            <div
              key={i}
              className={cls}
              data-level={c.name}
              style={
                {
                  "--usage":
                    (Number.isFinite(pct)
                      ? Math.max(0, Math.min(pct, 100))
                      : 0) + "%",
                } as React.CSSProperties
              }
            >
              {children()}
            </div>
          );
        }
        if (c.style === "hc-cols") {
          const values = ids.map((n) => (all[n].text || "").split("|"));
          const max = Math.max(
            1,
            ...values.map(
              (parts) => Number(parts[2] || 0) + Number(parts[4] || 0),
            ),
          );
          return (
            <div
              className="wb-chart"
              role="img"
              aria-label={t("每小时新增与更新")}
              key={i}
            >
              {values.map((v, k) => (
                <div key={k} title={v.join(" · ")}>
                  <span
                    style={{ height: (Number(v[4] || 0) * 100) / max + "%" }}
                  />
                  <b
                    style={{ height: (Number(v[2] || 0) * 100) / max + "%" }}
                  />
                </div>
              ))}
            </div>
          );
        }
        return (
          <div key={i} className={cls} data-anchor={c.name}>
            {children()}
          </div>
        );
      default:
        return null;
    }
  }
  const activePath = route.split(/[?#]/)[0];
  const active = destinations
    .filter(
      ([p]) =>
        p === activePath || (p !== "/admin" && activePath.startsWith(p + "/")),
    )
    .sort((a, b) => b[0].length - a[0].length)[0];
  const device = activePath === "/device";
  const detail = embedded === "detail";
  const heading = detail
    ? initial.startsWith("/sites/")
      ? "网站详情"
      : "项目详情"
    : embedded === "status"
      ? "运行状态"
      : "设置";
  const contents = (
    <div className="wb-shell">
      <div className="wb-head">
        {detail ? (
          <button onClick={dismiss} aria-label={t("返回列表")}>
            <ArrowLeft />
            {t("返回")}
          </button>
        ) : embedded === "status" ? (
          <Activity />
        ) : (
          <PanelsTopLeft />
        )}
        {embedded !== "settings" && <strong>{t(heading)}</strong>}
        {embedded !== "status" && !detail && (
          <>
            {embedded !== "settings" && <ChevronRight />}
            <span>{t(device ? "桌面偏好" : active?.[1] || "完整详情")}</span>
          </>
        )}
        {detail && quickSearch}
        {!detail && (
          <small>
            {instance.local ? t("本机") : "NAS"} ·{" "}
            {instance.instance_id.slice(0, 8)}
          </small>
        )}
        {interval > 0 && (
          <label className="wb-auto">
            <input
              type="checkbox"
              aria-label={t("自动刷新")}
              checked={automatic}
              onChange={(e) => setAutomatic(e.target.checked)}
            />
            {t("自动刷新")} · {interval}s
          </label>
        )}
        {!device && (
          <>
            <button
              aria-label={t("返回")}
              title={t("返回")}
              disabled={pending || !history.current.length}
              onClick={() => void load(history.current.at(-1)!.route, "back")}
            >
              <ArrowLeft />
            </button>
            <button
              aria-label={t("刷新")}
              title={t("刷新")}
              disabled={pending}
              onClick={() => void load(route, "refresh")}
            >
              <RefreshCw className={pending ? "spin" : ""} />
            </button>
          </>
        )}
        {!embedded && (
          <button aria-label={t("关闭")} onClick={dismiss}>
            <X />
          </button>
        )}
      </div>
      {!detail && embedded !== "status" && (
        <div className="wb-menu">
          {deviceSettings && (
            <button
              data-page="/device"
              disabled={pending}
              aria-current={device ? "page" : undefined}
              onClick={() => void load("/device")}
            >
              <Settings2 />
              {t("桌面偏好")}
            </button>
          )}
          {destinations.map(([path, title, Icon]) =>
            (!managing && path.startsWith("/admin")) ||
            path === "/status" ? null : (
              <button
                type="button"
                key={path}
                data-page={path}
                disabled={pending}
                aria-current={active?.[0] === path ? "page" : undefined}
                onClick={() => void load(path)}
              >
                <Icon />
                {t(instance.local && path === "/ai" ? "本机接入" : title)}
              </button>
            ),
          )}
        </div>
      )}
      <div className="wb-stage">
        {prefs && page && (
          <SettingsFinder
            key={[epoch, locale, tickPath].join(":")}
            t={t}
            route={tickPath}
            controls={all}
            epoch={epoch}
            locale={locale}
            open={(to) => void load(to)}
          />
        )}
        {(error || notice) && (
          <div className="wb-message" role={error ? "alert" : "status"}>
            {error ? <CircleAlert /> : <Check />}
            {error || notice}
            <button
              aria-label={t("关闭")}
              onClick={() => {
                fail("");
                notify("");
              }}
            >
              <X />
            </button>
          </div>
        )}
        {pending && !page && (
          <div className="wb-wait">
            <RefreshCw className="spin" />
            {t("正在加载")}
          </div>
        )}
        {device ? (
          deviceSettings
        ) : (
          <div
            ref={panel}
            className="wb-content"
            aria-busy={pending}
            inert={pending}
          >
            {activePath === "/admin/registry" &&
              managing &&
              instance.indexed_search && (
                <RegistryActions
                  t={t}
                  epoch={epoch}
                  locale={locale}
                  refresh={() => void load(route, "refresh")}
                />
              )}
            <div className="wb-fields" key={render}>
              {activePath.startsWith("/admin/sources/") && (
                <div className="wb-note">
                  {t("高级配置只展示可编辑的非敏感字段，保存时保留其他字段。")}
                </div>
              )}
              {branches.get(-1)?.map((n) => renderNode(n))}
            </div>
          </div>
        )}
      </div>
    </div>
  );
  return embedded ? (
    <section
      className={"workbench embedded " + embedded + "Board"}
      aria-label={t(heading)}
    >
      {contents}
    </section>
  ) : (
    <dialog
      ref={modal}
      className="workbench"
      aria-label={t(heading)}
      onCancel={(e) => {
        e.preventDefault();
        dismiss();
      }}
    >
      {contents}
    </dialog>
  );
}
