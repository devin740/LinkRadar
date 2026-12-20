import { useEffect, useRef } from "react";
import {
  ArrowLeft,
  ExternalLink,
  Copy,
  RefreshCw,
  Link2,
  Calendar,
  HardDrive,
  Languages,
  LoaderCircle,
  FileText,
} from "lucide-react";
import type { Page, Item, Filter } from "./bridge";
import { label } from "./Catalog";
import type { Translate } from "./i18n";

type Props = {
  quickSearch?: React.ReactNode;
  item: Item;
  edition: (id: string, title: string) => void;
  t: Translate;
  date: (s: string) => string;
  bytes: (s: string) => string;
  copy: (s: string) => void;
  open: (s: string) => void;
  close: () => void;
  describe: (v: string, t: Translate) => string;
  search: boolean;
  pendingList: boolean;
  details?: Page;
  loading: boolean;
  failed: boolean;
  retry: () => void;
  note: string;
  error: string;
  change: (filter: Partial<Filter>) => void;
  backLabel: string;
  edit?: () => void;
  publish?: () => void;
  check?: (v: Item) => void;
  manage?: () => void;
  full?: () => void;
};
export function ResourceView({
  quickSearch,
  edition,
  item,
  t,
  date,
  bytes,
  copy,
  open,
  close,
  search,
  pendingList,
  details,
  loading,
  failed,
  retry,
  note,
  error,
  change,
  backLabel,
  edit,
  publish,
  check,
  manage,
  full,
}: Props) {
  const v = details?.resource || item,
    links = details?.items || [],
    langs = v.languages?.length ? v.languages : item.languages || [],
    category = v.info?.split(" · ")[0];
  const back = useRef<HTMLButtonElement>(null);
  useEffect(() => {
    back.current?.focus();
  }, []);
  return (
    <main className="resourceView" aria-label={t("资源详情")}>
      <header>
        <button ref={back} onClick={close} aria-label={t("返回")}>
          <ArrowLeft />
          {t(backLabel)}
        </button>
        <span>/</span>
        {t("资源详情")}
        {quickSearch}
        <div className="actions">
          {full && <button onClick={full}>{t("完整详情")}</button>}
          {manage && <button onClick={manage}>{t("资源管理")}</button>}
          {edit && <button onClick={edit}>{t("编辑资源")}</button>}
          {publish && (
            <button className="primary" onClick={publish}>
              {t("发布")}
            </button>
          )}
        </div>
      </header>
      {note && (
        <div role="status" className="toast">
          {note}
        </div>
      )}
      <div className="resourceScroll">
        <article>
          <div className="itemTags">
            {category && <span className="categoryTag">{t(category)}</span>}
            {v.tags?.map((tag) =>
              pendingList ? (
                <span key={tag}>{tag}</span>
              ) : (
                <button key={tag} onClick={() => change({ tag })}>
                  #{tag}
                </button>
              ),
            )}
          </div>
          <h1>{v.title}</h1>
          {!!item.editions?.length && (
            <label className="editionPicker">
              {t(item.chapters ? "章节与版本" : "其他版本")}
              <select
                value={item.id}
                onChange={(event) => {
                  const member = item.editions?.find(
                    (m) => m.value === event.target.value,
                  );
                  if (member) edition(member.value, member.label);
                }}
              >
                {item.editions.map((m) => (
                  <option value={m.value} key={m.value}>
                    {m.label} · {m.count} {t("链接")}
                  </option>
                ))}
              </select>
            </label>
          )}
          <div className="facts">
            {v.date && (
              <span>
                <Calendar />
                {t("收录时间")} · {date(v.date)}
              </span>
            )}
            {!!bytes(v.size) && (
              <span>
                <HardDrive />
                {bytes(v.size)}
              </span>
            )}
            {!!langs.length && (
              <span>
                <Languages />
                {langs.map((l) => label("language", l, t)).join(" · ")}
              </span>
            )}
            {v.origin && !search && !pendingList && (
              <button onClick={() => change({ origin: v.origin })}>
                {t("来源")} · {v.origin.replace(/^web:/, "")}
              </button>
            )}
          </div>
          {v.description && (
            <section className="abstract">
              <h3>
                <FileText />
                {t("资源简介")}
              </h3>
              <p>{v.description}</p>
            </section>
          )}
          {failed ? (
            <p role="alert">
              {error || t("加载失败")}{" "}
              <button onClick={retry}>{t("重试")}</button>
            </p>
          ) : (
            error && <p role="alert">{error}</p>
          )}
          {loading && <LoaderCircle className="spin" />}
          {[true, false].map((current) => {
            const group = links.filter((l) => l.current === current);
            return (
              group.length > 0 && (
                <section key={String(current)}>
                  <h3>
                    <Link2 />
                    {t(
                      current ? "本轮命中" : search ? "其他已收录链接" : "链接",
                    )}{" "}
                    <small>{group.length}</small>
                  </h3>
                  {group.map((l) => (
                    <div key={l.id} className="link">
                      <div>
                        <strong data-drive={l.title}>
                          {label("provider", l.title, t)}
                        </strong>
                        <small className={l.state}>
                          {label("check", l.state, t)} {l.info} {date(l.date)}
                        </small>
                      </div>
                      <code>{l.url}</code>
                      <div className="actions">
                        {l.code && (
                          <button onClick={() => copy(l.code)}>
                            <Copy />
                            {t("提取码")} {l.code}
                          </button>
                        )}
                        <button
                          onClick={() =>
                            copy([l.url, l.code].filter(Boolean).join(" "))
                          }
                        >
                          <Copy />
                          {t("复制")}
                        </button>
                        {check && (
                          <button onClick={() => check(l)}>
                            <RefreshCw />
                            {t("复查")}
                          </button>
                        )}
                        {/^https?:/.test(l.url) && (
                          <button
                            className="primary"
                            onClick={() => open(l.url)}
                          >
                            <ExternalLink />
                            {t("打开")}
                          </button>
                        )}
                      </div>
                    </div>
                  ))}
                </section>
              )
            );
          })}
        </article>
      </div>
    </main>
  );
}
