import { useState } from "react";
import { api } from "./bridge";
import type { Translate } from "./i18n";

export function RegistryActions({
  epoch,
  t,
  locale,
  refresh,
}: {
  epoch: string;
  locale: string;
  t: Translate;
  refresh: () => void;
}) {
  const [catalog, setCatalog] = useState(""),
    [id, setID] = useState(""),
    [batch, setBatch] = useState("");
  const [preview, setPreview] = useState(false),
    [busy, wait] = useState(false),
    [result, notify] = useState(""),
    [error, fail] = useState("");
  async function run(action: string) {
    if (busy || (action === "apply" && !preview)) return;
    const value = action === "withdraw" ? batch : id;
    if (
      action !== "dry-run" &&
      !window.confirm(
        t("确认执行此操作？") + " " + (action === "apply" ? result : value),
      )
    )
      return;
    wait(true);
    fail("");
    notify("");
    setPreview(false);
    try {
      const fields = [
        { key: "action", value: action },
        action === "apply" || action === "dry-run"
          ? { key: "catalog", value: catalog }
          : { key: "id", value: value.trim() },
      ];
      if (
        new TextEncoder().encode(JSON.stringify(fields)).length >
        240 * 1024
      ) {
        fail(t("目录过大，请拆分后导入"));
        return;
      }
      const r = await api.Workbench(
        epoch,
        "/admin/registry",
        locale,
        true,
        fields,
      );
      if (r.status === "invalid") {
        fail(r.message || t("操作失败"));
        return;
      }
      notify(r.message || t("操作已完成"));
      if (action === "dry-run") setPreview(true);
      else refresh();
    } catch (e) {
      fail(String(e));
    } finally {
      wait(false);
    }
  }
  return (
    <details className="registry-actions">
      <summary>{t("导入与维护登记目录")}</summary>
      <p>LinkRadar.source-catalog/1.0 · JSON · {t("登记不会自动启用采集")}</p>
      <textarea
        aria-label={t("登记目录")}
        rows={4}
        disabled={busy}
        value={catalog}
        placeholder='{"schema":"LinkRadar.source-catalog/1.0","records":[…]}'
        onChange={(e) => {
          setCatalog(e.target.value);
          setPreview(false);
          notify("");
          fail("");
        }}
      />
      <div>
        <button
          disabled={busy || !catalog.trim()}
          onClick={() => run("dry-run")}
        >
          {t("预览变更")}
        </button>
        <button
          className="primary"
          disabled={busy || !preview}
          onClick={() => run("apply")}
        >
          {t("确认导入")}
        </button>
      </div>
      <div>
        <input
          aria-label={t("登记 ID")}
          placeholder={t("登记 ID")}
          disabled={busy}
          value={id}
          onChange={(e) => setID(e.target.value)}
        />
        <button disabled={busy || !id.trim()} onClick={() => run("lock")}>
          {t("锁定")}
        </button>
        <button disabled={busy || !id.trim()} onClick={() => run("unlock")}>
          {t("解锁")}
        </button>
        <input
          aria-label={t("批次")}
          placeholder={t("批次")}
          disabled={busy}
          value={batch}
          onChange={(e) => setBatch(e.target.value)}
        />
        <button
          disabled={busy || !/^\d+$/.test(batch)}
          onClick={() => run("withdraw")}
        >
          {t("撤回批次")}
        </button>
      </div>
      {result && <p role="status">{result}</p>}
      {error && <p role="alert">{error}</p>}
    </details>
  );
}
