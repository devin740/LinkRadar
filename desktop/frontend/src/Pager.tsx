import { ChevronLeft, ChevronRight } from "lucide-react";
import type { Translate } from "./i18n";

export const pageSizes = [
  12, 16, 20, 24, 32, 36, 48, 60, 72, 80, 96, 100, 120, 144, 180, 200,
];
export function pageSize() {
  const n = Number(localStorage.getItem("catalog.size"));
  return pageSizes.includes(n) ? n : n === 30 ? 32 : n === 50 ? 48 : 24;
}
export function pageNumbers(page: number, pages: number) {
  const start = Math.max(1, Math.min(page - 2, pages - 4));
  const result: number[] = [];
  for (let i = start; i <= Math.min(pages, start + 4); i++) result.push(i);
  if (start > 1) result.unshift(1, ...(start > 2 ? [0] : []));
  if (start + 4 < pages) result.push(...(start + 5 < pages ? [0] : []), pages);
  return result;
}
type SizeProps = { t: Translate; size: number; resize: (n: number) => void };
export function PageSize({ t, size, resize }: SizeProps) {
  return (
    <select
      aria-label={t("每页")}
      value={size}
      onChange={(e) => {
        localStorage.setItem("catalog.size", e.target.value);
        resize(Number(e.target.value));
      }}
    >
      {pageSizes.map((n) => (
        <option key={n} value={n}>
          {t("每页")} {n}
        </option>
      ))}
    </select>
  );
}
export function Pager({
  page,
  pages,
  next,
  t,
  size,
  resize,
  showSize,
}: SizeProps & {
  page: number;
  pages: number;
  next: (n: number) => void;
  showSize: boolean;
}) {
  const go = (n: number) => {
    if (Number.isInteger(n) && n >= 1 && n <= pages && n !== page) next(n);
  };
  return (
    <div role="navigation" aria-label={t("分页")} className="bar pager">
      {showSize && <PageSize {...{ t, size, resize }} />}
      {pages > 1 && (
        <>
          <div className="pageLinks">
            <button
              disabled={page <= 1}
              aria-label={t("上一页")}
              onClick={() => go(page - 1)}
            >
              <ChevronLeft />
            </button>
            {pageNumbers(page, pages).map((n, i) =>
              n ? (
                <button
                  key={n}
                  aria-current={n === page ? "page" : undefined}
                  onClick={() => go(n)}
                >
                  {n}
                </button>
              ) : (
                <span key={"gap" + i}>…</span>
              ),
            )}
            <button
              disabled={page >= pages}
              aria-label={t("下一页")}
              onClick={() => go(page + 1)}
            >
              <ChevronRight />
            </button>
          </div>
          <form
            key={page}
            onSubmit={(e) => {
              e.preventDefault();
              go(Number(new FormData(e.currentTarget).get("page")));
            }}
          >
            <input
              type="number"
              name="page"
              aria-label={t("跳转页码")}
              defaultValue={page}
              min={1}
              max={pages}
              required
            />{" "}
            / {pages}
            <button type="submit">{t("跳转")}</button>
          </form>
        </>
      )}
    </div>
  );
}
