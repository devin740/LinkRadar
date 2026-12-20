import { useState } from "react";
import { useQuery } from "@tanstack/react-query";
import { Database, ExternalLink, ArrowLeft } from "lucide-react";
import { api, type Item } from "./bridge";
import type { Translate } from "./i18n";

// Query the durable indexes independently. Live result polling and pagination
// must never resubmit a query or overwrite a page the user is reading.
export function IndexPanel({
  preview = false,
  epoch,
  id,
  prefer,
  t,
  open,
}: {
  preview?: boolean;
  epoch: string;
  id: string;
  prefer: string;
  t: Translate;
  open: (url: string) => void;
}) {
  const [visible, setVisible] = useState(false),
    [page, turn] = useState(1),
    [resource, select] = useState<Item>();
  const index = useQuery({
    queryKey: ["index", epoch, id, prefer, page],
    enabled: visible || preview,
    staleTime: 60000,
    refetchOnWindowFocus: false,
    queryFn: () =>
      api.List(epoch, "searchIndex", id, {
        page,
        prefer,
        version: "",
        category: "",
        tag: "",
        provider: "",
        check: "",
        sort: "",
      }),
  });
  const detail = useQuery({
    queryKey: ["index-detail", epoch, id, resource?.id],
    enabled: visible && !!resource,
    queryFn: () => api.GetResource(epoch, resource!.id, "", "", ""),
  });
  const data = index.data,
    refs = data?.references || [],
    local = data?.items || [];
  const close = () => {
    setVisible(false);
    select(undefined);
  };
  return (
    <>
      {preview ? (
        <div className="indexMatches">
          {!!(refs.length + local.length) && (
            <h4>
              {t("索引资料")} · {t("仅供查阅，不计入资源数量。")}
            </h4>
          )}
          {local.slice(0, 4).map((x) => (
            <button
              key={x.id}
              onClick={() => {
                select(x);
                setVisible(true);
              }}
            >
              <Database />
              {x.title}
            </button>
          ))}
          {refs.slice(0, 4).map((x, i) => (
            <button key={i} onClick={() => open(x.url)}>
              <ExternalLink />
              {x.title}
            </button>
          ))}
        </div>
      ) : (
        <button onClick={() => setVisible(true)}>
          <Database />
          {t("索引资料")}
        </button>
      )}
      {visible && (
        <dialog
          className="planDialog references indexPanel"
          ref={(el) => {
            if (el && !el.open) el.showModal();
          }}
          onCancel={close}
          onKeyDown={(e) => e.stopPropagation()}
        >
          <h3>
            {resource ? (
              <>
                <button
                  onClick={() => select(undefined)}
                  aria-label={t("返回")}
                >
                  <ArrowLeft />
                </button>
                {resource.title}
              </>
            ) : (
              t("索引资料")
            )}
          </h3>
          <p>{t("仅供查阅，不计入资源数量。")}</p>
          {(resource ? detail : index).isFetching && <p>{t("正在加载")}</p>}
          {(resource ? detail : index).error && (
            <p role="alert">{String((resource ? detail : index).error)}</p>
          )}
          {resource ? (
            detail.data?.items?.map((v) => (
              <button key={v.id} onClick={() => void api.Copy(v.url)}>
                <span>
                  {t("复制链接")} · {v.title}
                  <small>{v.url}</small>
                </span>
              </button>
            ))
          ) : (
            <>
              {!!local.length && <h4>{t("本机收录库")}</h4>}
              {local.map((v) => (
                <button key={v.id} onClick={() => select(v)}>
                  <Database />
                  <span>
                    {v.title}
                    <small>{v.info}</small>
                  </span>
                </button>
              ))}
              {!!refs.length && <h4>{t("出版信息")}</h4>}
              {refs.map((v) => (
                <button key={v.url} onClick={() => open(v.url)}>
                  <ExternalLink />
                  <span>
                    {v.title}
                    <small>{v.info}</small>
                  </span>
                </button>
              ))}
              {data && !refs.length && !local.length && (
                <p>{t("没有匹配的索引资料")}</p>
              )}
            </>
          )}
          <footer>
            {!resource && (
              <>
                <button disabled={page <= 1} onClick={() => turn(page - 1)}>
                  {t("上一页")}
                </button>
                {page}
                <button
                  disabled={!data || data.pages <= page}
                  onClick={() => turn(page + 1)}
                >
                  {t("下一页")}
                </button>
              </>
            )}
            <button onClick={close}>{t("关闭")}</button>
          </footer>
        </dialog>
      )}
    </>
  );
}
