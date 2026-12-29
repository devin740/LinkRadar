// LinkRadar progressive enhancement. All dynamic text is inserted with textContent.
{
  function showDaily(data) {
    document.querySelectorAll('[data-live="new_24h"]').forEach(function (el) {
      el.title = String(data.new_24h);
      el.textContent = data.new_24h_display || el.title;
    });
  }

(function () {
  "use strict";
  var $ = function (sel, root) { return (root || document).querySelector(sel); };
  var $$ = function (sel, root) { return Array.prototype.slice.call((root || document).querySelectorAll(sel)); };

  // ---------- i18n: the page embeds translations of the strings below ----------
  var L = {};
  try { L = JSON.parse(($("#lr-i18n") || {}).textContent || "{}"); } catch (e) { L = {}; }
  function T(s) { var a = arguments, i = 1; return (L[s] || s).replace(/%d/g, function () { return a[i++]; }); }

  // Result controls survive in-place refreshes during a live search.
  document.addEventListener("change", function (e) {
    var input = e.target;
    if (!input.matches("select[data-page-size]")) return;
    document.cookie = "lr-per-page=" + input.value + "; path=/; max-age=31536000; samesite=lax";
    input.form.requestSubmit();
  });
  // Support unfinished installations that were given a legacy setup link.
  var setup = $("form[data-password-error]");
  if (setup) {
    var proof = /^#setup=([A-Za-z0-9_-]{24,128})$/.exec(location.hash);
    if (proof) {
      history.replaceState(null, "", location.pathname);
      setup.elements.token.type = "hidden";
      setup.elements.token.value = proof[1];
      $("[data-setup-code]", setup).hidden = true;
      proof = null;
    }
    // Keep the form and proof intact when a password needs correction.
    setup.addEventListener("input", function () {
      setup.elements.confirm.setCustomValidity("");
      setup.elements.password.setCustomValidity("");
    });
    setup.addEventListener("submit", function (event) {
      var password = setup.elements.password;
      var confirm = setup.elements.confirm;
      var bytes = new Blob([password.value]).size;
      var field = bytes < 12 || bytes > 72 || !password.value.trim() ? password :
        (confirm.value !== password.value ? confirm : null);
      if (field) {
        event.preventDefault();
        field.setCustomValidity(JSON.parse(setup.dataset.passwordError)[setup.elements.ui.value]);
        field.reportValidity();
      }
    });
  }
  // Preview only. The original single form submission saves both preferences.
  $$(".welcome-body .language-grid").forEach(function (grid) {
    grid.addEventListener("change", function (e) {
      if (!e.target.matches("input[name=ui]:checked")) return;
      var body = grid.closest(".welcome-body");
      body.lang = e.target.value;
      $$("[data-preview]", body).forEach(function (el) {
        el.textContent = JSON.parse(el.dataset.preview)[body.lang];
      });
    });
  });
  var welcome = $("#lr-welcome");
  if (welcome && welcome.showModal) {
    var prefForm = $("form", welcome);
    var languageStep = $("[data-language-step]", welcome);
    var sourceStep = $("[data-source-step]", welcome);
    var toggle = $("[data-dht-switch]", welcome);
    var auth = $("[data-guide-auth]", welcome);
    var note = $(".pref-note", welcome);
    var finish = $("[data-finish]", welcome);
    var back = $("[data-back]", welcome);
    var busy = false;
    prefForm.reset();
    function authState() {
      note.textContent = "";
      if (!auth) return;
      auth.hidden = auth.disabled = !languageStep.hidden || toggle.checked === toggle.defaultChecked;
      if (auth.disabled) $("input[type=password]", auth).value = "";
    }
    function step(sources) {
      languageStep.hidden = sources;
      if (sourceStep) sourceStep.hidden = !sources;
      welcome.setAttribute("aria-labelledby", sources ? "sources-title" : "welcome-title");
      welcome.setAttribute("aria-describedby", sources ? "sources-text" : "welcome-text");
      authState();
      (sources ? $("#sources-title", welcome) : $("input:checked", languageStep)).focus({preventScroll:true});
      welcome.scrollTop = 0;
    }
    if (toggle) toggle.addEventListener("change", authState);
    if (back) back.addEventListener("click", function () { if (!busy) step(false); });
    welcome.showModal();
    step(languageStep.hidden);
    welcome.addEventListener("cancel", function (e) {
      e.preventDefault();
      save(true);
    });
    prefForm.addEventListener("submit", function (e) {
      e.preventDefault();
      if (sourceStep && !languageStep.hidden) step(true);
      else save(false);
    });
    async function save(skip) {
      if (busy) return;
      var data = skip ? new FormData() : new FormData(prefForm);
      if (skip) data.set("skip", "1");
      else if (toggle && toggle.checked !== toggle.defaultChecked) data.set("guide_dht", toggle.checked ? "on" : "off");
      if (skip && prefForm.elements.csrf) data.set("csrf", prefForm.elements.csrf.value);
      busy = finish.disabled = true;
      if (toggle) toggle.disabled = true;
      try {
        var response = await fetch(prefForm.action, {
          method: "POST", body: new URLSearchParams(data), headers: {"Accept": "application/json"}, redirect:"error"
        });
        if (response.status !== 204) {
          var lang = $(".welcome-body", welcome).lang || document.documentElement.lang;
          var error = response.status === 401 ? note.dataset.authError : response.status === 429 ? note.dataset.rateError : "";
          throw new Error(error && JSON.parse(error)[lang]);
        }
        if (new URLSearchParams(location.search).has("guide")) location.replace("/");
        else location.reload();
      } catch (err) {
        note.textContent = err.message && err.message !== "Failed to fetch" ? err.message : T("保存失败，请刷新后重试");
        busy = finish.disabled = false;
        if (toggle) toggle.disabled = false;
        if (auth && !auth.disabled) $("input[type=password]", auth).select();
        note.scrollIntoView({block:"nearest"});
      }
    }
  }

  function revealIcon(img) {
    if (img.matches && img.matches(".lr-avatar img") && img.naturalWidth) img.classList.add("ready");
  }
  document.addEventListener("load", function (e) { revealIcon(e.target); }, true);
  $$(".lr-avatar img").forEach(revealIcon);
  var filters = $("details[data-filters]");
  if (filters) {
    var narrow = window.matchMedia("(max-width: 900px)");
    function sizeFilters() { filters.open = !narrow.matches; }
    sizeFilters();
    narrow.addEventListener("change", sizeFilters);
  }

  // Category pages keep one set of links. Without script every choice is visible.
  var category = $(".category-facets");
  if (category && window.ResizeObserver) {
    $$(".facet-row", category).forEach(function (row, i) {
      var box = $(".facet-chips", row), choices = $$(".chip", box);
      if (!choices.length) return;
      var selected = $(".active", box);
      if (selected) selected.setAttribute("aria-current", "true");
      if (row.hasAttribute("data-show-all")) return;
      var button = document.createElement("button"), expanded = false, width = 0;
      box.id = "choices-" + i;
      button.type = "button";
      button.className = "facet-toggle";
      button.setAttribute("aria-controls", box.id);
      row.appendChild(button);
      function layout() {
        if (!row.clientWidth) return; // inside closed More filters
        width = row.clientWidth;
        choices.forEach(function (a) { a.hidden = false; });
        button.hidden = true;
        box.classList.remove("pin-selected");
        var first = choices[0].offsetTop;
        if (choices[choices.length - 1].offsetTop === first) return;
        button.hidden = false;
        button.textContent = expanded ? category.dataset.less : category.dataset.more;
        button.setAttribute("aria-expanded", String(expanded));
        button.setAttribute("aria-label", $(".facet-label", row).textContent + " · " + button.textContent);
        if (!expanded) {
          if (selected && selected.offsetTop !== choices[0].offsetTop) box.classList.add("pin-selected");
          var end = choices.findIndex(function (a) { return a.offsetTop > choices[0].offsetTop && a !== selected; });
          if (end >= 0) choices.slice(end).forEach(function (a) { a.hidden = a !== selected; });
        }
      }
      button.addEventListener("click", function (e) {
        var firstHidden = $(".chip[hidden]", box);
        expanded = !expanded;
        layout();
        if (expanded && e.detail === 0 && firstHidden) firstHidden.focus();
        else button.focus({preventScroll:true});
      });
      // Changing the number of visible chips also resizes the observed
      // row. Defer writes until after WebKit finishes delivering this frame.
      var scheduled = false;
      new ResizeObserver(function () {
        if (scheduled || width === row.clientWidth || !row.clientWidth) return;
        scheduled = true;
        requestAnimationFrame(function () {
          scheduled = false;
          if (row.isConnected && width !== row.clientWidth) layout();
        });
      }).observe(row);
      layout();
    });
  }

  // ---------- dropdown menus: one open at a time; close on outside click or Escape ----------
  document.addEventListener("click", function (e) {
    $$("details.menu[open]").forEach(function (d) { if (!d.contains(e.target)) d.open = false; });
  });
  document.addEventListener("keydown", function (e) {
    if (e.key === "Escape") $$("details.menu[open]").forEach(function (d) { d.open = false; $("summary", d).focus(); });
  });
  $$("details.menu").forEach(function (d) {
    d.addEventListener("toggle", function () {
      if (d.open) $$("details.menu[open]").forEach(function (o) { if (o !== d) o.open = false; });
    });
  });

  // Public HTML is private, no-store. Hover prefetches can double the cost
  // of a navigation. Show feedback only for an actual, slow page transition.
  var pendingTimer, pendingLimit;
  function finishNavigation() {
    clearTimeout(pendingTimer);
    clearTimeout(pendingLimit);
    document.documentElement.classList.remove("lr-navigating");
  }
  function beginNavigation() {
    finishNavigation();
    pendingTimer = setTimeout(function () {
      document.documentElement.classList.add("lr-navigating");
    }, 220);
    pendingLimit = setTimeout(finishNavigation, 45000);
  }
  if (window.navigation) {
    window.navigation.addEventListener("navigate", function (event) {
      if (event.destination.sameDocument || event.downloadRequest != null ||
          new URL(event.destination.url).origin !== location.origin) return;
      beginNavigation();
      event.signal.addEventListener("abort", finishNavigation, {once:true});
    });
  } else {
    document.addEventListener("click", function (e) {
      if (e.defaultPrevented || e.button !== 0 || e.ctrlKey || e.metaKey || e.shiftKey || e.altKey) return;
      var link = e.target.closest && e.target.closest("a[href]");
      if (!link || link.target || link.hasAttribute("download") || link.origin !== location.origin) return;
      if (link.pathname !== location.pathname || link.search !== location.search) beginNavigation();
    });
    window.addEventListener("submit", function (e) {
      if (!e.defaultPrevented && !e.target.target && e.target.method !== "dialog") beginNavigation();
    });
  }
  window.addEventListener("pageshow", finishNavigation);
  window.addEventListener("pagehide", finishNavigation);
  document.addEventListener("keydown", function (e) {
    if (e.key === "Escape") finishNavigation();
  });

  // A cold status page already contains live activity. Reload once the
  // shared statistics are ready, without resetting the page on every poll.
  if ($("[data-dashboard-pending]")) {
    var waitDashboard = function () {
      if (document.hidden) { setTimeout(waitDashboard, 3000); return; }
      fetch("/status", {credentials:"same-origin", cache:"no-store", redirect:"error"})
        .then(function (r) {
          if (r.ok && !r.headers.get("X-LR-Pending")) location.reload();
          else if (r.ok) setTimeout(waitDashboard, 3000);
        }).catch(function () { setTimeout(waitDashboard, 5000); });
    };
    setTimeout(waitDashboard, 2000);
  }

  // Administrator-only: the public activity cache never contains the seed list.
  var inventory = $("[data-seed-inventory]");
  var recentSeeds = inventory || $("[data-recent-seeds]");
  if (recentSeeds) {
    var seedPending = false;
    var updateSeeds = function () {
      if (document.hidden || seedPending) return;
      seedPending = true;
      var path = "/admin/seed-progress";
      if (recentSeeds.dataset.batch) path += "?batch=" + encodeURIComponent(recentSeeds.dataset.batch) + "&seed_page=" + encodeURIComponent(recentSeeds.dataset.page);
      if (inventory) {
        var params = new URLSearchParams(location.search);
        params.set("inventory", "1");
        path += "?" + params.toString();
      }
      fetch(path, {credentials:"same-origin", cache:"no-store", redirect:"error"})
        .then(function (r) { if (!r.ok) throw Error(); return r.text(); })
        .then(function (html) {
          if (html && !document.hidden && !recentSeeds.contains(document.activeElement) && recentSeeds.innerHTML !== html) recentSeeds.innerHTML = html;
        }).catch(function () { /* retain the last snapshot on connection loss */ })
        .finally(function () { seedPending = false; });
    };
    setInterval(function () {
      if (!inventory || inventory.querySelector("[data-counts-pending]")) updateSeeds();
    }, inventory ? 2000 : 3000);
    document.addEventListener("visibilitychange", updateSeeds);
  }

  // ---------- live console: what the collector is doing right now ----------
  var con = $("[data-activity]");
  if (con) {
    var fmtBytes = function (n) {
      if (!n || n <= 0) return "0 B";
      var u = ["B", "KB", "MB", "GB", "TB"], i = Math.min(4, Math.floor(Math.log(n) / Math.log(1024)));
      return (n / Math.pow(1024, i)).toFixed(1) + " " + u[i];
    };
    var level = function (p) { return p >= 90 ? "critical" : p >= 75 ? "warning" : "good"; };
    var seen = {}, firstPoll = true;
    var fill = function (name, items, cls) {
      var ul = $('[data-feed="' + name + '"]', con);
      if (!ul || !items) return;
      var lim = parseInt(ul.getAttribute("data-limit") || "0", 10);
      if (lim) items = items.slice(0, lim);
      var frag = document.createDocumentFragment();
      items.forEach(function (it) {
        var li = document.createElement("li");
        li.className = cls ? cls : (it.ok ? "ok" : "bad");
        var key = name + "|" + it.text + "|" + (it.at || "");
        if (!seen[key] && !firstPoll && name !== "running") li.className += " fresh";
        seen[key] = 1;
        if (name === "running") { var sp = document.createElement("span"); sp.className = "spinner"; li.appendChild(sp); }
        var t = document.createElement("span"); t.className = "feed-text"; t.textContent = it.text; li.appendChild(t);
        if (it.sub) { var sb = document.createElement("span"); sb.className = "feed-sub"; sb.textContent = it.sub; li.appendChild(sb); }
        if (name !== "running" && it.at) {
          var tm = document.createElement("time"); var ts = Date.parse(it.at) / 1000;
          tm.setAttribute("data-ts", ts); tm.textContent = agoText(Math.max(0, Date.now() / 1000 - ts)); li.appendChild(tm);
        }
        frag.appendChild(li);
      });
      if (!items.length && name === "running") {
        var idle = document.createElement("li"); idle.className = "faint"; idle.textContent = ul.getAttribute("data-idle") || ""; frag.appendChild(idle);
      }
      ul.replaceChildren(frag);
    };
    var usageText = function (v) { return Number.isFinite(v) && v >= 0 ? Math.min(100, v) + "%" : "—"; };
    var meter = function (key, pct, sub, lvl) {
      var m = $('[data-meter="' + key + '"]');
      if (!m) return;
      m.className = "gauge " + (lvl || level(pct));
      var valid = Number.isFinite(pct) && pct >= 0;
      $("[data-meter-val]", m).textContent = usageText(pct);
      m.style.setProperty("--p", valid ? Math.min(100, pct) : 0);
      var sm = $("[data-meter-sub]", m);
      if (sm) {
        sm.hidden = !valid;
        if (valid && sub) sm.textContent = sub;
      }
    };
    var setAct = function (k, v) { var el = $('[data-act="' + k + '"]', con); if (el) el.textContent = v; };
    var idleUl = $('[data-feed="running"]', con);
    if (idleUl && idleUl.querySelector("li.faint")) idleUl.setAttribute("data-idle", idleUl.querySelector("li.faint").textContent);
    var poll = function () {
      if (document.hidden) return;
      fetch("/api/activity", { headers: { "Accept": "application/json" } }).then(function (r) { return r.ok ? r.json() : null; }).then(function (a) {
        if (!a) return;
        fill("fetches", a.fetches);
        fill("running", a.running, "run");
        fill("runs", a.runs);
        setAct("pages_min", a.pages_min); setAct("new_hour", a.new_hour);
        var s = a.sys || {};
        setAct("db_size", fmtBytes(s.db_size));
        setAct("net_rx", fmtBytes(s.net_rx) + "/s");
        setAct("net_tx", fmtBytes(s.net_tx) + "/s");
        meter("cpu", s.cpu_pct);
        meter("mem", s.mem_pct, fmtBytes(s.mem_used) + " / " + fmtBytes(s.mem_total));
        meter("disk", s.disk_pct, T("可用") + " " + fmtBytes(s.disk_free), s.disk_level);
        var mini = function (k, v) { var el = $('[data-mini="' + k + '"]', con); if (el) el.textContent = usageText(v); };
        mini("cpu", s.cpu_pct); mini("mem", s.mem_pct); mini("disk", s.disk_pct);
        firstPoll = false;
      }).catch(function () {});
    };
    setInterval(poll, 4000);
    document.addEventListener("visibilitychange", function () { if (!document.hidden) poll(); });
  }

  // ---------- card layout switch (list / grid), remembered per page kind ----------
  $$("[data-view-key]").forEach(function (box) {
    var key = box.getAttribute("data-view-key");
    $$("[data-view]", box).forEach(function (btn) {
      btn.addEventListener("click", function () {
        var v = btn.getAttribute("data-view");
        document.cookie = "lr-view-" + key + "=" + v + "; path=/; max-age=31536000; samesite=lax";
        $$('[data-view-target="' + key + '"]').forEach(function (w) {
          if (w.classList.contains("is-list") === (v === "list")) return;
          w.classList.toggle("is-list", v === "list");
          if (w.animate && window.matchMedia("(prefers-reduced-motion: no-preference)").matches) {
            w.animate([{opacity:.78, transform:"translateY(3px)"}, {opacity:1, transform:"none"}],
              {duration:160, easing:"cubic-bezier(.23,1,.32,1)"});
          }
        });
        $$("[data-view]", box).forEach(function (b) { b.classList.toggle("on", b === btn); b.setAttribute("aria-pressed", String(b === btn)); });
      });
    });
  });

  // ---------- toast ----------
  var toastTimer;
  function toast(msg) {
    var t = $("#toast");
    if (!t) return;
    t.textContent = msg;
    t.classList.add("show");
    clearTimeout(toastTimer);
    toastTimer = setTimeout(function () { t.classList.remove("show"); }, 1600);
  }

  // Keep an active sort in view without moving the document or stealing focus.
  $$(".board-tabs [aria-current]").forEach(function (tab) {
    var strip = tab.parentElement;
    if (strip.scrollWidth > strip.clientWidth) {
      strip.scrollLeft += tab.getBoundingClientRect().left - strip.getBoundingClientRect().left -
        (strip.clientWidth - tab.offsetWidth) / 2;
    }
  });

  // ---------- mobile nav ----------
  $$("[data-nav-toggle], [data-search-toggle]").forEach(function (b) {
    var nav = document.getElementById(b.getAttribute("aria-controls"));
    if (!nav) return;
    function setOpen(open) {
      nav.classList.toggle("open", open);
      b.setAttribute("aria-expanded", String(open));
    }
    b.addEventListener("click", function () {
      var open = !nav.classList.contains("open");
      setOpen(open);
      if (open) {
        var first = $("input[type=search], [aria-current=page], a", nav);
        if (first) first.focus({preventScroll:true});
      }
    });
    document.addEventListener("click", function (e) {
      if (!nav.contains(e.target) && !b.contains(e.target)) setOpen(false);
    });
    document.addEventListener("keydown", function (e) {
      if (e.key === "Escape" && nav.classList.contains("open")) {
        setOpen(false);
        b.focus({preventScroll:true});
      }
    });
    var width = b.hasAttribute("data-search-toggle") ? 640 : 1220;
    window.matchMedia("(max-width: " + width + "px)").addEventListener("change", function () { setOpen(false); });
    window.addEventListener("pagehide", function () { setOpen(false); });
    document.addEventListener("focusin", function (e) {
      if (!nav.contains(e.target) && !b.contains(e.target)) setOpen(false);
    });
  });

  // ---------- copy ----------
  document.addEventListener("click", function (e) {
    var b = e.target.closest("[data-copy]");
    if (!b) return;
    var text = b.getAttribute("data-copy");
    var done = function () { toast(T("已复制到剪贴板")); };
    function manual() {
      if (fallback(text)) done();
      else window.prompt(T("无法自动复制，请手动复制"), text);
    }
    if (navigator.clipboard && window.isSecureContext) {
      navigator.clipboard.writeText(text).then(done, manual);
    } else manual();
  });
  function fallback(text) {
    var ta = document.createElement("textarea");
    ta.value = text; ta.setAttribute("readonly", ""); ta.style.position = "fixed"; ta.style.opacity = "0";
    var previous = document.activeElement;
    document.body.appendChild(ta);
    try {
      ta.select();
      ta.setSelectionRange(0, text.length);
      return document.execCommand("copy");
    } catch (_) {
      return false;
    } finally {
      ta.remove();
      if (previous) previous.focus({preventScroll:true});
    }
  }

  // ---------- confirm & select-all ----------
  document.addEventListener("submit", function (e) {
    var msg = e.target.getAttribute("data-confirm") || (e.submitter && e.submitter.getAttribute("data-confirm"));
    if (msg && !window.confirm(msg)) e.preventDefault();
  }, true);
  document.addEventListener("change", function (e) {
    var name = e.target.getAttribute && e.target.getAttribute("data-select-all");
    if (!name) return;
    var form = e.target.form || document;
    $$('input[type=checkbox][name="' + name + '"]', form).forEach(function (c) { c.checked = e.target.checked; });
  });

  // ---------- new source form: sitemap-only fields ----------
  var kindSel = $("[data-kind-select]");
  if (kindSel) {
    var sync = function () { $$("[data-sitemap-only]").forEach(function (el) { el.style.display = kindSel.value === "sitemap" ? "" : "none"; }); };
    kindSel.addEventListener("change", sync); sync();
  }

  // ---------- auto-submitting selects (admin quick edits) ----------
  $$("select[data-autosubmit]").forEach(function (s) { s.addEventListener("change", function () { s.form.submit(); }); });

  // ---------- relative "updated x ago" ----------
  function agoText(sec) {
    if (sec < 60) return T("刚刚");
    if (sec < 3600) return T("%d 分钟前", Math.floor(sec / 60));
    return T("%d 小时前", Math.floor(sec / 3600));
  }
  setInterval(function () {
    $$("[data-live-age]").forEach(function (el) {
      var ts = parseInt(el.getAttribute("data-ts"), 10);
      if (ts) el.textContent = T("数据更新于") + " " + agoText(Math.max(0, Date.now() / 1000 - ts));
    });
  }, 15000);

  // ---------- public live status strip ----------
  var strip = $("[data-live-status]") || $("#home-overview");
  if (strip) {
    var stripBusy = false;
    var refreshStrip = function () {
      if (document.hidden || stripBusy) return;
      stripBusy = true;
      var isHome = document.getElementById("home-overview");
      fetch("/api/status", { credentials: "same-origin", headers: isHome ? {"X-LR-Partial": "home"} : {} }).then(function (r) { return r.ok ? r.json() : null; }).then(function (d) {
        if (!d) return;
        var set = function (k, v) {
          $$('[data-live="' + k + '"]').forEach(function (el) { el.textContent = v; });
        };
        if (isHome) {
          [["home-overview", "home-stats"], ["home-charts", "home-graphs"]].forEach(function (pair) {
            var block = document.getElementById(pair[0]);
            if (!block || !d[pair[1]] || block.contains(document.activeElement) || block.querySelector("details[open], .hc-col.on")) return;
            block.innerHTML = d[pair[1]]; // Same-origin, escaped Go templates.
          });
        }
        set("level_text", d.level_text);
        set("last_run_ago", d.last_run_ago);
        $$('[data-live="pulse"]').forEach(function (el) { el.className = "pulse " + d.level; });
        var dot = $(".status-icon .dot");
        if (dot) dot.className = "dot " + d.level;
        var badge = $("[data-worker-badge]");
        if (badge) {
          badge.className = "live-badge " + d.level;
          set("worker_state", d.level_text);
        }
        var overall = $("[data-overall]");
        if (overall) {
          overall.className = "overall lvl-" + d.level;
          set("sources", T("%d/%d 个来源正常", d.sources_ok, d.sources_enabled));
          set("workers", T("Worker %d 个在线", d.workers_alive));
          $("[data-paused]", overall).hidden = !d.paused;
        }
        if (!document.getElementById("breakdown")) showDaily(d);
      }).catch(function () {}).finally(function () { stripBusy = false; });
    };
    setInterval(refreshStrip, 30000);
    document.addEventListener("visibilitychange", refreshStrip);
  }

  // ---------- admin dashboard auto refresh (re-renders the page body) ----------
  var auto = $("[data-autorefresh]");
  if (auto) {
    var key = "lr-autorefresh";
    try { if (localStorage.getItem(key) === "off") auto.checked = false; } catch (e) {}
    auto.addEventListener("change", function () { try { localStorage.setItem(key, auto.checked ? "on" : "off"); } catch (e) {} });
    var secs = parseInt(auto.getAttribute("data-autorefresh"), 10) || 30;
    setInterval(function () {
      if (!auto.checked || document.hidden) return;
      fetch(location.href, { credentials: "same-origin" }).then(function (r) { return r.ok ? r.text() : null; }).then(function (html) {
        if (!html) return;
        var doc = new DOMParser().parseFromString(html, "text/html");
        var next = doc.querySelector("#main"), cur = $("#main");
        if (!next || !cur) return;
        var openDetails = $$("details[open]", cur).length;
        var checked = auto.checked;
        cur.innerHTML = next.innerHTML; // same-origin server-rendered markup (escaped by html/template)
        auto = $("[data-autorefresh]");
        if (auto) { auto.checked = checked; auto.addEventListener("change", function () { try { localStorage.setItem(key, auto.checked ? "on" : "off"); } catch (e) {} }); }
        if (openDetails) $$("details", cur).forEach(function (d) { d.open = true; });
      }).catch(function () {});
    }, secs * 1000);
  }

  // A rendered POST form owns one intent until navigation finishes.
  var busy = false;
  document.addEventListener("submit", function (event) {
    if (!event.target.matches('form[action="/search"][method="post"]')) return;
    if (busy) { event.preventDefault(); return; }
    busy = true;
    stopRound();
  });
  var root = $("#round"), input = $("#sq"), epoch = 0, request, timer, failures = 0;
  var address = location.href.split("#")[0], changed = false, replayed = false;
  function stopRound() {
    epoch++;
    clearTimeout(timer);
    if (request) request.abort();
  }
  window.addEventListener("pageshow", function (e) {
    if (!e.persisted) return;
    busy = false;
    $$('input[name="request_id"]').forEach(function (field) {
      field.value = Array.from(crypto.getRandomValues(new Uint8Array(16)), function (n) { return n.toString(16).padStart(2, "0"); }).join("");
    });
    if (root && (root.dataset.task || root.dataset.scope === "offline")) syncRound();
  });
  if (!root || !input || (!root.dataset.task && root.dataset.scope !== "offline")) return;
  input.addEventListener("input", function () { changed = true; });
  function showError(msg, clear) {
    if (clear) { root.replaceChildren(); var refs = $("#index-refs"); if (refs) refs.remove(); }
    root.hidden = false;
    var label = $("#ls-text", root);
    if (!label) { label = document.createElement("p"); label.setAttribute("role","alert"); root.prepend(label); }
    label.textContent = T(msg);
  }
  function syncRound() {
    stopRound();
    if (document.hidden || busy || location.href.split("#")[0] !== address) return;
    var id = epoch, controller = request = new AbortController(), delay = 0;
    var limit = setTimeout(function () { controller.abort(); }, 9000);
    var headers = {"X-LR-Partial": "1"};
    if (!failures && !root.hidden && root.dataset.version) {
      headers["X-LR-Version"] = root.dataset.version;
      headers["X-LR-Status"] = root.dataset.status;
    }
    fetch(address, {headers: headers, cache: "no-store", signal: controller.signal})
      .then(function (response) {
        if (epoch !== id) return;
        if (response.status === 204) {
          stopRound();
          timer = setTimeout(syncRound, 900);
          return;
        }
        if ([401,403,404,410].includes(response.status)) {
          stopRound(); showError("该搜索已失效，请重新搜索", true); return;
        }
        if (response.status === 429) {
          var wait = response.headers.get("Retry-After");
          delay = Math.max(1000, Number(wait)*1000 || Date.parse(wait)-Date.now() || 5000);
        }
        if (!response.ok) throw Error();
        return response.text();
      }).then(function (html) {
        if (epoch !== id || document.hidden || location.href.split("#")[0] !== address) return;
        var node = new DOMParser().parseFromString(html || "", "text/html").querySelector("#round");
        if (!node || node.dataset.task !== root.dataset.task ||
            !/^(online|hybrid|offline)$/.test(node.dataset.scope) ||
            (node.dataset.scope !== "offline" && !/^(queued|running|completed|failed|partial|timeout)$/.test(node.dataset.status))) throw Error();
        failures = 0;
        var active = document.activeElement, href = root.contains(active) && active.href;
        var open = root.querySelector("details[open]");
        if (root.hidden || root.innerHTML !== node.innerHTML || root.dataset.status !== node.dataset.status) {
          root.replaceWith(node); root = node;
          if (open && $("details", root)) $("details", root).open = true;
          if (href) { var link = Array.from(root.querySelectorAll("a")).find(function (a) { return a.href === href; }); if (link) link.focus({preventScroll:true}); }
        }
        if (node.dataset.scope === "offline") {
          if (node.dataset.recovered === "true" && !replayed && !changed && input.value === input.defaultValue) {
            replayed = true;
            input.form.requestSubmit(); return;
          }
          if (!changed) timer = setTimeout(syncRound, 3000);
        } else if (/^(running|queued)$/.test(node.dataset.status)) timer = setTimeout(syncRound, 900);
      }).catch(function () {
        if (epoch !== id || document.hidden || location.href.split("#")[0] !== address) return;
        showError("结果刷新失败，请刷新结果", false);
        if (++failures <= 4) timer = setTimeout(syncRound, delay || 1000 * Math.pow(2, failures));
      }).finally(function () { clearTimeout(limit); });
  }
  function hideRound() { stopRound(); root.hidden = true; }
  window.addEventListener("pagehide", hideRound);
  document.addEventListener("visibilitychange", function () { if (document.hidden) hideRound(); else syncRound(); });
  if (/^(running|queued)$/.test(root.dataset.status) || root.dataset.scope === "offline") timer = setTimeout(syncRound, 350);
})();

/* hourly chart tooltip */
(function () {
  var filter = document.querySelector("[data-hour-control]");
  if (filter) {
    var toggle = filter.querySelector("input");
    function selectSeries() {
      document.getElementById("hourly-all").hidden = toggle.checked;
      document.getElementById("hourly-resources").hidden = !toggle.checked;
    }
    filter.hidden = false;
    toggle.addEventListener("change", selectSeries);
    selectSeries();
  }
  // The homepage periodically replaces the trend chart, including after a
  // cold start. Bind on first entry so a replacement keeps its tooltip.
  var bound = new WeakSet();
  document.addEventListener("mouseover", function (event) {
    var chart = event.target.closest && event.target.closest(".hchart");
    if (!chart || bound.has(chart)) return;
    bound.add(chart);
    var tip = chart.querySelector(".hc-tip"), cur = null;
    function esc(s) { var d = document.createElement("span"); d.textContent = s; return d.innerHTML; }
    function hide() { if (cur) cur.classList.remove("on"); cur = null; tip.hidden = true; }
    chart.addEventListener("mousemove", function (e) {
      var col = e.target.closest ? e.target.closest(".hc-col") : null;
      if (!col) { hide(); return; }
      if (col !== cur) {
        if (cur) cur.classList.remove("on");
        cur = col; col.classList.add("on");
        var p = (col.dataset.tip || "").split("|"), h = "<b>" + esc(p[0]) + "</b>";
        var sw = ["var(--series-1)", "var(--series-2)"];
        for (var i = 1, k = 0; i + 1 < p.length; i += 2, k++) {
          h += '<div><span><i style="background:' + sw[k] + '"></i>' + esc(p[i]) + "</span><strong>" + Number(p[i + 1]).toLocaleString() + "</strong></div>";
        }
        tip.innerHTML = h; tip.hidden = false;
      }
      var r = chart.getBoundingClientRect(), cr = col.getBoundingClientRect();
      var x = cr.left - r.left + cr.width / 2 - tip.offsetWidth / 2;
      x = Math.max(0, Math.min(x, r.width - tip.offsetWidth));
      var y = e.clientY - r.top - tip.offsetHeight - 14;
      tip.style.left = x + "px"; tip.style.top = Math.max(0, y) + "px";
    });
    chart.addEventListener("mouseleave", hide);
  });
})();

// Status series are newest first and include empty periods. Filtering never
// starts a new search or another database query.
(function () {
  var root = document.getElementById("breakdown");
  if (!root) return;
  var select = root.querySelector("[data-series]");
  var modes = root.querySelector(".lr-time-mode");
  var period = "hours";
  function display(keepScroll) {
    var opt = select.options[select.selectedIndex];
    var values = opt.dataset[period].slice(1, -1).trim().split(/\s+/).map(Number);
    var peak = Math.max(1, ...values);
    root.querySelectorAll("[data-window]").forEach(function (list) {
      list.hidden = list.dataset.window !== period;
      if (list.hidden) return;
      list.querySelectorAll("li").forEach(function (row, i) {
        row.querySelector("b").textContent = values[i].toLocaleString(document.documentElement.lang);
        row.querySelector("i").style.width = 100 * values[i] / peak + "%";
      });
    });
    modes.querySelectorAll("button").forEach(function (choice) {
      choice.setAttribute("aria-pressed", String(period === choice.dataset.period));
    });
    if (keepScroll !== true) root.querySelector(".lr-time-scroll").scrollTop = 0;
  }
  select.hidden = modes.hidden = false;
  select.addEventListener("change", display);
  modes.addEventListener("click", function (e) {
    if (!e.target.dataset.period) return;
    period = e.target.dataset.period;
    display();
  });
  display();

  // The header refreshes independently. Keep both parts of the language
  // breakdown on the same snapshot, including when a suspended tab resumes.
  var stamp = root.querySelector(".panel-head time");
  if (!stamp) return;
  var fetching = false;
  function refreshDistribution() {
    if (document.hidden || fetching || Date.now() - Date.parse(stamp.dateTime) < 180000) return;
    fetching = true;
    fetch("/api/status?breakdown=1", {credentials:"same-origin", cache:"no-store", headers:{"X-LR-Partial":"1"}})
      .then(function (r) { if (r.ok) return r.json(); })
      .then(function (data) {
        var d = data && data.breakdown;
        if (!d || !(Date.parse(d.as_of) > Date.parse(stamp.dateTime))) return;
        var body = root.querySelector("tbody");
        var rows = document.createDocumentFragment(), options = document.createDocumentFragment();
        var code = select.value;
        [d.all].concat(d.languages).forEach(function (series) {
          var row = body.rows[0].cloneNode(true);
          row.cells[0].textContent = series.name;
          ["total","new_1h","new_24h","new_7d","new_30d","seeds"].forEach(function (key, index) {
            row.cells[index+1].textContent = series[key];
          });
          rows.appendChild(row);
          if (!series.code || series.total) {
            var opt = new Option(series.name, series.code || "");
            opt.dataset.hours = "[" + series.hours.join(" ") + "]";
            opt.dataset.days = "[" + series.days.join(" ") + "]";
            options.appendChild(opt);
          }
        });
        if (data.summary_html) {
          var cards = document.querySelector("[data-status-summary]");
          var next = new DOMParser().parseFromString(data.summary_html, "text/html").querySelector("[data-status-summary]");
          if (cards && next) cards.replaceWith(next);
        }
        body.replaceChildren(rows);
        showDaily(data);
        select.replaceChildren(options);
        select.value = code;
        if (select.selectedIndex < 0) select.selectedIndex = 0;
        // Server buckets and timestamp are emitted as ISO times at UTC+8.
        root.querySelectorAll("[data-window]").forEach(function (list) {
          var hours = list.dataset.window === "hours";
          var times = hours ? d.hour_starts : d.day_starts;
          list.querySelectorAll("time").forEach(function (node,i) {
            node.textContent = hours ? times[i].slice(5,16).replace("T"," ") : times[i].slice(0,10);
          });
        });
        stamp.dateTime = d.as_of;
        stamp.textContent = d.as_of.slice(0,16).replace("T"," ");
        display(true);
      }).catch(function () { /* keep the last complete snapshot */ })
      .finally(function () { fetching = false; });
  }
  setTimeout(refreshDistribution, 4000);
  setInterval(refreshDistribution, 30000);
  document.addEventListener("visibilitychange", refreshDistribution);
})();
}

(function () {
  var pages = document.querySelector(".health-pages");
  if (pages) {
    var pane = pages.nextElementSibling;
    var rows = pane.querySelectorAll("tbody tr");
    var range = pages.querySelector("input");
    var buttons = pages.querySelectorAll("button");
    var size = 8;
    range.max = Math.ceil(rows.length / size);
    function show(page) {
      range.value = page;
      page = Number(range.value);
      rows.forEach(function (r, i) { r.hidden = Math.floor(i / size) !== page - 1; });
      pages.querySelector("output").textContent = page + " / " + range.max;
      buttons[0].disabled = page === 1;
      buttons[1].disabled = page === Number(range.max);
      pane.scrollTop = 0;
    }
    if (rows.length > size) {
      pages.hidden = false;
      buttons[0].onclick = function () { show(Number(range.value) - 1); };
      buttons[1].onclick = function () { show(Number(range.value) + 1); };
      range.oninput = function () { show(range.value); };
      show(range.value);
    }
  }
  const adminMenu = document.querySelector(".admin-menu-toggle");
  if (adminMenu) {
    adminMenu.hidden = false;
    adminMenu.addEventListener("click", () => {
      adminMenu.setAttribute("aria-expanded", String(adminMenu.getAttribute("aria-expanded") !== "true"));
    });
    adminMenu.closest(".sidebar").addEventListener("keydown", event => {
      if (event.key === "Escape" && adminMenu.getAttribute("aria-expanded") === "true") {
        adminMenu.setAttribute("aria-expanded", "false");
        adminMenu.focus();
      }
    });
  }

  // Keep every form mounted. Switching groups must preserve pending edits.
  const prefs = document.querySelector(".pref-page");
  if (prefs) {
    const tabs = prefs.querySelectorAll(".pref-tabs a");
    const panes = prefs.querySelectorAll(".pref-pane");
    function showGroup() {
      const target = document.getElementById(location.hash.slice(1));
      const pane = target && prefs.contains(target) && target.closest(".pref-pane");
      const active = pane || Array.from(panes).find(el => el.querySelector(".panel"));
      panes.forEach(el => { el.hidden = el !== active; });
      if (pane) {
        const details = target.closest('details') || target.querySelector(':scope > details.pref-more');
        if (details) details.open = true;
      }
      tabs.forEach(a => {
        if (active && active.contains(document.getElementById(a.hash.slice(1)))) {
          a.setAttribute("aria-current", "location");
        } else a.removeAttribute("aria-current");
      });
      if (pane && target !== pane.firstElementChild) target.scrollIntoView({block:"start"});
    }
    showGroup();
    window.addEventListener("hashchange", showGroup);
    tabs.forEach(a => a.addEventListener("click", event => {
      if (event.ctrlKey || event.metaKey || event.shiftKey || event.altKey) return;
      event.preventDefault();
      if (location.hash !== a.hash) history.pushState(null, "", a.hash);
      showGroup();
    }));
    const reasons = prefs.querySelector("[data-directory-reasons]");
    if (reasons) {
      const report = reasons.querySelector("[data-reasons-output]");
      async function loadReport() {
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
      reasons.addEventListener("toggle", loadReport);
      loadReport();
    }
    // Search labels, never the values of tokens, URLs or administrator inputs.
    const finder = prefs.querySelector("[data-pref-finder]");
    if (finder) {
      finder.hidden = false;
      const input = finder.querySelector("input");
      const results = finder.querySelector("#pref-results");
      const entries = [];
      const relatedPath = location.pathname === "/admin/settings" ? "/admin/collect" : "/admin/settings";
      const synonyms = {
        seeds:"seed custom url crawler 网站 网址 种子 采集 自定义种子网址 添加网站 采集源",
        engines:"engine online 联网 引擎 搜索源",
        proxy:"proxy 代理 网络",
        check:"validation 检测 校验 链接检查",
        backup:"backup pg_dump 备份 恢复",
        collection:"pause stop 暂停 开关 停止采集",
        preferences:"language theme 语言 主题 外观"
      };
      function indexSections(container, path) {
      container.querySelectorAll(".pref-pane .panel[id]").forEach(section => {
        const title = section.querySelector("h2")?.textContent.trim();
        if (!title) return;
        const labels = new Set();
        function add(text, el) {
          text = text.replace(/\s+/g, " ").trim();
          if (text && !labels.has(text)) {
            entries.push({text, title, section, el, path, keywords:text === title ? synonyms[section.id] || "" : ""});
            labels.add(text);
          }
        }
        add(title, section.querySelector("h2"));
        section.querySelectorAll("summary strong, .sw-title, label:not(.switch)").forEach(el => {
          const node = el.cloneNode(true);
          node.querySelectorAll("select,textarea,input,small,.hint,[hidden]").forEach(x => x.remove());
          add(node.textContent, el);
        });
      });
      }
      indexSections(prefs, "");
      input.addEventListener("focus", async () => {
        try {
          const response = await fetch(relatedPath, {credentials:"same-origin", redirect:"error", cache:"no-store"});
          if (!response.ok) return;
          const doc = new DOMParser().parseFromString(await response.text(), "text/html");
          indexSections(doc, relatedPath);
          if (document.activeElement === input) find();
        } catch { /* Local labels still work if the related page is unavailable. */ }
      }, {once:true});
      function hide() { results.hidden = true; }
      function find() {
        const query = input.value.trim().toLowerCase();
        results.replaceChildren();
        if (!query) return hide();
        const matches = entries.filter(x => (x.text + " " + x.keywords).toLowerCase().includes(query));
        if (!matches.length) results.textContent = results.dataset.empty;
        for (const {text, title, section, el, path} of matches) {
          const button = document.createElement("button");
          button.type = "button";
          button.textContent = text + (path ? " ↗" : "");
          if (title !== text) {
            const hint = document.createElement("small");
            hint.textContent = title;
            button.append(hint);
          }
          button.onclick = () => {
            hide();
            input.value = "";
            if (path) { location.assign(path + "#" + section.id); return; }
            if (location.hash !== "#" + section.id) history.pushState(null, "", "#" + section.id);
            showGroup();
            for (let d = el.closest("details"); d; d = d.parentElement.closest("details")) d.open = true;
            const row = el.closest(".switch-row, label, summary, .panel-head") || el;
            const field = el.control || row.querySelector("input:not([type=hidden]),select,textarea") || row;
            if (field.tabIndex < 0) field.tabIndex = -1;
            field.focus({preventScroll:true});
            row.scrollIntoView({block:"center"});
            row.classList.add("pref-match");
            setTimeout(() => row.classList.remove("pref-match"), 2400);
          };
          results.append(button);
        }
        results.hidden = false;
      }
      input.addEventListener("input", find);
      input.addEventListener("focus", find);
      finder.addEventListener("focusout", event => { if (!finder.contains(event.relatedTarget)) hide(); });
      finder.addEventListener("keydown", event => {
        if (event.isComposing) return;
        if (event.key === "Escape") { input.focus(); hide(); }
        if (results.hidden) return;
        if (event.key === "Enter" && event.target === input) { event.preventDefault(); results.querySelector("button")?.click(); }
        if (event.key === "ArrowDown" || event.key === "ArrowUp") {
          event.preventDefault();
          const nodes = [input, ...results.querySelectorAll("button")];
          nodes[(nodes.indexOf(event.target) + (event.key === "ArrowDown" ? 1 : -1) + nodes.length) % nodes.length].focus();
        }
      });
    }
    // Native validation must be able to focus a field in a closed disclosure.
    prefs.addEventListener("invalid", event => {
      for (let fold=event.target.closest("details"); fold; fold=fold.parentElement.closest("details")) fold.open = true;
    }, true);
    const filter = prefs.querySelector("#sites form[method=get]");
    if (filter) filter.action = location.pathname + "#sites";
    prefs.querySelectorAll("#sites .pager a").forEach(a => { a.hash = "sites"; });
  }
})();

(function () {
  var grid = document.querySelector(".app-grid");
  if (!grid) return;
  var ua = navigator.userAgent;
  var preferred = grid.dataset.os || (/Android/i.test(ua) ? "Android" :
    /Windows/i.test(ua) ? "Windows" : /Macintosh/i.test(ua) ? "macOS" : /Linux/i.test(ua) ? "Linux" : "");
  function select(link) {
    var cell = link.closest(".app-cell");
    var download = cell.querySelector(".app-download");
    cell.querySelectorAll(".app-os").forEach(function (a) {
      a.setAttribute("aria-pressed", String(a === link));
    });
    download.href = link.href;
    download.title = link.title;
    if (link.hasAttribute("download")) download.download = link.download;
    else download.removeAttribute("download");
    download.textContent = link.hasAttribute("download") ? download.dataset.download : download.dataset.choose;
    var version = cell.querySelector(".app-version");
    version.hash = link.dataset.system;
    version.querySelector("span").textContent = link.dataset.system + " " + link.dataset.arch;
  }
  grid.querySelectorAll(".app-os").forEach(function (link) {
    link.setAttribute("role", "button");
    link.setAttribute("aria-pressed", link.getAttribute("aria-current"));
    link.removeAttribute("aria-current");
    link.addEventListener("click", function (e) { e.preventDefault(); select(link); });
    link.addEventListener("keydown", function (e) {
      if (e.key === " ") { e.preventDefault(); select(link); }
    });
  });
  grid.querySelectorAll(".app-os").forEach(function (a) {
    if (a.dataset.system === preferred) select(a);
  });
})();

// A cold instance renders the search box immediately. Fill only missing
// aggregates so an in-progress query, focus and card layout are preserved.
(function () {
  if (typeof document === "undefined" || !document.querySelector("#home-categories")) return;
  var waits = [1500, 3500, 8000, 15000, 30000, 60000, 90000, 120000];
  var markers = "[data-pending], [data-menu-snapshot]";
  function pending() {
    return ["#home-overview", "#home-categories", "#home-charts"].filter(function (selector) {
      var block = document.querySelector(selector);
      return block && block.querySelector(markers);
    });
  }
  async function retry() {
    if (!pending().length) return;
    try {
      var response = await fetch("/", {cache: "no-store"});
      if (response.ok) {
        var next = new DOMParser().parseFromString(await response.text(), "text/html");
        pending().forEach(function (selector) {
          var block = next.querySelector(selector);
          var current = document.querySelector(selector);
          if (block && !block.querySelector(markers) && !current.contains(document.activeElement)) current.replaceWith(block);
        });
      }
    } catch (_) { /* the next retry may succeed */ }
    if (waits.length && pending().length) setTimeout(retry, waits.shift());
  }
  if (pending().length) setTimeout(retry, waits.shift());
})();

// Keep both search forms in sync. Keep the form submission native, including IME input.
(function () {
  if (typeof document === "undefined") return;
  const hero = document.querySelector("#bq"), quick = document.querySelector(".quick-search");
  const primary = hero || document.querySelector("#sq, #cq, .store-top input[type=search]");
  if (!quick) return;
  const compact = quick.querySelector("#hq");
  if (primary && primary.form.elements.scope) {
    const mode = primary.form.elements.scope;
    const sync = () => {
      compact.value = primary.value;
      quick.elements.scope.value = mode.value;
    };
    sync();
    primary.addEventListener("input", sync);
    mode.addEventListener("change", sync);
    compact.addEventListener("input", () => { primary.value = compact.value; });
    window.addEventListener("pageshow", sync);
  }
  document.addEventListener("keydown", e => {
    if (e.key !== "/" || e.defaultPrevented || e.isComposing || e.ctrlKey || e.altKey || e.metaKey ||
        e.target.isContentEditable || e.target.closest("input, select, textarea, [role=textbox], dialog") ||
        document.querySelector("dialog[open]")) return;
    const field = primary || compact;
    if (!field.getClientRects().length && field === compact) document.querySelector("[data-search-toggle]")?.click();
    if (field.getClientRects().length) { e.preventDefault(); field.focus(); }
  });
})();

// Keep shared seeds local until the administrator submits the form.
(() => {
  const roots = document.querySelector('#seeds textarea[name="seeds"]');
  if (!roots) return;
  document.querySelector('[data-dir-import]').addEventListener('change', async event => {
    const file = event.target.files[0];
    if (file) roots.value = [...new Set((roots.value + '\n' + await file.text()).split(/\s+/).filter(Boolean))].join('\n');
    event.target.value = '';
  });
  document.querySelector('[data-dir-export]').addEventListener('click', () => {
    const a = document.createElement('a');
    a.href = URL.createObjectURL(new Blob([roots.value], {type:'text/plain;charset=utf-8'}));
    a.download = 'directory-seeds.txt';
    a.click();
    setTimeout(() => URL.revokeObjectURL(a.href), 1000);
  });
})();

(() => {
  const submit = document.querySelector('[data-adding]');
  if (submit) {
    const label = submit.textContent;
    submit.form.addEventListener('submit', e => {
      if (e.defaultPrevented) return;
      submit.disabled = true;
      submit.textContent = submit.dataset.adding + '…';
      submit.form.setAttribute('aria-busy', 'true');
    });
    window.addEventListener('pageshow', () => {
      submit.disabled = false;
      submit.textContent = label;
      submit.form.removeAttribute('aria-busy');
    });
  }
  const dialog = document.querySelector('#add-site-dialog');
  if (!dialog || !dialog.showModal) return;
  document.querySelectorAll('[data-add-site]').forEach(link => link.addEventListener('click', e => {
    if (e.metaKey || e.ctrlKey || e.shiftKey || e.altKey) return;
    e.preventDefault();
    dialog.showModal();
  }));
  dialog.querySelector('[data-dismiss]').addEventListener('click', () => dialog.close());
})();

// Save just this switch. A page reload would discard unsaved language edits.
(() => {
  const form = document.querySelector('[data-dht-form]');
  if (!form) return;
  const toggle = form.querySelector('[role=switch]');
  const result = form.querySelector('[data-dht-result]');
  toggle.addEventListener('change', async () => {
    const data = new FormData(form);
    data.set('guide_dht', toggle.checked ? 'on' : 'off');
    toggle.disabled = true;
    result.textContent = '';
    try {
      const res = await fetch(form.action, {method:'POST', body:new URLSearchParams(data), headers:{Accept:'application/json'}});
      if (res.status !== 204) throw Error('save');
      toggle.defaultChecked = toggle.checked;
      result.classList.add('saved');
      result.textContent = result.dataset.saved;
    } catch {
      toggle.checked = toggle.defaultChecked;
      result.classList.remove('saved');
      result.textContent = result.dataset.failed;
    } finally {
      toggle.disabled = false;
    }
  });
})();
