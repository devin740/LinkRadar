// Both administration pages keep their original, individually submittable
// forms. A fragment can point at a group or one particular setting in it.
(() => {
  "use strict";
  const page = document.querySelector(".pref-page");
  if (!page) return;
  const tabs = [...page.querySelectorAll(".pref-tabs a")];
  const panes = [...page.querySelectorAll(".pref-pane")];
  const controls = "input:not([type=hidden]), select, textarea";
  const rowOf = node => node.closest(".switch-row, label:not(.switch), summary, .panel-head") || node;
  function reveal(node) {
    for (let fold = node.closest("details"); fold; fold = fold.parentElement.closest("details")) fold.open = true;
  }
  function updateLinks() {
    for (const a of page.querySelectorAll("a[data-pref-field]")) {
      a.hash = a.hash.split("/")[0] + "/" + a.dataset.prefField;
    }
  }
  let highlight;
  function showGroup(focusHeading = false) {
    const [id, key] = location.hash.slice(1).split("/");
    const section = document.getElementById(id);
    const pane = section && page.contains(section) && section.closest(".pref-pane");
    const active = pane || panes.find(el => el.querySelector(".panel"));
    panes.forEach(el => { el.hidden = el !== active; });
    for (const tab of tabs) {
      if (active?.contains(document.getElementById(tab.hash.slice(1)))) tab.setAttribute("aria-current", "location");
      else tab.removeAttribute("aria-current");
    }
    clearTimeout(highlight);
    page.querySelector(".pref-match")?.classList.remove("pref-match");
    if (!pane) return;
    const more = section.querySelector(":scope > details.pref-more");
    if (more) more.open = true;
    const field = key && [...section.querySelectorAll(controls)].find(el => el.name === key);
    const fold = key?.match(/^fold-(\d+)$/);
    const target = field || (fold && section.querySelectorAll(".pref-fold > summary")[Number(fold[1])]) ||
      (focusHeading && section.querySelector("h2"));
    reveal(target || section);
    if (!target) {
      if (section !== pane.firstElementChild) section.scrollIntoView({block:"start"});
      return;
    }
    const row = target.closest(".switch-row") || rowOf(target);
    if (target.tabIndex < 0) target.tabIndex = -1;
    target.focus({preventScroll:true});
    row.scrollIntoView({block:"center"});
    row.classList.add("pref-match");
    highlight = setTimeout(() => row.classList.remove("pref-match"), 2500);
  }
  function visit(hash, focusHeading) {
    if (location.hash !== hash) history.pushState(null, "", hash);
    showGroup(focusHeading);
  }
  updateLinks();
  showGroup();
  window.addEventListener("hashchange", () => showGroup());
  page.addEventListener("click", e => {
    const a = e.target.closest("a[href]");
    if (!a || e.ctrlKey || e.metaKey || e.shiftKey || e.altKey || e.defaultPrevented) return;
    if (a.getAttribute("href").startsWith("#")) {
      e.preventDefault();
      visit(a.hash, false);
    }
  });
  page.addEventListener("invalid", e => reveal(e.target), true);
  const filter = page.querySelector("#sites form[method=get]");
  if (filter) filter.action = location.pathname + "#sites";
  page.querySelectorAll("#sites .pager a").forEach(a => { a.hash = "sites"; });

  // Only index captions and stable control names. Never index input values,
  // service addresses, credentials, site tables or recent search history.
  const finder = page.querySelector("[data-pref-finder]");
  const input = finder.querySelector("input");
  const results = finder.querySelector("#pref-results");
  const other = location.pathname === "/admin/settings" ? "/admin/collect" : "/admin/settings";
  const synonyms = {
    seeds:"seed 种子 入口 自定义种子网址 添加网站 导入网址",
    automatic:"自动爬虫 自动采集 自动发现 spider crawler",
    auto_sites:"新站 每批 站点数量", auto_continuous:"无限深度 不限深度 不限跳数 跨域 跨站跳数 递归 hops",
    auto_publish:"审核 发布 待审核 publish", review_first:"审核 隐藏 待审核",
    directory:"网站目录 发现网站 网站收录", cross:"跨站发现 跨域", max_depth:"层数 深度",
    crawler:"资源爬虫 资源链接", exclude:"黑名单 域名屏蔽 排除网站", render:"浏览器 js javascript",
    github:"开源项目 仓库 源码 repositories", token:"github 令牌 密钥", web_repos:"开源项目 网站线索 核验仓库",
    engines:"engine 在线 联网 搜索引擎 搜索源", harvest:"关键词 自动搜索",
    sites:"rss sitemap 订阅 来源", "import-collectors":"json txt 导入配置",
    proxy:"proxy 代理 网络", check:"validation 检测 校验 链接检查 失效链接",
    backup:"backup pg_dump 备份 恢复", retention:"磁盘 空间 数据清理 保留时间",
    budget_mib:"磁盘空间 存储容量 数据库上限", reserve_mib:"磁盘预留 空间不足",
    collection_paused:"pause stop 暂停 开关 停止采集", crawler_cpu:"cpu 性能 负载",
    guide_dht:"dht 磁力 种子 网络发现", statistics:"隐私 搜索记录", ai:"api mcp",
    preferences:"language 语言 偏好", online_search_enabled:"联网搜索 在线搜索"
  };
  const normalize = text => text.toLowerCase().replace(/[\s·_，、（）()/-]+/g, "");
  function index(container, path) {
    const items = [];
    for (const section of container.querySelectorAll(".pref-pane .panel[id]")) {
      const title = section.querySelector("h2")?.textContent.trim();
      if (!title) continue;
      const seen = new Set();
      for (const el of section.querySelectorAll("h2, summary strong, .sw-title, label:not(.switch)")) {
        // Inactive tabs hide their pane while their settings remain searchable.
        if (el.closest("table, noscript, [hidden]:not(.pref-pane)")) continue;
        const label = el.cloneNode(true);
        label.querySelectorAll("select, textarea, input, small, .hint, [hidden]").forEach(x => x.remove());
        const text = label.textContent.replace(/\s+/g, " ").trim();
        if (!text || seen.has(text)) continue;
        seen.add(text);
        const fold = el.closest(".pref-fold > summary");
        const key = el.matches("h2") ? "" : fold ? "fold-" + [...section.querySelectorAll(".pref-fold > summary")].indexOf(fold) :
          (el.control || rowOf(el).querySelector(controls))?.name;
        const alias = synonyms[key || section.id] || "";
        items.push({text, title, path, hash:"#"+section.id+(key ? "/"+key : ""),
          label:normalize(text), hints:normalize(title+" "+alias+" "+(key || section.id))});
      }
    }
    return items;
  }
  let local = index(page, ""), remote = [], loading = false;
  function hide() {
    results.hidden = true;
    results.replaceChildren();
  }
  function find() {
    const terms = input.value.trim().split(/\s+/).map(normalize).filter(Boolean);
    hide();
    if (!terms.length) return;
    const matches = [];
    for (const item of local.concat(remote)) {
      let score = 0;
      for (const term of terms) {
        if (item.label === term) score += 10;
        else if (item.label.startsWith(term)) score += 6;
        else if (item.label.includes(term)) score += 4;
        else if (item.hints.includes(term)) score += 1;
        else { score = 0; break; }
      }
      if (score) matches.push({item, score});
    }
    matches.sort((a,b) => b.score-a.score);
    if (!matches.length) results.textContent = loading ? "…" : results.dataset.empty;
    for (const {item} of matches) {
      const button = document.createElement("button");
      button.type = "button";
      button.textContent = item.text + (item.path ? " ↗" : "");
      if (item.title !== item.text) {
        const hint = document.createElement("small");
        hint.textContent = item.title;
        button.append(hint);
      }
      // Safari does not focus buttons on mouse down. Keep the list open
      // until click, without suppressing scroll gestures on touch devices.
      button.onmousedown = e => e.preventDefault();
      button.onclick = () => {
        hide();
        if (item.path) { location.assign(item.path + item.hash); return; }
        input.value = "";
        visit(item.hash, true);
      };
      results.append(button);
    }
    results.hidden = false;
    results.scrollTop = 0;
  }
  finder.hidden = false;
  input.addEventListener("focus", async () => {
    if (loading || remote.length) return;
    loading = true;
    try {
      const res = await fetch(other, {credentials:"same-origin", redirect:"error", cache:"no-store"});
      if (res.ok) remote = index(new DOMParser().parseFromString(await res.text(), "text/html"), other);
    } catch { /* Local results are still available. */ }
    finally {
      loading = false;
      if (document.activeElement === input && !results.hidden) find();
    }
  });
  input.addEventListener("input", find);
  input.addEventListener("focus", find);
  finder.addEventListener("focusout", e => { if (!finder.contains(e.relatedTarget)) hide(); });
  finder.addEventListener("keydown", e => {
    if (e.isComposing) return;
    if (e.key === "Escape") {
      e.preventDefault();
      input.focus();
      if (results.hidden) input.value = "";
      hide();
      return;
    }
    if (results.hidden) return;
    if (e.key === "Enter" && e.target === input) {
      e.preventDefault();
      results.querySelector("button")?.click();
    }
    if (e.key === "ArrowDown" || e.key === "ArrowUp") {
      e.preventDefault();
      const nodes = [input, ...results.querySelectorAll("button")];
      nodes[(nodes.indexOf(e.target)+(e.key === "ArrowDown" ? 1 : -1)+nodes.length)%nodes.length].focus();
    }
  });


  function showCapacity(form) {
    form.querySelectorAll("[data-mib]").forEach(note => {
      const n = note.previousElementSibling.valueAsNumber;
      note.hidden = !Number.isFinite(n) || n < 1024;
      if (!note.hidden) {
        const unit = n >= 1048576 ? 1048576 : 1024;
        note.textContent = "≈ " + (n / unit).toLocaleString(document.documentElement.lang, {maximumFractionDigits:2}) + (unit === 1024 ? " GiB" : " TiB");
      }
    });
  }
  // Compare against the last saved defaults without storing drafts or secrets.
  const dirty = new Set();
  const saving = new Set();
  const sectionOf = form => form.closest(".panel[id]");
  function changed(el) {
    if (!el.name || el.disabled || el.type === "hidden" || el.type === "file" || el.tagName === "BUTTON") return false;
    if (el.type === "checkbox" || el.type === "radio") return el.checked !== el.defaultChecked;
    if (el.tagName === "SELECT") {
      const initial = [...el.options].findIndex(option => option.defaultSelected);
      return el.selectedIndex !== Math.max(0, initial);
    }
    return el.validity?.badInput || el.value !== el.defaultValue;
  }
  function warn(e) {
    e.preventDefault();
    e.returnValue = true;
  }
  function indicators() {
    if (dirty.size || saving.size) window.addEventListener("beforeunload", warn);
    else window.removeEventListener("beforeunload", warn);
    for (const tab of tabs) {
      const pane = document.getElementById(tab.hash.slice(1))?.closest(".pref-pane");
      const pending = [...dirty].some(form => pane?.contains(form));
      tab.classList.toggle("pref-edited", pending);
      if (pending) tab.setAttribute("aria-label", tab.textContent+" · "+page.dataset.dirty);
      else tab.removeAttribute("aria-label");
    }
  }
  function check(form) {
    if (!form || form.method !== "post" || form.hasAttribute("data-dht-form")) return;
    const panel = sectionOf(form);
    if (!panel) return;
    if (panel.id === "retention") showCapacity(form);
    const pending = [...form.elements].some(changed);
    if (pending) dirty.add(form);
    else dirty.delete(form);
    const heading = panel.querySelector("h2");
    if (pending) heading.dataset.pending = page.dataset.dirty;
    else delete heading.dataset.pending;
    indicators();
  }
  page.addEventListener("input", e => check(e.target.form));
  page.addEventListener("change", e => check(e.target.form));
  window.addEventListener("pageshow", () => page.querySelectorAll("form").forEach(check));

  const toast = document.createElement("div");
  toast.className = "pref-toast";
  toast.setAttribute("role", "status");
  page.append(toast);
  let timer;
  function notify(text, error = false) {
    clearTimeout(timer);
    toast.classList.toggle("failed", error);
    toast.textContent = text;
    timer = setTimeout(() => { toast.textContent = ""; }, error ? 8000 : 4200);
  }

  // A save refreshes only the submitted form and read-only status labels.
  // Keep sibling drafts and their original revision tokens untouched.
  function swap(form, fresh, doc, submitter) {
    const folds = [...form.querySelectorAll("details")].map(el => el.open);
    fresh.querySelectorAll("details").forEach((el,i) => { el.open = !!folds[i]; });
    const button = [...form.querySelectorAll("button")].indexOf(submitter);
    const panel = sectionOf(form);
    dirty.delete(form);
    delete panel.querySelector("h2").dataset.pending;
    form.replaceWith(fresh);
    showCapacity(fresh);
    for (const label of page.querySelectorAll("[data-pref-sync]")) {
      const next = doc.querySelector('[data-pref-sync="'+label.dataset.prefSync+'"]');
      if (next) label.replaceWith(next);
    }
    updateLinks();
    local = index(page, "");
    if (document.activeElement === document.body && !fresh.closest("[hidden]")) {
      fresh.querySelectorAll("button")[button]?.focus({preventScroll:true});
    }
  }
  page.addEventListener("submit", async e => {
    const form = e.target;
    if (e.defaultPrevented || form.method !== "post") return;
    const section = form.elements.namedItem("section")?.value;
    // Language changes and reset need a full page render.
    if (!section || section === "reset" || !window.fetch) {
      if (dirty.has(form)) {
        dirty.delete(form);
        indicators();
        setTimeout(() => check(form), 500);
      }
      return;
    }
    e.preventDefault();
    if (saving.has(form)) return;
    const submitter = e.submitter;
    const data = new URLSearchParams(new FormData(form));
    if (submitter?.name) data.append(submitter.name, submitter.value);
    const test = submitter?.name === "test";
    saving.add(form);
    indicators();
    form.inert = true;
    form.setAttribute("aria-busy", "true");
    const label = submitter?.textContent;
    if (submitter) submitter.textContent = page.dataset.saving;
    let failure = page.dataset.failed;
    try {
      const res = await fetch(form.action, {method:"POST", credentials:"same-origin", cache:"no-store",
        headers:{"X-LinkRadar-Settings":"section"}, body:data});
      if (!res.ok) {
        if ([400,422].includes(res.status) && res.headers.get("content-type")?.startsWith("text/plain")) {
          failure = (await res.text()).trim().slice(0,320) || failure;
        } else if (res.status === 401 || res.status === 403) failure = page.dataset.expired;
        throw Error("rejected");
      }
      if (new URL(res.url).pathname !== location.pathname) {
        failure = page.dataset.expired;
        throw Error("login");
      }
      const doc = new DOMParser().parseFromString(await res.text(), "text/html");
      const fresh = doc.getElementById(section)?.querySelector('input[name="section"]')?.form;
      const message = doc.querySelector(".flash")?.textContent.trim();
      if (!fresh || !message) throw Error("missing response");
      if (!test) {
        swap(form, fresh, doc, submitter);
        if (section === "import-collectors") {
          const sites = page.querySelector("#sites form[method=post]");
          const updated = doc.querySelector("#sites form[method=post]");
          if (sites && updated && !dirty.has(sites) && !saving.has(sites)) swap(sites, updated, doc);
        }
      }
      notify(message);
    } catch {
      notify(failure, true);
    } finally {
      saving.delete(form);
      form.inert = false;
      form.removeAttribute("aria-busy");
      if (submitter) submitter.textContent = label;
      if (form.isConnected && document.activeElement === document.body) submitter?.focus({preventScroll:true});
      indicators();
    }
  });

  // DHT is an independent, immediate action. Roll back visually if it fails.
  const dht = page.querySelector("[data-dht-form]");
  if (dht) {
    const toggle = dht.querySelector('[role=switch]');
    const result = dht.querySelector("[data-dht-result]");
    toggle.addEventListener("change", async () => {
      const data = new URLSearchParams(new FormData(dht));
      data.set("guide_dht", toggle.checked ? "on" : "off");
      toggle.disabled = true;
      result.textContent = "";
      saving.add(dht);
      indicators();
      try {
        const res = await fetch(dht.action, {method:"POST", body:data, headers:{Accept:"application/json"}});
        if (res.status !== 204) throw Error("save");
        toggle.defaultChecked = toggle.checked;
        result.classList.add("saved");
        result.textContent = result.dataset.saved;
        notify(dht.querySelector(".sw-title").textContent+" · "+result.dataset.saved);
      } catch {
        toggle.checked = toggle.defaultChecked;
        result.classList.remove("saved");
        result.textContent = result.dataset.failed;
      } finally {
        toggle.disabled = false;
        saving.delete(dht);
        indicators();
        if (document.activeElement === document.body) toggle.focus({preventScroll:true});
      }
    });
  }

  page.addEventListener("change", async e => {
    if (!e.target.matches("[data-dir-import]")) return;
    const file = e.target.files[0];
    const roots = e.target.form.elements.namedItem("seeds");
    e.target.value = "";
    if (!file) return;
    try {
      const added = await file.text();
      roots.value = [...new Set((roots.value+"\n"+added).split(/\s+/).filter(Boolean))].join("\n");
      check(roots.form);
    } catch { notify(page.dataset.failed, true); }
  });
  page.addEventListener("click", e => {
    if (!e.target.matches("[data-dir-export]")) return;
    const roots = e.target.form.elements.namedItem("seeds");
    const a = document.createElement("a");
    a.href = URL.createObjectURL(new Blob([roots.value], {type:"text/plain;charset=utf-8"}));
    a.download = "directory-seeds.txt";
    a.click();
    setTimeout(() => URL.revokeObjectURL(a.href), 1000);
  });

  async function loadReport(reasons) {
    const report = reasons.querySelector("[data-reasons-output]");
    if (!reasons.open || report.hasAttribute("aria-busy") || report.dataset.ready) return;
    report.setAttribute("aria-busy", "true");
    report.textContent = "…";
    try {
      const response = await fetch("/admin/collect/reasons", {credentials:"same-origin", redirect:"error", cache:"no-store"});
      if (!response.ok) throw Error();
      const html = await response.text();
      if (!html) throw Error();
      report.innerHTML = html;
      report.dataset.ready = "1";
    } catch {
      report.textContent = report.dataset.error;
    } finally {
      report.removeAttribute("aria-busy");
    }
  }
  page.addEventListener("toggle", e => {
    if (e.target.matches("[data-directory-reasons]")) loadReport(e.target);
  }, true);
  page.querySelectorAll("[data-directory-reasons][open]").forEach(loadReport);
})();
