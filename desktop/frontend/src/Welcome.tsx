import { useState } from "react";
import { ArrowRight, Monitor, Server, LoaderCircle } from "lucide-react";
import { remember } from "./connection";
import { api, type Session } from "./bridge";
import { Logo, Message, Radar, reason } from "./ui";
import { languages, translator, type Translate } from "./i18n";
export function LanguageSetup({
  current,
  confirm,
}: {
  current: string;
  confirm: (value: string) => void;
}) {
  const [value, choose] = useState(current);
  const t = translator(value);
  return (
    <main className="languageSetup">
      <form
        onSubmit={(e) => {
          e.preventDefault();
          confirm(value);
        }}
        lang={value}
      >
        <div className="welcomeBrand">
          <Logo />
          <Radar />
        </div>
        <h1>{t("欢迎使用 LinkRadar")}</h1>
        <p>
          {t(
            "这项选择同时设置界面语言和资源语言偏好，之后可在设置中分别修改。",
          )}
        </p>
        <fieldset>
          <legend>{t("界面语言")}</legend>
          {Object.entries(languages).map(([key, name]) => (
            <label key={key} lang={key}>
              <input
                type="radio"
                required
                name="ui"
                value={key}
                checked={key === value}
                onChange={() => choose(key)}
              />
              {name}
            </label>
          ))}
        </fieldset>
        <button className="primary">
          {t("开始使用")} <ArrowRight />
        </button>
      </form>
    </main>
  );
}
export async function saveLocalLanguage(
  s: Session,
  locale: string,
  display: string,
) {
  const result = await api.Workbench(
    s.generation,
    "/admin/preferences",
    locale,
    true,
    [{ key: "display", value: display }],
  );
  if (result.status === "invalid")
    throw Error(result.message || translator(locale)("设置无效"));
}
export function Welcome({
  t,
  ready,
  notice,
}: {
  t: Translate;
  ready: (s: Session) => void;
  notice: string;
}) {
  const [remote, mode] = useState(false),
    [collect, allow] = useState(true),
    [address, setAddress] = useState(""),
    [code, setCode] = useState(""),
    [identity, verify] = useState("");
  const [busy, wait] = useState(false),
    [error, fail] = useState(notice);
  function connected(s: Session) {
    remember(s, address, collect);
    ready(s);
  }
  async function connect() {
    if (busy) return;
    wait(true);
    fail("");
    try {
      if (!remote) {
        const s = await api.StartLocal(collect);
        const preferred = localStorage.getItem("language.initial");
        if (preferred && s.workbench) {
          try {
            await saveLocalLanguage(s, localStorage.lang, preferred);
            localStorage.removeItem("language.initial");
            connected({ ...s, default_language: preferred });
          } catch (e) {
            await api.Disconnect();
            throw e;
          }
        } else connected(s);
      } else if (!identity)
        verify((await api.InspectServer(address)).instance_id);
      else connected(await api.ConnectServer(address, identity, code.trim()));
    } catch (e) {
      fail(reason(e));
    } finally {
      wait(false);
    }
  }
  return (
    <main className="welcome">
      <Logo />
      <div className="welcomeInner">
        <section>
          <h1>{t("选择工作方式")}</h1>
          <div className="tabs">
            {[false, true].map((v, i) => (
              <button
                key={i}
                disabled={busy}
                aria-pressed={remote === v}
                onClick={() => {
                  mode(v);
                  fail("");
                }}
              >
                {v ? <Server /> : <Monitor />}
                {t(v ? "连接服务器" : "本机使用")}
              </button>
            ))}
          </div>
          <form
            onSubmit={(e) => {
              e.preventDefault();
              void connect();
            }}
          >
            {remote ? (
              <>
                <input
                  autoFocus
                  required
                  value={address}
                  type="url"
                  placeholder="https://nas.example.com"
                  aria-label={t("服务器地址")}
                  onChange={(e) => {
                    setAddress(e.target.value);
                    verify("");
                    setCode("");
                  }}
                />
                {identity && (
                  <>
                    <p>{t("核对实例标识后输入配对码。已配对的设备可留空。")}</p>
                    <code>{identity}</code>
                    <input
                      type="password"
                      value={code}
                      placeholder={t("配对码")}
                      autoComplete="off"
                      onChange={(e) => setCode(e.target.value)}
                    />
                  </>
                )}
              </>
            ) : (
              <>
                <p>
                  {t(
                    "默认搜索本机收录库。网站、资源和 GitHub 可独立采集，联网搜索需在设置中开启。",
                  )}
                </p>
                <label>
                  <input
                    type="checkbox"
                    checked={collect}
                    onChange={(e) => allow(e.target.checked)}
                  />
                  {t("首次初始化时允许自动采集")}
                </label>
              </>
            )}
            <button disabled={busy} className="primary">
              {t(
                busy
                  ? remote
                    ? "正在连接…"
                    : "正在准备本机库…"
                  : remote
                    ? identity
                      ? "连接服务器"
                      : "验证服务器"
                    : "打开本机库",
              )}
              {busy ? <LoaderCircle className="spin" /> : <ArrowRight />}
            </button>
          </form>
          {remote && /^https?:\/\//i.test(address) && (
            <button
              disabled={busy}
              onClick={() => {
                try {
                  const u = new URL(address);
                  if (u.username || u.password || u.search || u.hash)
                    throw Error(t("请填写服务器根地址"));
                  if (
                    confirm(
                      t("用系统浏览器打开原版 Web 界面？") + "\n" + u.href,
                    )
                  )
                    api.OpenLink(u.href).catch((e) => fail(reason(e)));
                } catch (e) {
                  fail(reason(e));
                }
              }}
            >
              {t("在浏览器中打开旧版服务器")}
            </button>
          )}
          <Message error={error} dismiss={() => fail("")} t={t} />
        </section>
        <Radar />
      </div>
    </main>
  );
}
