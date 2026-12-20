import mark from "./mark.svg";
import { X, AlertCircle } from "lucide-react";
import type { Translate } from "./i18n";
export function Logo() {
  return (
    <strong className="brand">
      <img width="36" height="36" src={mark} alt="" />
      <span>LinkRadar</span>
    </strong>
  );
}
export function Radar() {
  return (
    <div className="radar" aria-hidden>
      <span />
      <i />
      <i />
      <i />
      <b />
    </div>
  );
}
export function Message({
  error,
  dismiss,
  t,
}: {
  error: string;
  dismiss: () => void;
  t: Translate;
}) {
  return error ? (
    <div className="message" role="alert">
      <AlertCircle size={17} />
      <span>{error}</span>
      <button onClick={dismiss} aria-label={t("关闭")}>
        <X size={16} />
      </button>
    </div>
  ) : null;
}
export function reason(e: unknown) {
  return e instanceof Error ? e.message : String(e);
}
export const isMac = /Mac/.test(navigator.platform);
