import { useState } from "react";
import { useQueries } from "@tanstack/react-query";
import { Bookmark, History, Search, X } from "lucide-react";
import { api, type Facet, type Filter, type Item } from "./bridge";
import { label, sections } from "./Catalog";
import { plainKeyword } from "./Discovery";
import type { Translate } from "./i18n";

const fields = [
  "category",
  "provider",
  "tag",
  "check",
  "language",
  "origin",
  "fmt",
  "genre",
  "region",
  "year",
  "days",
  "sort",
] as const;
type Criteria = Partial<Pick<Filter, (typeof fields)[number]>>;
type Shortcut = { query: string; criteria: Criteria };
type Collection = { ids: string[]; shortcuts: Shortcut[] };

export function shortcut(
  query: string,
  f: Partial<Filter>,
): Shortcut | undefined {
  if (!plainKeyword(query) || !f || f.engine || f.kind) return;
  const criteria: Criteria = {};
  for (const key of fields) {
    const value = f[key];
    if (!value) continue;
    if (key === "days") {
      if (
        typeof value !== "number" ||
        !Number.isInteger(value) ||
        value < 1 ||
        value > 3650
      )
        return;
      criteria.days = value;
    } else {
      if (
        typeof value !== "string" ||
        !plainKeyword(value.replace(/^web:/, ""))
      )
        return;
      criteria[key] = value;
    }
  }
  return { query, criteria };
}

function load(key: string): Collection {
  try {
    const value = JSON.parse(localStorage.getItem(key) || "null");
    if (Array.isArray(value?.ids) && Array.isArray(value?.shortcuts)) {
      return {
        ids: value.ids.filter(
          (id: unknown) => typeof id === "string" && /^\d+$/.test(id),
        ),
        shortcuts: value.shortcuts
          .map(
            (entry: Shortcut) =>
              typeof entry?.query === "string" &&
              shortcut(entry.query, entry.criteria),
          )
          .filter(Boolean),
      };
    }
  } catch {
    /* Ignore invalid or unavailable device storage. */
  }
  return { ids: [], shortcuts: [] };
}

export function useBookmarks(instance: string, warn: () => void) {
  const key = "bookmarks.v1." + instance;
  const [saved, set] = useState(() => load(key));
  const [history, setHistory] = useState<string[]>([]);
  const [visible, open] = useState(false);
  function save(patch: Partial<Collection>) {
    const next = { ...saved, ...patch };
    try {
      localStorage.setItem(key, JSON.stringify(next));
      set(next);
    } catch {
      warn();
    }
  }
  function toggleId(id: string) {
    save({
      ids: saved.ids.includes(id)
        ? saved.ids.filter((x) => x !== id)
        : [id, ...saved.ids],
    });
  }
  function includes(entry: Shortcut) {
    return saved.shortcuts.some(
      (x) => JSON.stringify(x) === JSON.stringify(entry),
    );
  }
  function toggleShortcut(entry: Shortcut) {
    save({
      shortcuts: includes(entry)
        ? saved.shortcuts.filter(
            (x) => JSON.stringify(x) !== JSON.stringify(entry),
          )
        : [entry, ...saved.shortcuts],
    });
  }
  function remember(id: string) {
    setHistory((old) => [id, ...old.filter((x) => x !== id)].slice(0, 30));
  }
  return {
    ...saved,
    includes,
    toggleId,
    toggleShortcut,
    history,
    remember,
    clear: () => setHistory([]),
    visible,
    open,
  };
}

export function Bookmarks({
  t,
  epoch,
  bookmarks,
  show,
  search,
  recent,
  clearRecent,
  categories,
}: {
  t: Translate;
  epoch: string;
  bookmarks: ReturnType<typeof useBookmarks>;
  show: (v: Item) => void;
  search: (entry: Shortcut) => void;
  recent: string[];
  clearRecent: () => void;
  categories: Facet[];
}) {
  const [section, select] = useState<"favorites" | "searches" | "recent">(
    bookmarks.ids.length
      ? "favorites"
      : bookmarks.shortcuts.length
        ? "searches"
        : "recent",
  );
  const [page, turn] = useState(0);
  const ids =
    section === "favorites"
      ? bookmarks.ids
      : section === "recent"
        ? bookmarks.history
        : [];
  const last = Math.max(0, Math.ceil(ids.length / 6) - 1);
  const current = Math.min(last, page);
  const visible = ids.slice(current * 6, current * 6 + 6);
  // Store only resource IDs. Recheck access before displaying any titles.
  const results = useQueries({
    queries: visible.map((id) => ({
      queryKey: ["bookmark", epoch, id],
      queryFn: () => api.GetResource(epoch, id, "", "", ""),
      retry: false,
      gcTime: 0,
    })),
  });
  const close = () => bookmarks.open(false);
  const run = (entry: Shortcut) => {
    close();
    search(entry);
  };
  return (
    <dialog
      className="bookmarks"
      aria-label={t("收藏与历史")}
      ref={(node) => {
        if (node && !node.open) node.showModal();
      }}
      onCancel={close}
    >
      <header>
        <strong>{t("收藏与历史")}</strong>
        <button aria-label={t("关闭")} onClick={close}>
          <X />
        </button>
      </header>
      <div className="bookmarkTabs">
        {(
          [
            ["favorites", "收藏", Bookmark],
            ["searches", "保存的搜索", Search],
            ["recent", "最近访问", History],
          ] as const
        ).map(([key, name, Icon]) => (
          <button
            key={key}
            aria-pressed={section === key}
            onClick={() => {
              select(key);
              turn(0);
            }}
          >
            <Icon />
            {t(name)}
          </button>
        ))}
      </div>
      <p>
        {t(
          section === "recent"
            ? "仅保留本次会话的记录。"
            : "仅保存在本机。保存的搜索只查询收录库，不会发送通知。",
        )}
      </p>
      {section === "recent" && (
        <div className="bookmarkTabs">
          {recent.map((query) => (
            <button key={query} onClick={() => run({ query, criteria: {} })}>
              {query}
            </button>
          ))}
          {!!(ids.length || recent.length) && (
            <button
              onClick={() => {
                bookmarks.clear();
                clearRecent();
              }}
            >
              {t("清空记录")}
            </button>
          )}
        </div>
      )}
      {section === "searches" &&
        bookmarks.shortcuts.map((entry) => (
          <div key={JSON.stringify(entry)} className="bookmarkRow">
            <button onClick={() => run(entry)}>
              <strong>{entry.query}</strong>
              <small>
                {Object.entries(entry.criteria)
                  .filter(([k]) => k !== "sort")
                  .map(([k, v]) =>
                    k === "days"
                      ? v + " " + t("天内")
                      : label(
                          k,
                          String(v),
                          t,
                          k === "category"
                            ? categories.find(
                                (c) => c.kind === "category" && c.value === v,
                              )?.label || sections.find(([id]) => id === v)?.[1]
                            : undefined,
                        ),
                  )
                  .join(" · ")}
              </small>
            </button>
            <button
              aria-label={t("删除")}
              onClick={() => bookmarks.toggleShortcut(entry)}
            >
              <X />
            </button>
          </div>
        ))}
      {results.map((result, i) => {
        const v = result.data?.resource;
        return (
          <div key={visible[i]} className="bookmarkRow">
            <button
              disabled={!v}
              onClick={() => {
                if (v) {
                  close();
                  show(v);
                }
              }}
            >
              <strong>
                {v?.title || t(result.isPending ? "加载中" : "资源暂不可用")}
              </strong>
            </button>
            {section === "favorites" && (
              <button
                aria-label={t("取消收藏")}
                onClick={() => bookmarks.toggleId(visible[i])}
              >
                <X />
              </button>
            )}
          </div>
        );
      })}
      {!(section === "searches"
        ? bookmarks.shortcuts.length
        : ids.length || (section === "recent" && recent.length)) && (
        <p>{t("暂无记录")}</p>
      )}
      {last > 0 && (
        <div className="bookmarkTabs">
          <button disabled={current === 0} onClick={() => turn(current - 1)}>
            {t("上一页")}
          </button>
          {current + 1} / {last + 1}
          <button disabled={current === last} onClick={() => turn(current + 1)}>
            {t("下一页")}
          </button>
        </div>
      )}
    </dialog>
  );
}
