import { StrictMode, useEffect, useState } from "react";
import { createRoot } from "react-dom/client";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { api, type Session } from "./bridge";
import { languages, translator } from "./i18n";
import { LanguageSetup, Welcome } from "./Welcome";
import { needsGuide, SourceSetup, type CollectionTarget } from "./SourceSetup";
import { remembered, restore } from "./connection";
import { Logo, reason } from "./ui";
import { Workspace } from "./Workspace";
import "./style.css";
import "./browse.css";
import "./operations.css";
import "./desktop.css";
import "./store.css";
import "./shell.css";

if (/^Mac/i.test(navigator.platform))
  document.documentElement.classList.add("macOS");

const cache = new QueryClient({
  defaultOptions: {
    queries: { retry: false, refetchOnWindowFocus: false, gcTime: 30000 },
  },
});
function App() {
  const [session, ready] = useState<Session>(),
    [notice, report] = useState("");
  const [target, setTarget] = useState<CollectionTarget>();
  const [guided, setGuided] = useState(false);
  const [configured, configure] = useState(
    localStorage.getItem("language.confirmed") === "1",
  );
  const [lang, language] = useState(
      Object.hasOwn(languages, localStorage.lang) ? localStorage.lang : "zh-CN",
    ),
    [theme, appearance] = useState(localStorage.theme || "dark");
  const t = translator(lang);
  const [resume, setResume] = useState(() =>
    configured ? remembered() : undefined,
  );
  useEffect(() => {
    if (!resume) return;
    // Defer until the mount is committed so StrictMode never opens two agents.
    const timer = setTimeout(
      () =>
        void restore(resume)
          .then(ready)
          .catch((e) => report(reason(e)))
          .finally(() => setResume(undefined)),
      0,
    );
    return () => clearTimeout(timer);
  }, [resume]);

  useEffect(() => {
    document.documentElement.lang = localStorage.lang = lang;
    document.documentElement.dataset.theme = localStorage.theme = theme;
  }, [lang, theme]);
  async function leave(msg = "") {
    report(msg);
    await cache.cancelQueries();
    cache.clear();
    await api.Disconnect();
    setTarget(undefined);
    setGuided(false);
    ready(undefined);
  }
  if (!configured)
    return (
      <LanguageSetup
        current={lang}
        confirm={(code) => {
          localStorage.setItem("lang", code);
          localStorage.setItem("language.default", code.split("-")[0]);
          localStorage.setItem("language.initial", code.split("-")[0]);
          localStorage.setItem("language.confirmed", "1");
          language(code);
          configure(true);
        }}
      />
    );
  if (resume && !session)
    return (
      <main className="languageSetup">
        <section role="status">
          <Logo />
          <p>{t(resume.local ? "正在准备本机库…" : "正在连接…")}</p>
        </section>
      </main>
    );
  if (session && !guided && needsGuide(session))
    return (
      <SourceSetup
        session={session}
        t={t}
        disconnected={leave}
        finish={(s, dest) => {
          setTarget(dest);
          setGuided(true);
          ready(s);
        }}
      />
    );
  return session ? (
    <Workspace
      key={session.generation}
      initialCollection={target}
      {...{ session, lang, language, theme, appearance, t, leave }}
    />
  ) : (
    <Welcome {...{ t, ready, notice }} />
  );
}
createRoot(document.getElementById("root")!).render(
  <StrictMode>
    <QueryClientProvider client={cache}>
      <App />
    </QueryClientProvider>
  </StrictMode>,
);
