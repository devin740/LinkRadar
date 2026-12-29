import { useEffect, useMemo, useRef, useState } from "react";
import { Search, X } from "lucide-react";
import { api, type Control } from "./bridge";
import type { Translate } from "./i18n";

type Section = { anchor: string; title: string; words: string; route: string };

// Index only labels and descriptions. Never include form values or API credentials.
function sections(route: string, controls: Control[]) {
  const groups: (Section | undefined)[] = [];
  const titles: boolean[] = [];
  const index: Section[] = [];
  controls.forEach((c, i) => {
    let group = groups[c.parent];
    if (c.role === "group" && c.name && c.style === "panel") {
      group = { anchor: c.name, title: "", words: "", route };
      index.push(group);
    }
    groups[i] = group;
    titles[i] = c.role === "heading" || titles[c.parent];
    if (!group) return;
    if (c.role === "text" && c.text) {
      if (titles[i] && !group.title) group.title = c.text;
      group.words += " " + c.text;
    } else if (
      ["input", "select", "textarea"].includes(c.role) &&
      c.style !== "hidden"
    ) {
      group.words += " " + (c.hint || "") + " " + (c.name || "");
    }
  });
  return index.filter((entry) => entry.title);
}

type Props = {
  t: Translate;
  route: string;
  controls: Control[];
  epoch: string;
  locale: string;
  open: (to: string) => void;
};
export function SettingsFinder({
  t,
  route,
  controls,
  epoch,
  locale,
  open,
}: Props) {
  const [term, setTerm] = useState("");
  const [other, setOther] = useState<Section[]>();
  const [failed, setFailed] = useState(false);
  const input = useRef<HTMLInputElement>(null);
  const local = useMemo(() => sections(route, controls), [route, controls]);
  const querying = !!term.trim();
  const next =
    route === "/admin/settings" ? "/admin/collect" : "/admin/settings";
  useEffect(() => {
    function keys(e: KeyboardEvent) {
      if (
        !e.isComposing &&
        (e.ctrlKey || e.metaKey) &&
        e.key.toLowerCase() === "f"
      ) {
        e.preventDefault();
        input.current?.select();
      }
    }
    window.addEventListener("keydown", keys);
    return () => window.removeEventListener("keydown", keys);
  }, []);
  useEffect(() => {
    if (!querying || other) return;
    let done = false;
    setFailed(false);
    const timeout = setTimeout(() => {
      api
        .Workbench(epoch, next, locale, false, [])
        .then((result) => {
          if (!done) setOther(sections(next, result.controls || []));
        })
        .catch(() => {
          if (!done) setFailed(true);
        });
    }, 250);
    return () => {
      done = true;
      clearTimeout(timeout);
    };
  }, [epoch, locale, next, other, querying]);
  const terms = term.trim().toLowerCase().split(/\s+/);
  const matches = querying
    ? local
        .concat(other || [])
        .filter((entry) =>
          terms.every((word) => entry.words.toLowerCase().includes(word)),
        )
    : [];
  function visit(item: Section) {
    setTerm("");
    open((item.route === route ? "" : item.route) + "#" + item.anchor);
  }
  return (
    <div className="wb-finder">
      <div>
        <Search size={16} />
        <input
          ref={input}
          type="search"
          aria-label={t("查找设置")}
          placeholder={t("查找设置")}
          value={term}
          onChange={(e) => setTerm(e.target.value)}
          onKeyDown={(e) => {
            if (e.nativeEvent.isComposing) return;
            if (e.key === "Enter" && matches.length) visit(matches[0]);
            if (e.key === "Escape" && term) {
              e.stopPropagation();
              e.preventDefault();
              setTerm("");
            }
          }}
        />
        {querying && (
          <button
            type="button"
            aria-label={t("清除")}
            onClick={() => setTerm("")}
          >
            <X size={14} />
          </button>
        )}
      </div>
      {querying && (
        <section aria-live="polite">
          {matches.map((item) => (
            <button
              key={item.route + "#" + item.anchor}
              type="button"
              onClick={() => visit(item)}
            >
              <small>
                {t(item.route === "/admin/collect" ? "采集配置" : "系统设置")}
              </small>
              {item.title}
            </button>
          ))}
          {failed ? (
            <span>{t("仅显示当前页结果")}</span>
          ) : !other ? (
            <span>{t("正在加载")}</span>
          ) : (
            !matches.length && <span>{t("没有匹配的设置")}</span>
          )}
        </section>
      )}
    </div>
  );
}
