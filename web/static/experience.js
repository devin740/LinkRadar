(() => {
  "use strict";

  // Move the live links rather than copying them. Every option stays usable
  // with JavaScript disabled, and dialog restores focus on Escape.
  const narrow = window.matchMedia("(max-width: 640px)");
  document.addEventListener("toggle", event => {
    const fold = event.target;
    if (!fold.matches?.("details.result-filters[open]") || !narrow.matches ||
        typeof HTMLDialogElement === "undefined") return;
    const body = fold.querySelector(".facets");
    if (!body) return;
    const dialog = document.createElement("dialog");
    dialog.className = "filters-dialog";
    dialog.setAttribute("aria-label", body.getAttribute("aria-label"));
    dialog.append(body);
    document.body.append(dialog);
    fold.open = false;
    const close = () => dialog.close();
    body.querySelector("[data-filters-close]").addEventListener("click", close);
    dialog.addEventListener("click", e => { if (e.target === dialog) close(); });
    narrow.addEventListener("change", close);
    dialog.addEventListener("close", () => {
      narrow.removeEventListener("change", close);
      body.querySelector("[data-filters-close]").removeEventListener("click", close);
      fold.append(body);
      dialog.remove();
      if (fold.isConnected) {
        fold.open = !narrow.matches;
        fold.querySelector("summary").focus({preventScroll:true});
      }
    }, {once:true});
    dialog.showModal();
  }, true);

  document.querySelectorAll(".facet-chips a.chip.active,.dir-cat.active").forEach(a => a.setAttribute("aria-current", "true"));
  document.querySelector("#saved-form form")?.addEventListener("input", e => {
    e.currentTarget.querySelector("[data-saved-preview]")?.remove();
  });

  if (document.querySelector("[data-backup-running]")) {
    let editing = false;
    document.addEventListener("input", () => { editing = true; });
    const refresh = async () => {
      if (editing) return;
      if (!document.hidden) {
        try {
          const r = await fetch("/admin/backups", {cache:"no-store", redirect:"error"});
          if (r.ok && !(await r.text()).includes("data-backup-running") && !editing) {
            location.reload();
            return;
          }
        } catch { /* No navigation on an offline or expired session. */ }
      }
      setTimeout(refresh, 3000);
    };
    setTimeout(refresh, 2500);
  }

  // Queries and recently visited resources are restricted to the current tab.
  // Only intentional bookmarks survive. Never store round tokens or raw links.
  if (!document.body.matches(".site")) return;
  function storage(key) { return key === "stars" ? localStorage : sessionStorage; }
  function read(key) {
    try {
      const items = JSON.parse(storage(key).getItem("lr." + key));
      return Array.isArray(items) ? items.filter(x => x &&
        (key === "history" ? typeof x.title === "string" : /^[0-9]{1,19}$/.test(x.id))) : [];
    } catch { return []; }
  }
  function save(key, items) {
    try {
      storage(key).setItem("lr." + key, JSON.stringify(items));
      return true;
    } catch { return false; }
  }
  function push(key, item) {
    const others = read(key).filter(x => key === "history" ? x.title !== item.title : x.id !== item.id);
    save(key, [item, ...others.slice(0, 11)]);
  }
  const query = document.querySelector("[data-history]")?.dataset.history;
  if (query) push("history", {title:query});
  const heading = document.querySelector("h1[data-resource]");
  const star = document.querySelector("button[data-star]");
  if (heading && star) {
    const item = {id:heading.dataset.resource};
    push("visits", item);
    function state() {
      const set = read("stars").some(x => x.id === item.id);
      star.setAttribute("aria-pressed", String(set));
      star.textContent = set ? star.dataset.remove : star.dataset.add;
    }
    try { localStorage.getItem("lr.stars"); star.hidden = false; } catch { /* private browsing */ }
    star.addEventListener("click", () => {
      const list = read("stars");
      if (!save("stars", list.some(x => x.id === item.id) ? list.filter(x => x.id !== item.id) : [item, ...list])) {
        star.disabled = true;
        star.textContent = star.dataset.error;
        return;
      }
      state();
    });
    window.addEventListener("pageshow", state);
    window.addEventListener("storage", state);
    state();
  }

  const field = document.querySelector("#lr-search-form input[type=search]");
  const panel = document.querySelector("#personal");
  let active, request;
  const titles = new Map();
  function visible(key) {
    const list = read(key);
    return key === "history" ? list : list.filter(x => titles.has(x.id));
  }
  async function refreshTitles() {
    if (!panel) return;
    request?.abort();
    request = new AbortController();
    const signal = request.signal;
    titles.clear();
    panel.hidden = true;
    const ids = [...new Set([...read("visits"), ...read("stars")].map(x => x.id))];
    for (let i = 0; i < ids.length; i += 100) {
      const body = new URLSearchParams();
      ids.slice(i, i + 100).forEach(id => body.append("id", id));
      try {
        const response = await fetch("/personal/titles", {method:"POST",body,signal,redirect:"error"});
        if (!response.ok) break;
        const fresh = await response.json();
        if (signal.aborted) return;
        for (const [id, title] of Object.entries(fresh)) titles.set(id, title);
      } catch { break; }
    }
    if (!signal.aborted) render();
  }
  function render() {
    if (field) {
      const list = document.getElementById("history-options") || document.createElement("datalist");
      list.id = "history-options";
      list.replaceChildren();
      const names = Array.from(document.querySelectorAll(".home-grid a[href^='/apps/']"), a => a.textContent.trim());
      for (const name of new Set([...read("history").map(x => x.title), ...names])) {
        list.append(new Option(name, name));
      }
      field.after(list);
      field.setAttribute("list", list.id);
    }
    if (!panel) return;
    const tabs = [...panel.querySelectorAll("[data-personal]")];
    const available = tabs.filter(tab => {
      tab.hidden = !visible(tab.dataset.personal).length;
      return !tab.hidden;
    });
    panel.hidden = !available.length;
    if (panel.hidden) return;
    if (!available.some(tab => tab.dataset.personal === active)) active = available[0].dataset.personal;
    for (const tab of tabs) tab.setAttribute("aria-pressed", String(active === tab.dataset.personal));
    const clear = panel.querySelector("[data-clear-personal]");
    clear.hidden = active === "stars";
    const holder = panel.querySelector(".personal-items");
    holder.replaceChildren();
    for (const item of visible(active)) {
      const node = document.createElement(active === "history" ? "button" : "a");
      node.textContent = node.title = active === "history" ? item.title : titles.get(item.id);
      if (active === "history") {
        node.type = "button";
        node.addEventListener("click", () => {
          field.value = item.title;
          field.form.elements.scope.value = "library";
          field.form.requestSubmit();
        });
      } else node.href = "/r/" + item.id;
      holder.append(node);
    }
  }
  panel?.addEventListener("click", e => {
    const key = e.target.dataset.personal;
    if (key) active = key;
    else if (active && active !== "stars" && e.target.matches("[data-clear-personal]")) save(active, []);
    else return;
    render();
  });
  window.addEventListener("storage", refreshTitles);
  window.addEventListener("pageshow", e => { if (e.persisted) refreshTitles(); });
  if (panel) refreshTitles();
  else render();
})();
