// Run only against the hidden radartest build, in a disposable Windows profile.
const { chromium, expect: baseExpect } = require("@playwright/test");
const expect = baseExpect.configure({ timeout: 20000 });
const { spawn } = require("node:child_process");
const fs = require("node:fs"),
  os = require("node:os"),
  path = require("node:path"),
  net = require("node:net");
async function test() {
  const root = fs.mkdtempSync(path.join(os.tmpdir(), "lr-ui-"));
  console.log("Evidence", root);
  const probe = net.createServer();
  await new Promise((resolve) => probe.listen(0, "127.0.0.1", resolve));
  const port = probe.address().port;
  await new Promise((resolve) => probe.close(resolve));
  const env = {
    ...process.env,
    LOCALAPPDATA: root,
    LR_TEST_CLOSE: path.join(root, "close-request"),
    LR_TEST_VIEW: path.join(root, "view"),
    LR_TEST_PORT: String(port),
  };
  const child = spawn(
    path.join(process.env.LR_TEST_BUNDLE, "LinkRadarTest.exe"),
    [],
    { env, windowsHide: true, stdio: "inherit" },
  );
  const endpoint = "http://127.0.0.1:" + port;
  let page, browser, edge;
  try {
    for (let n = 0; n < 100; n++) {
      if (child.exitCode != null) throw Error("App exited " + child.exitCode);
      if (
        await fetch(endpoint + "/json/version")
          .then((r) => r.ok)
          .catch(() => false)
      )
        break;
      await new Promise((r) => setTimeout(r, 200));
    }
    browser = await chromium.connectOverCDP(endpoint);
    const ctx = browser.contexts()[0];
    page =
      ctx.pages()[0] || (await ctx.waitForEvent("page", { timeout: 5000 }));
    page.setDefaultTimeout(15000);
    const errors = [];
    page.on("pageerror", (err) => errors.push(err.message));
    page.on("console", (m) => {
      if (
        m.location().url === "http://wails.localhost/wails/custom.js" &&
        m.text().includes("404")
      ) {
        console.log("Expected optional Wails server-mode script probe");
        return;
      }
      if (m.type() === "error") errors.push(m.location().url + " " + m.text());
    });
    await page.setViewportSize({ width: 1280, height: 800 });
    // A hidden WebView2 window does not paint to a native surface. Render its actual DOM in headless Edge.
    edge = await chromium.launch({ channel: "msedge", headless: true });
    const frame = await edge.newPage();
    const assetRoot = path.join(__dirname, "../dist/assets");
    await frame.route("https://preview.invalid/**", (route) => {
      const url = new URL(route.request().url());
      if (url.pathname === "/")
        return route.fulfill({
          contentType: "text/html",
          body: "<!doctype html><html lang='zh-CN'><body></body></html>",
        });
      if (/^\/assets\/[a-zA-Z0-9_-]+\.webp$/.test(url.pathname))
        return route.fulfill({
          path: path.join(assetRoot, path.basename(url.pathname)),
        });
      return route.abort();
    });
    await frame.goto("https://preview.invalid/");
    await frame.addStyleTag({
      path: path.join(
        __dirname,
        "../dist/assets",
        fs
          .readdirSync(path.join(__dirname, "../dist/assets"))
          .find((f) => f.endsWith(".css")),
      ),
    });
    const snap = async (name) => {
      await frame.setViewportSize(page.viewportSize());
      const state = await page.evaluate(() => ({
        html: document.querySelector("#root").outerHTML,
        theme: document.documentElement.dataset.theme,
        scroll: Array.from(
          document.querySelectorAll(
            ".wb-content,.wb-menu,.settings,.rows,.dashboardView",
          ),
          (e) => [e.scrollTop, e.scrollLeft],
        ),
        checked: Array.from(
          document.querySelectorAll("input[type=checkbox],input[type=radio]"),
          (x) => x.checked,
        ),
        values: [...document.querySelectorAll("input,select")].map(
          (x) => x.value,
        ),
      }));
      await frame.evaluate((s) => {
        document.documentElement.dataset.theme = s.theme;
        document.body.style.margin = "0";
        document.body.innerHTML = s.html;
        for (const d of document.querySelectorAll("dialog[open]")) {
          d.close();
          d.showModal();
        }
        document
          .querySelectorAll("input,select")
          .forEach((x, i) => (x.value = s.values[i]));
        document
          .querySelectorAll("input[type=checkbox],input[type=radio]")
          .forEach((x, i) => (x.checked = s.checked[i]));
        document
          .querySelectorAll(
            ".wb-content,.wb-menu,.settings,.rows,.dashboardView",
          )
          .forEach((e, i) => {
            [e.scrollTop, e.scrollLeft] = s.scroll[i];
          });
      }, state);
      await frame.screenshot({ path: path.join(root, name + ".png") });
    };
    const button = (name) => page.getByRole("button", { name, exact: true });
    const click = (name) => button(name).first().dispatchEvent("click");
    const sourceTab = async (key) =>
      page.locator('[data-source="' + key + '"]').dispatchEvent("click");
    const inventory = async () => {
      await sourceTab("inventory");
      await expect(page.locator(".siteResult")).toHaveCount(24);
      await expect(page.locator(".collectionSources button")).toHaveCount(4);
      await expect(page.locator('[data-section="crawler"]')).toContainText(
        /\d+ 种子/,
      );
      await click("下一页");
      await expect(
        page.getByRole("spinbutton", { name: "跳转页码" }),
      ).toHaveValue("2");
      await snap("seeds");
      await sourceTab("search");
      await expect(page.locator(".rowMain").first()).toBeVisible();
      await snap("engines");
    };
    await button("开始使用").waitFor();
    await snap("languages");
    await page.locator("[name=ui][value=en]").dispatchEvent("click");
    await expect(button("Get started")).toBeVisible();
    await page.locator("[name=ui][value=zh-CN]").dispatchEvent("click");
    await click("开始使用");
    await button("打开本机库").waitFor();
    const auto = page.locator(".welcome input[type=checkbox]");
    await expect(auto).toBeChecked();
    await auto.dispatchEvent("click");

    if (
      !page.url().includes("wails.localhost") ||
      !(await page.locator("#root").innerText()).trim()
    )
      throw Error("Unexpected webview or blank start");
    console.log(
      "WebView origin",
      new URL(page.url()).origin,
      "title",
      await page.title(),
    );
    await snap("start");
    await click("打开本机库");
    const dhtSwitch = page.getByRole("switch", { name: "DHT 网络发现" });
    await dhtSwitch.waitFor({ timeout: 60000 });
    await expect(dhtSwitch).toBeEnabled();
    await expect(dhtSwitch).not.toBeChecked();
    await expect(page.locator(".sourceSetup")).toContainText("{q}");
    await expect(page.locator(".sourceSetup")).toContainText("允许采集的网址");
    await snap("sourceGuide");
    await dhtSwitch.dispatchEvent("click");
    await expect(dhtSwitch).toBeChecked();
    await dhtSwitch.dispatchEvent("click");
    const enginesGuide = process.env.LR_GUIDE_ENGINES === "1";
    await page
      .locator(".guideOption")
      .filter({ hasText: enginesGuide ? "联网搜索" : "网站采集" })
      .dispatchEvent("click");
    await click("完成");
    const editor = page.locator(
      enginesGuide
        ? "dialog textarea[name=custom_search]"
        : "dialog textarea[name=seeds]",
    );
    await expect(editor).toBeVisible();
    // The hidden WebView does not produce IntersectionObserver callbacks.
    const bounds = await editor.evaluate((el) => {
      const view = el.closest(".wb-content").getBoundingClientRect();
      const box = el.getBoundingClientRect();
      return {
        inside: box.top >= view.top && box.bottom <= view.bottom,
        top: box.top,
        bottom: box.bottom,
        focused: document.activeElement === el,
      };
    });
    console.log("First-run field", bounds);
    expect(bounds.inside).toBe(true);
    await snap(enginesGuide ? "sourceGuideEngines" : "sourceGuideSeeds");
    await page
      .locator('dialog .wb-head button[aria-label="关闭"]')
      .dispatchEvent("click");
    const field = page.getByLabel("输入关键词", { exact: true });
    await field.waitFor({ timeout: 60000 });
    await expect(
      page
        .locator("nav button")
        .evaluateAll((btn) =>
          btn.slice(0, 12).map((x) => x.getAttribute("aria-label")),
        ),
    ).resolves.toEqual([
      "首页",
      "影视",
      "游戏",
      "软件",
      "代码",
      "课程",
      "书籍",
      "文档",
      "音乐",
      "文件",
      "网站",
      "任务",
    ]);
    await expect(page.locator('nav [aria-label="开源软件库"]')).toHaveCount(0);
    await expect(page.locator('nav [aria-label="代码"] small')).toHaveText(
      /\d/,
    );
    await expect(page.locator('nav [aria-label="网站"] small')).toHaveText(
      /\d/,
    );
    await expect(page.locator(".nowRunning")).toHaveCount(0);
    await snap("workspace");
    if (process.env.LR_UI_LIVE !== "1") {
      await click("课程");
      const gap = await page
        .locator(".libraryView > header")
        .evaluate(
          (header) =>
            header.querySelector(".quickSearch").getBoundingClientRect().left -
            header.querySelector("h1").getBoundingClientRect().right,
        );
      expect(gap).toBeGreaterThanOrEqual(0);
      expect(gap).toBeLessThanOrEqual(18);
      await snap("courseHeader");
      await click("代码");
      const tabs = page.locator(".projectTabs button");
      const labels = [
        "星标最多",
        "Forks",
        "7日净增",
        "新收录",
        "最近更新",
        "创建时间",
      ];
      await expect(tabs).toHaveText(labels);
      await expect(button("开源排行")).toHaveCount(0);
      const firstRepo = page.locator(".result .rowMain strong").first();
      for (const [i, label] of labels.entries()) {
        await click(label);
        await expect(tabs.nth(i)).toHaveAttribute("aria-pressed", "true");
        await expect(firstRepo).toHaveText("Fixture/Project-" + (i + 1), {
          timeout: 10000,
        });
        if (i === 2) {
          await expect(page.locator(".rows .result")).toHaveCount(1);
          await expect(
            page.locator('nav [aria-label="代码"] small'),
          ).toHaveText("32");
          await snap("weekly");
        }
      }
      await click("星标最多");
      await expect(firstRepo).toHaveText("Fixture/Project-1");
      await snap("projectTabs");
      const repoPager = page.locator(".rows .pager");
      await repoPager.locator("select").selectOption("12");
      await repoPager.getByLabel("下一页").dispatchEvent("click");
      await expect(firstRepo).toHaveText("Fixture/Project-13");
      await click("Forks");
      await expect(firstRepo).toHaveText("Fixture/Project-2");
      await expect(repoPager.locator("[aria-current=page]")).toHaveText("1");
      await repoPager.locator("select").selectOption("24");
      const query = page.getByLabel("搜索项目", { exact: true });
      await query.fill("Project-3");
      await query.press("Enter");
      await click("7日净增");
      await expect(firstRepo).toHaveText("Fixture/Project-3");
      await page.locator(".result .rowMain").first().dispatchEvent("click");
      await expect(
        page.locator(".detailBoard .wb-title").first(),
      ).toBeVisible();
      await click("返回列表");
      await expect(query).toHaveValue("Project-3");
      await expect(tabs.nth(2)).toHaveAttribute("aria-pressed", "true");
      await expect(page.locator(".settingsBoard")).toHaveCount(0);
      await click("首页");
      console.log(
        "PASS six native rankings, title alignment, page reset, search and detail return",
      );
    }
    if (process.env.LR_UI_LIVE !== "1")
      await expect(page.locator(".quick strong").first()).toHaveText("32");
    await expect(page.locator(".metricsGrid")).toBeVisible();
    await click("软件");
    const softwareTabs = page.locator(".softwareTabs");
    await expect(softwareTabs.locator("button").first()).toHaveAttribute(
      "aria-pressed",
      "true",
    );
    await expect(softwareTabs.locator("small").last()).toHaveText(/^[\d,]+$/);
    await snap("softwareTabs");
    await softwareTabs
      .getByRole("button", { name: "开源软件" })
      .dispatchEvent("click");
    await expect(page.locator('nav [aria-label="软件"]')).toHaveAttribute(
      "aria-current",
      "page",
    );
    await expect(page.locator(".release")).toHaveCount(24);
    expect(
      await page
        .locator(".release")
        .evaluateAll((elements) =>
          elements.every((e) => e.scrollWidth <= e.clientWidth + 1),
        ),
    ).toBe(true);
    await snap("appStore");
    await click("下一页");
    await expect(
      page.getByRole("spinbutton", { name: "跳转页码" }),
    ).toHaveValue("2");
    await page.getByLabel("搜索应用、用途或替代品").fill("Visio");
    const draw = page.locator(".releaseName").filter({ hasText: "draw.io" });
    await expect(draw).toBeVisible();
    await page
      .locator(".shopFilters")
      .getByRole("button", { name: "Linux", exact: true })
      .dispatchEvent("click");
    await expect(
      page.locator('.releaseOptions [aria-pressed="true"]').first(),
    ).toHaveText("Linux");
    await draw.dispatchEvent("click");
    await expect(page.locator(".packageHeader")).toContainText(
      "jgraph/drawio-desktop",
    );
    await expect(page.locator(".packageAsset").first()).toBeVisible();
    await snap("appDetail");
    await click("返回软件库");
    await expect(
      page.locator('.releaseOptions [aria-pressed="true"]').first(),
    ).toHaveText("Linux");
    await click("清除筛选");
    await expect(page.locator(".release")).toHaveCount(24);
    await click("官网精选");
    console.log(
      "PASS dynamic store, paging, alternative search, Linux download, detail and back",
    );
    await expect(page.locator(".storeGrid article svg[role=img]")).toHaveCount(
      21,
    );
    expect(
      await page
        .locator(".storeGrid article")
        .evaluateAll((nodes) =>
          nodes.every((el) => el.scrollHeight <= el.clientHeight + 1),
        ),
    ).toBe(true);
    await expect(page.locator(".appLabels")).toHaveCount(21);
    await page
      .locator(".appTopics button")
      .filter({ hasText: "录屏" })
      .dispatchEvent("click");
    await expect(page.locator(".storeGrid article")).toHaveCount(2);
    await page.locator(".appTopics button").first().dispatchEvent("click");
    await snap("software");
    await page
      .locator(".storeGrid .appTitle")
      .filter({ hasText: "Blender" })
      .dispatchEvent("click");
    await expect(page.locator(".appDetail")).toContainText("blender.org");
    await click("返回列表");
    if (process.env.LR_UI_LIVE === "1") {
      await page
        .locator(".storeGrid article")
        .filter({ hasText: "ShareX" })
        .getByText("选择安装包")
        .dispatchEvent("click");
      await expect(
        page.locator(".assetPicker>div button,.assetPicker p button").last(),
      ).toBeVisible();
      await expect(page.locator(".assetPicker .spin")).toHaveCount(0, {
        timeout: 17000,
      });
      console.log(
        "ShareX asset count",
        await page.locator(".assetPicker>div button").count(),
      );
      if (!(await page.locator(".assetPicker>div button").count()))
        await expect(page.locator(".assetPicker")).toContainText(
          "前往官方发行页",
        );
      await snap("release");
      await page.locator(".assetPicker header button").dispatchEvent("click");
    }

    await page.getByLabel("搜索开源软件").fill("Blender");
    await expect(page.locator(".storeGrid article")).toHaveCount(1);
    await click("网站");
    await click("首页");
    await click("恢复采集");
    fs.writeFileSync(env.LR_TEST_CLOSE, "");
    await expect
      .poll(() => fs.existsSync(env.LR_TEST_CLOSE + ".ack"))
      .toBe(true);
    await new Promise((r) => setTimeout(r, 850));
    expect(child.exitCode).toBeNull();
    console.log("PASS native window close keeps agent session active");
    await expect(page.locator(".recentCards .rowMain").first()).toBeVisible({
      timeout: 45000,
    });
    if (process.env.LR_UI_LIVE === "1") {
      await expect
        .poll(async () =>
          Number(
            (
              await page.locator(".quick strong").first().innerText()
            ).replaceAll(",", ""),
          ),
        )
        .toBeGreaterThan(0);
      console.log(
        "Production agent auto refresh counts",
        await page.locator(".quick strong").allInnerTexts(),
      );
    } else {
      await expect(page.locator(".recentCards .rowMain")).toHaveCount(2);
      await expect(page.locator(".quick strong").first()).toHaveText("34");
      await expect(page.locator(".issues")).toBeVisible({ timeout: 15000 });
      await expect(page.locator(".live")).toHaveText("等待下次采集", {
        timeout: 15000,
      });
      await snap("collected");
    }
    await expect(page.locator(".jumpTiles .tileHead")).toHaveCount(10);
    await expect(
      page.locator(".jumpTiles .tileLinks button").first(),
    ).toBeVisible();
    const tiles = page.locator(".jumpTiles");
    await tiles.evaluate((element) => element.scrollIntoView());
    expect(
      await tiles.locator("article").evaluateAll((cards) =>
        cards.every((card) => {
          const title = card.querySelector(".tileHead");
          const links = card.querySelector(".tileLinks");
          return (
            title.scrollWidth <= title.clientWidth + 1 &&
            (!links.childElementCount ||
              links.getBoundingClientRect().top >=
                title.getBoundingClientRect().bottom)
          );
        }),
      ),
    ).toBe(true);
    await snap("homeLive");
    await page.locator(".recentCards .rowMain").first().dispatchEvent("click");
    await expect(page.locator(".resourceView .link").first()).toBeVisible({
      timeout: 15000,
    });
    await expect(page.locator("aside")).toHaveCount(0);
    await snap("resource");
    await click("返回");
    await click("任务");
    await expect(page.locator(".taskEntry").first()).toBeVisible();
    await expect(page.locator(".taskTotals button")).toHaveCount(5);
    if (process.env.LR_UI_LIVE === "1") {
      await expect(
        page.locator('.taskRow[data-state="running"]').first(),
      ).toBeVisible({ timeout: 15000 });
      await expect(page.locator(".taskRow").first()).toHaveAttribute(
        "data-state",
        "running",
      );
    }
    await snap("jobs");
    await page.locator(".taskEntry").first().dispatchEvent("click");
    await expect(page.locator(".taskInspect")).toBeVisible();
    await snap("jobInfo");
    if (process.env.LR_UI_LIVE !== "1") {
      await page
        .locator(".taskTotals [data-check=queued]")
        .dispatchEvent("click");
      await expect(
        page.locator(".taskRow[data-state=queued]").first(),
      ).toBeVisible();
      await page.locator(".taskEntry").first().dispatchEvent("click");
      await click("取消任务");
      await expect(page.locator("dialog.taskScrim")).toBeVisible();
      await click("返回");
      await expect(page.locator("dialog.taskScrim")).toHaveCount(0);
      await page
        .locator(".taskTotals [data-check=queued]")
        .dispatchEvent("click");
    }
    await click("暂停自动刷新");
    await click("继续自动刷新");
    await page
      .locator(".taskTabs button")
      .filter({ hasText: "采集记录" })
      .dispatchEvent("click");
    await expect(page.locator(".taskEntry").first()).toBeVisible();
    await page.locator(".taskEntry").first().dispatchEvent("click");
    await expect(page.locator(".taskInspect")).toContainText("采集结果");
    await snap("runs");
    await click("查看入库条目");
    await expect(page.locator(".taskPager")).toBeVisible();
    await click("爬虫动态");
    await expect(page.locator(".taskPager")).toBeVisible();
    await click("运行统计");
    await expect(page.locator(".trendBars div")).toHaveCount(48, {
      timeout: 20000,
    });
    await expect
      .poll(() =>
        page.locator(".taskReport").evaluate((el) => {
          const all = [...el.children];
          return all.some((x, i) =>
            all.slice(i + 1).some((y) => {
              const a = x.getBoundingClientRect(),
                b = y.getBoundingClientRect();
              return a.bottom > b.top && a.right > b.left && a.left < b.right;
            }),
          );
        }),
      )
      .toBe(false);
    await snap("metrics");
    await click("事件日志");
    await expect(page.locator(".taskEntry").first()).toBeVisible();
    await snap("events");
    if (process.env.LR_UI_LIVE !== "1") {
      await click("入库条目");
      await page
        .locator('.taskFilters select[aria-label="全部状态"]')
        .selectOption("done");
      await expect(
        page.locator('.taskRow[data-state="done"]').first(),
      ).toBeVisible();
      await page.locator(".taskEntry").first().dispatchEvent("click");
      await snap("staged");
      await click("打开资源");
      await expect(page.locator(".resourceView .link").first()).toBeVisible();
      await click("返回");
      await click("任务");
    }
    await page.setViewportSize({ width: 720, height: 660 });
    await click("任务队列");
    await expect(page.locator(".taskEntry").first()).toBeVisible();
    await snap("jobsCompact");
    await page.setViewportSize({ width: 1280, height: 800 });
    console.log(
      "PASS task queue, run details, staged items, crawler, 48h metrics",
    );
    await page.locator("header .live").dispatchEvent("click");
    await expect(page.locator(".statusBoard .wb-title.h2").first()).toBeVisible(
      {
        timeout: 25000,
      },
    );
    await expect(page.locator(".statusBoard .wb-chart").first()).toBeVisible();
    await expect(page.locator(".periodRows>div")).toHaveCount(48);
    await click("按天");
    await expect(page.locator(".periodRows>div")).toHaveCount(30);
    await page.locator(".timePanel select").selectOption({ index: 1 });
    await click("按小时");
    await expect(page.locator(".periodRows>div")).toHaveCount(48);
    await page.locator(".timePanel select").selectOption({ index: 0 });
    await expect(
      page.locator(".wb-lr-breakdown .wb-scroll").first(),
    ).toBeVisible();
    await snap("status");
    const consolePanel = page.locator(".statusBoard .wb-console");
    await expect(consolePanel).toBeVisible();
    await expect(consolePanel.locator(".wb-gauge")).toHaveCount(3);
    await consolePanel.evaluate((el) => el.scrollIntoView({ block: "center" }));
    await snap("statusLive");
    await click("设置");
    await expect(page.locator(".desktopAbout")).toContainText(
      "LinkRadar Desktop",
    );
    await expect(
      page.locator(
        ".aboutLinks [title='https://github.com/devin740/LinkRadar']",
      ),
    ).toHaveCount(1);
    await expect(page.locator(".desktopAbout details")).toHaveCount(3);
    expect(
      await page
        .locator(".desktopAbout")
        .evaluate(
          (box) =>
            box.scrollWidth <= box.clientWidth + 1 &&
            box.getBoundingClientRect().height > 200,
        ),
    ).toBe(true);
    await snap("aboutUpdates");
    await page
      .locator('.settingsBoard [data-page="/admin"]')
      .dispatchEvent("click");
    const wb = page.locator(".workbench");
    const workspaceVisit = async (path, name) => {
      const menu = wb.locator('[data-page="' + path + '"]');
      await menu.dispatchEvent("click");
      await expect(menu).toHaveAttribute("aria-current", "page", {
        timeout: 20000,
      });
      await expect(wb.locator(".wb-content")).toHaveAttribute(
        "aria-busy",
        "false",
      );
      await expect(wb.locator(".wb-title").first()).toBeVisible();
      await snap(name);
    };
    await expect(wb.locator(".wb-title").first()).toBeVisible({
      timeout: 20000,
    });
    await expect(wb.locator(".wb-chart").first()).toBeVisible();
    const liveSwitch = wb.locator(".wb-auto input");
    await expect(liveSwitch).toBeChecked();
    await liveSwitch.dispatchEvent("click");
    await expect(liveSwitch).not.toBeChecked();
    await liveSwitch.dispatchEvent("click");
    await snap("dashboard");
    await workspaceVisit("/admin/resources", "bulk");
    await expect(wb.locator('input[name="id"]').first()).toBeAttached();
    await wb.locator("input[type=checkbox]").first().dispatchEvent("click");
    await expect(wb.locator('input[name="id"]').first()).toBeChecked();
    await workspaceVisit("/admin/categories", "rules");
    if (process.env.LR_UI_LIVE !== "1") {
      const form = wb
        .locator("form")
        .filter({ has: page.locator('input[value="add_category"]') });
      await form.locator("input[name=slug]").fill("deskfixture");
      await form.locator("input[name=name]").fill("桌面工作台测试");
      await form.locator("button").dispatchEvent("click");
      await expect(
        wb.locator("td").filter({ hasText: "桌面工作台测试" }).first(),
      ).toBeVisible();

      const rule = wb
        .locator("form")
        .filter({ has: page.locator('input[value="add_rule"]') });
      const pattern = rule.locator("input[name=pattern]");
      await rule.locator("select[name=category]").selectOption("deskfixture");
      await rule.locator("input[name=weight]").fill("0.65");
      await pattern.fill("re:[");
      await rule.locator("button").dispatchEvent("click");
      await expect(wb.locator("[role=alert]")).toContainText("正则无效");
      await expect(pattern).toHaveValue("re:[");
      await expect(rule.locator("input[name=weight]")).toHaveValue("0.65");
      await pattern.fill("DesktopRuleE2E");
      await rule.locator("button").dispatchEvent("click");
      await expect(wb.locator(".wb-message")).toContainText("已保存");
      const ruleSearch = wb
        .locator("form")
        .filter({ has: page.locator("input[name=q]") });
      await ruleSearch.locator("input[name=q]").fill("DesktopRuleE2E");
      await ruleSearch.locator("button").dispatchEvent("click");
      await expect(
        wb.locator("tr").filter({ hasText: "DesktopRuleE2E" }),
      ).toContainText("0.65");
      await wb
        .locator("tr")
        .filter({ hasText: "DesktopRuleE2E" })
        .evaluate((row) => row.scrollIntoView({ block: "center" }));
      await snap("ruleFilter");
      console.log(
        "PASS invalid rule retained, fractional rule persisted and found",
      );
    }
    await workspaceVisit("/admin/registry", "registry");
    await wb.locator(".registry-actions summary").dispatchEvent("click");
    await wb.locator(".registry-actions textarea").fill(
      JSON.stringify({
        schema: "LinkRadar.source-catalog/1.0",
        records: [
          {
            id: "test-e2e-book",
            name: "Test books",
            homepage: "https://example.org/",
            mode: "F",
            group: "core",
          },
        ],
      }),
    );
    await click("预览变更");
    await expect(wb.locator(".registry-actions [role=status]")).toContainText(
      "新增 1",
    );
    await snap("registryPreview");
    console.log("PASS registry preview");
    await workspaceVisit("/admin/collect", "collectionSettings");
    const crawlerForm = wb
      .locator("form")
      .filter({ has: page.locator("input[name=section][value=crawler]") });
    const pages = crawlerForm.locator("input[name=pages_per_run]");
    await expect(pages).toHaveValue("120");
    await expect(crawlerForm.locator("input[name=concurrency]")).toHaveValue(
      "4",
    );
    if (process.env.LR_UI_LIVE !== "1") {
      await wb
        .locator('[data-anchor="crawler"] > details > summary')
        .dispatchEvent("click");
      await crawlerForm
        .locator("summary")
        .filter({ hasText: "速度与渲染" })
        .dispatchEvent("click");
      await pages.fill("37");
      await wb
        .locator(".wb-link")
        .filter({ hasText: "搜索与关键词" })
        .first()
        .dispatchEvent("click");
      await expect(pages).toHaveValue("37");
      await crawlerForm
        .locator('button[type="submit"]')
        .last()
        .dispatchEvent("click");
      await expect(wb.locator(".wb-message")).toContainText("已保存");
      await workspaceVisit("/admin/sources", "allSources");
      await workspaceVisit("/admin/collect", "updatedBudget");
      await expect(pages).toHaveValue("37");
    }
    await workspaceVisit("/admin/integrations", "integrations");
    await workspaceVisit("/admin/sites", "siteManager");
    await expect(
      page.locator(
        '.settingsBoard [data-page="/code/rank"], .settingsBoard [data-page="/sites"], .settingsBoard [data-page="/code"]',
      ),
    ).toHaveCount(0);
    await workspaceVisit("/admin/settings", "advanced");
    const target = wb.locator('select[name="crawler_cpu"]');
    await expect(target.locator("option")).toHaveCount(3);
    if (process.env.LR_UI_LIVE !== "1") {
      await target.selectOption("20");
      await wb
        .locator("form")
        .filter({ has: page.locator('select[name="crawler_cpu"]') })
        .locator("button")
        .last()
        .dispatchEvent("click");
      await expect(wb.locator(".wb-message")).toContainText("已保存");
      await expect(target).toHaveValue("20");
      console.log("PASS adaptive crawler CPU settings");
    }
    await expect(wb.locator('[href="/admin/federation"]')).toHaveCount(0);
    await click("首页");
    await expect(wb).toHaveCount(0);
    console.log(
      "PASS native workbench, bulk selections, rules, collection, settings menu",
    );
    if (process.env.LR_UI_LIVE === "1") {
      await click("网站");
      await expect(page.locator(".result .siteAvatar").first()).toBeVisible({
        timeout: 15000,
      });
      await expect
        .poll(() => page.locator(".siteAvatar").count())
        .toBeGreaterThan(0);
      await expect(page.locator(".directoryRow").first()).toBeVisible();
      await snap("websiteList");
      await page.locator(".result .rowMain").first().dispatchEvent("click");
      await expect(
        page.locator(".detailBoard .wb-title").first(),
      ).toBeVisible();
      await snap("websiteDetail");
      await click("返回列表");
      await click("代码");
      await expect(
        page.locator('.directoryRow[data-filter="kind"]'),
      ).toContainText("Windows");
      await snap("projects");
      const pager = page.locator(".rows .pager");
      await expect(pager).toBeAttached();
      await pager.locator("select").selectOption("12");
      await expect(page.locator(".rows .result")).toHaveCount(12);
      await pager.getByLabel("下一页").dispatchEvent("click");
      await expect(pager.locator("[aria-current=page]")).toHaveText("2");
      await pager.locator("input").fill("3");
      await pager.getByText("跳转", { exact: true }).dispatchEvent("click");
      await expect(pager.locator("[aria-current=page]")).toHaveText("3");
      await pager.evaluate((el) => el.scrollIntoView({ block: "end" }));
      await snap("pager");
      await pager.locator("select").selectOption("24");
      await expect(pager.locator("[aria-current=page]")).toHaveText("1");
      console.log("PASS directory pagination and jump");

      await expect(page.locator(".result .siteAvatar").first()).toBeVisible();
      await page.locator(".result .rowMain").first().dispatchEvent("click");
      await expect(
        page.locator(".detailBoard .wb-title").first(),
      ).toBeVisible();
      await snap("projectDetail");
      await click("返回列表");
      await click("首页");
      await expect(page.locator(".platforms>div").first()).toBeVisible({
        timeout: 45000,
      });
      await snap("homeMetrics");
      await click("来源");
      await expect(page.locator(".collectionSources button")).toHaveCount(4);
      await expect(page.locator('[data-section="crawler"]')).toContainText(
        /\d+ 种子/,
      );
      await snap("liveSources");
      await inventory();
      console.log(
        "Search engine rows on current page",
        await page.locator(".rowMain").count(),
      );
      await click("首页");
      const group = page
        .locator("nav [data-group]")
        .filter({ hasText: /[1-9]/ })
        .first();
      await group.dispatchEvent("click");
      await snap("beforeResults");
      await expect(page.locator(".result").first()).toBeVisible();
      await snap("liveCatalog");
      await click("筛选");
      await expect(
        page.locator('.facetLine[data-kind="language"]'),
      ).toBeVisible();
      await expect(page.locator(".rows.results")).toHaveAttribute(
        "aria-busy",
        "false",
      );
      await expect
        .poll(() =>
          page.evaluate(() => {
            const shown =
              document.querySelector(".browseTools>span")?.textContent;
            const tab = document.querySelector(
              "nav [aria-current] small",
            )?.textContent;
            return (
              !!shown &&
              !!tab &&
              parseInt(shown.replaceAll(",", "")) ===
                parseInt(tab.replaceAll(",", ""))
            );
          }),
        )
        .toBe(true);
      await snap("liveFilters");
      await page
        .locator('.facetLine[data-kind="language"] button')
        .nth(1)
        .dispatchEvent("click");
      await expect(page.locator(".result").first()).toBeVisible();
      await click("列表视图");
      await expect(page.locator(".compact .result").first()).toBeVisible();
      await snap("liveList");
      await click("首页");
      const queryBox = page.locator(".search input").first();
      await page.locator(".search select.scopeSelect").selectOption("hybrid");
      await queryBox.fill("Ubuntu");
      await queryBox.press("Enter");
      await expect(page.locator(".browseTools strong").first()).toBeVisible({
        timeout: 30000,
      });
      await expect(button("重新搜索")).toBeVisible({ timeout: 110000 });
      const engines = page
        .locator(".browseTools button")
        .filter({ hasText: "来源已完成" });
      if (await engines.count()) await engines.first().dispatchEvent("click");
      console.log(
        "Interactive search",
        await page.locator(".browseTools").innerText(),
        await page.locator(".report").allTextContents(),
        await page.locator(".empty").allTextContents(),
      );
      await snap("realSearch");
      await expect(page.locator(".networkProgress")).toContainText(
        /[1-9]\d* 请求/,
      );
      await expect(page.locator(".rows .result").first()).toBeVisible();
      await page
        .locator(".rows .result .rowMain")
        .first()
        .dispatchEvent("click");
      await expect(
        page.locator(".resourceView .quickSearch input"),
      ).toBeVisible();
      await page
        .locator(".resourceView .quickSearch input")
        .fill("Ubuntu Desktop");
      await page.locator(".resourceView .quickSearch input").press("Enter");
      await expect(
        page.locator("main:not([inert]) .search input").first(),
      ).toHaveValue("Ubuntu Desktop");
      console.log("PASS real requests and detail search");

      console.log(
        "PASS production agent home to detail. Page errors",
        errors.length,
      );
      if (errors.length)
        console.log(
          "UI errors",
          errors.map((e) => e.slice(0, 190)),
        );
      if (errors.length) throw Error(errors.join("\n"));
      return;
    }
    await click("来源");
    await click("暂停采集");
    await expect(page.locator(".live")).toHaveText("采集已暂停");
    await page.locator(".issues").dispatchEvent("click");
    await expect(page.locator(".rowMain")).toHaveCount(1);
    await page.locator(".rowMain").first().dispatchEvent("click");
    await expect(page.locator("aside")).toContainText("来源限制访问");
    await snap("issue");
    await click("返回");
    await inventory();
    await click("种子设置");
    await expect(page.locator(".crawlLimits input[type=number]")).toHaveCount(
      11,
    );
    await page.locator(".crawlLimits summary").dispatchEvent("click");
    await page.locator("dialog input[name=run_minutes]").fill("9");
    await expect(page.locator('dialog input[name="page_budget"]')).toHaveValue(
      "37",
    );
    await page
      .locator('dialog textarea[name="entries"]')
      .fill("https://docs.example.org/");
    await page.locator('dialog input[name="page_budget"]').fill("90");
    await click("保存");
    await expect(page.locator("dialog")).toHaveCount(0);
    await sourceTab("custom");
    await expect(page.locator(".siteResult")).toHaveCount(1);
    await click("种子设置");
    await expect(page.locator('dialog input[name="page_budget"]')).toHaveValue(
      "90",
    );
    await click("取消");
    await click("采集主题");
    await expect(page.locator("dialog input[name=external]")).toHaveCount(0);
    await page.locator('dialog textarea[name="entries"]').fill("open source");
    await click("保存");
    await expect(page.locator("dialog")).toHaveCount(0);
    await click("设置");
    await page.locator(".local-access summary").dispatchEvent("click");
    await expect(page.locator(".local-access strong").first()).toContainText(
      "已关闭",
    );
    await expect(
      page.locator(".local-access input[type=checkbox]:not([name=dns])"),
    ).not.toBeChecked();
    await expect(
      page.locator(".local-access input[name=dns]"),
    ).not.toBeChecked();
    const browserAddress = page.locator(".local-access input[name=browser]");
    await click("测试连接");
    await expect(page.locator(".local-access [role=alert]")).toContainText(
      "请先填写服务地址",
    );
    await browserAddress.fill("http://127.0.0.1:123");
    await click("测试连接");
    await expect(page.locator(".local-access [role=alert]")).toContainText(
      "请检查本机端口",
    );
    await expect(browserAddress).toHaveValue("http://127.0.0.1:123");
    await browserAddress.fill("http://127.0.0.1:9222");
    await click("保存服务配置");
    await expect(page.locator(".local-access form [role=status]")).toHaveText(
      "等待重启",
    );
    await browserAddress.fill("");
    await click("保存服务配置");
    await expect(page.locator(".local-access form [role=status]")).toHaveText(
      "已保存",
    );
    await snap("localAccess");
    await page.locator(".local-access summary").dispatchEvent("click");
    await click("暂停后台联网");
    await expect(page.locator(".live")).toHaveText("后台联网已暂停");
    await click("来源");
    await click("＋ 添加 RSS 来源");
    await page.locator("dialog input[name=name]").fill("RSS Example");
    await page
      .locator("dialog input[name=url]")
      .fill("https://example.org/collection.xml");
    await page.locator("dialog input[name=enabled]").dispatchEvent("click");
    await click("添加");
    await expect(page.locator("dialog")).toHaveCount(0);
    await expect(
      page.locator(".rowMain").filter({ hasText: "RSS Example" }),
    ).toHaveCount(1);
    await page
      .locator("nav button")
      .filter({ hasText: /^首页$/ })
      .first()
      .dispatchEvent("click");
    await expect(field).toBeVisible();
    const scope = page.locator("select.scopeSelect");
    await expect(scope).toHaveValue("library");
    await click("搜索偏好");
    await click("联网搜索设置");
    await expect(wb.locator("textarea[name=custom_search]")).toBeVisible();
    await expect(wb.locator("input[name=external_search]")).toBeChecked();
    await wb
      .locator('button[aria-label="关闭"]')
      .first()
      .dispatchEvent("click");
    await expect(page.locator("dialog")).toHaveCount(0);
    await scope.selectOption("library");
    await click("搜索偏好");
    await page.locator("dialog select[name=preference]").selectOption("ja");
    await expect(
      page.locator("dialog select[name=intentCategory]"),
    ).toHaveCount(0);
    await click("完成");
    await field.fill("LR-Fixture");
    await field.press("Enter");
    await expect(page.locator(".browseTools strong").first()).toHaveText(
      "收录库",
    );
    await scope.selectOption("dht");
    await field.press("Enter");
    await expect(page.locator(".browseTools strong").first()).toHaveText(
      "DHT 索引",
    );
    await expect(page.locator(".rowMain")).toHaveCount(0);
    await scope.selectOption("online");
    await click("搜索偏好");
    await page
      .locator("dialog select[name=intentCategory]")
      .selectOption("book");
    await page
      .locator("dialog select[name=intentProvider]")
      .selectOption("quark");
    await snap("preferences");
    await click("重置偏好");
    await click("完成");
    await click("新搜索");
    await field.focus();
    await page.keyboard.insertText("LR-Fixture");
    await field.dispatchEvent("compositionstart");
    await field.press("Enter");
    await expect(page.getByText("最近收录")).toBeVisible();
    await field.dispatchEvent("compositionend");
    for (const total of [3, 1, 0]) {
      await field.press("Enter");
      await expect(
        page.getByText(total + " 条结果", { exact: true }),
      ).toBeVisible({ timeout: 15000 });
      await expect(page.getByText("已完成", { exact: true })).toBeVisible();
      await expect(page.locator(".rowMain")).toHaveCount(total);
      if (total === 3) {
        await page.locator(".rowMain").first().dispatchEvent("click");
        await expect(page.locator(".resourceView .link")).toHaveCount(1);
        await snap("results");
        await click("返回");
        await page
          .getByRole("button", { name: /来源已完成/ })
          .dispatchEvent("click");
        await page.locator('[data-engine="X"]').dispatchEvent("click");
        await expect(page.locator(".rowMain")).toHaveCount(2);
        await expect(button("保存搜索")).toHaveCount(0);
        await page.locator(".rowMain").first().dispatchEvent("click");
        await expect(page.locator(".resourceView .link")).toHaveCount(1);
        await snap("engineFilter");
        await click("返回");
        await page.locator('[data-engine="X"]').dispatchEvent("click");
        await expect(page.locator(".rowMain")).toHaveCount(3);
        await page
          .getByRole("button", { name: /来源已完成/ })
          .dispatchEvent("click");
        await click("筛选");
        await page
          .getByRole("combobox", { name: "平台" })
          .selectOption("quark");
        await expect(page.locator(".rowMain")).toHaveCount(3);
        await click("清除筛选");
        await click("筛选");
        await page.locator(".rowMain").first().dispatchEvent("click");
        await expect(page.locator(".resourceView .link")).toHaveCount(1);
        await page.setViewportSize({ width: 660, height: 680 });
        await snap("narrow");
        await page.keyboard.press("Escape");
        await expect(page.locator(".resourceView")).toHaveCount(0);
        await page.setViewportSize({ width: 1280, height: 800 });

        await click("刷新");
      }
      console.log("Round", total);
    }
    await scope.selectOption("hybrid");
    await field.fill("LR-Fixture");
    await field.press("Enter");
    await expect(button("仅看本轮")).toBeVisible();
    await expect(page.locator(".rowMain").first()).toBeVisible();
    await click("索引资料");
    await expect(page.locator("dialog.indexPanel")).toBeVisible();
    await page
      .locator("dialog.indexPanel footer button")
      .last()
      .dispatchEvent("click");
    await snap("hybrid");
    await click("仅看本轮");
    await expect(button("合并收录库")).toBeVisible();
    await click("合并收录库");
    await expect(page.locator(".rowMain").first()).toBeVisible();
    console.log("PASS hybrid and live-only views, index dialog");
    await expect(button("保存的搜索")).toHaveCount(0);
    await expect(button("提醒")).toHaveCount(0);
    await click("首页");
    await page.locator("nav [data-group=files]").dispatchEvent("click");
    await expect(page.locator(".result").first()).toBeVisible();
    await expect(
      page.locator("nav [data-group]").filter({ hasText: "文件" }),
    ).toContainText(/[1-9]/);
    await page.setViewportSize({ width: 1268, height: 762 });
    const monitor = async () =>
      page.evaluate(() => {
        const sample = () => {
          let b = document.querySelector("main .body").getBoundingClientRect();
          let r = document.querySelectorAll(".result").length;
          let c = document.querySelector(
            "nav [data-group=files] small",
          )?.textContent;
          return [Math.round(b.y), Math.round(b.height), r, c].join("/");
        };
        const v = [sample()];
        let o = new MutationObserver(() => {
          const s = sample();
          if (s !== v.at(-1)) v.push(s);
        });
        o.observe(document.querySelector("main"), {
          subtree: true,
          childList: true,
          characterData: true,
          attributes: true,
        });
        window.done = () => {
          o.disconnect();
          return v;
        };
      });
    await monitor();
    const category = async (name) => {
      const el = page.locator("nav [data-group]").filter({ hasText: name });
      await el.dispatchEvent("click");
      await expect(el).toHaveAttribute("aria-current", "page");
      await expect(page.locator(".rows.results")).not.toHaveAttribute(
        "aria-busy",
        "true",
      );
    };
    await category("文件");
    await click("筛选");
    await expect(page.locator(".filterRail")).toBeVisible();
    await category("文件");
    await click("筛选");
    const history = await page.evaluate(() => window.done());
    console.log("category geometry y/h/rows/count", history);
    expect(
      new Set(history.map((v) => v.split("/").slice(0, 2).join("/"))).size,
    ).toBe(1);
    for (const v of history) {
      const [y, h, n, c] = v.split("/").map(Number);
      expect(y).toBeLessThan(200);
      expect(h).toBeGreaterThanOrEqual(550);
      expect(n).toBeGreaterThan(0);
      expect(c).toBeGreaterThan(0);
    }
    await snap("stable");
    await page.setViewportSize({ width: 1280, height: 800 });

    await expect(page.locator(".rowMain").first()).toBeVisible();
    await expect(
      page.locator('.filters select[aria-label="平台"] option[value="quark"]'),
    ).toHaveCount(1);
    await snap("catalog");
    await expect(button("＋ 导入资源")).toHaveCount(0);
    await expect(button("已发布")).toHaveCount(0);
    await expect(button("待审核")).toHaveCount(0);
    await page.locator(".rowMain").first().dispatchEvent("click");
    await click("编辑资源");
    await page.locator("dialog input[name=title]").fill("Desktop library");
    await page.locator("dialog select[name=category]").selectOption("movie");
    await page.locator("dialog input[name=tags]").fill("剧情,中国大陆,2025,4K");
    await click("保存");
    await expect(page.locator("dialog")).toHaveCount(0);
    await category("影视");
    await page
      .locator(".rowMain")
      .filter({ hasText: "Desktop library" })
      .first()
      .dispatchEvent("click");
    await expect(page.locator(".resourceView .itemTags")).toContainText("剧情");
    await click("返回");
    await expect(page.locator(".subcategories")).toContainText("电影");
    await snap("movie");
    await monitor();
    await category("文件");
    await expect(page.locator(".rowMain")).toHaveCount(5);
    await category("影视");
    await expect(page.locator(".rowMain")).toHaveCount(1);
    await category("文件");
    await expect(page.locator(".rowMain")).toHaveCount(5);
    const switches = await page.evaluate(() => window.done());
    expect(
      new Set(switches.map((x) => x.split("/").slice(0, 2).join("/"))).size,
    ).toBe(1);
    expect(switches.every((x) => Number(x.split("/")[2]) > 0)).toBe(true);
    console.log("PASS files/video switch geometry", switches);

    await page
      .locator("nav [data-group]")
      .filter({ hasText: "影视" })
      .dispatchEvent("click");
    await click("筛选");
    await expect(page.locator('.facetLine[data-kind="region"]')).toContainText(
      "中国大陆",
    );
    await expect(page.locator('.facetLine[data-kind="genre"]')).toContainText(
      "剧情",
    );
    await page
      .locator('.facetLine[data-kind="genre"] button')
      .filter({ hasText: "剧情" })
      .dispatchEvent("click");
    await page
      .locator('.facetLine[data-kind="year"] button')
      .filter({ hasText: "2025" })
      .dispatchEvent("click");
    await expect(page.locator(".rowMain")).toHaveCount(1);
    await snap("video");
    await click("列表视图");
    await expect(page.locator(".compact .result")).toHaveCount(1);
    await click("清除筛选");
    await expect(page.locator("nav [data-group=video]")).toHaveAttribute(
      "aria-current",
      "page",
    );
    await click("网格视图");
    await page
      .locator(".rowMain")
      .filter({ hasText: "Desktop library" })
      .first()
      .dispatchEvent("click");
    await click("编辑资源");
    await page
      .locator("dialog input[name=title]")
      .fill("Desktop library edited");
    await page.locator("dialog input[name=tags]").fill("Fixture");
    await click("保存");
    await expect(
      page.getByText("Desktop library edited").first(),
    ).toBeVisible();
    await expect(button("待审核")).toHaveCount(0);
    await click("来源");
    await page.locator(".rowMain").first().dispatchEvent("click");
    await snap("sources");
    await click("设置");
    await expect(page.locator(".live")).toHaveText("后台联网已暂停");
    await click("恢复后台联网");
    await expect(page.locator(".live")).toHaveText("采集已暂停");
    await click("搜索、代理与备份");
    await expect(page.locator(".pref")).toHaveCount(16);
    await expect(page.locator("#check_batch")).toHaveValue("20");
    await expect(page.locator("#retain_jobs_days")).toHaveValue("30");
    await snap("options");
    await click("搜索、代理与备份");
    await expect(page.getByText("本机存储与备份")).toBeVisible();
    await snap("settings");
    await page
      .locator(".languageChoices")
      .evaluate((x) => x.scrollIntoView({ block: "start" }));
    await snap("languageSettings");
    const preferred = page.getByLabel("资源语言偏好", { exact: true });
    await expect(preferred).toHaveValue("zh");
    await preferred.selectOption("ja");
    await expect(preferred).toHaveValue("ja");
    await expect(preferred).toBeEnabled();
    await click("首页");
    await click("设置");
    await expect(preferred).toHaveValue("ja");
    console.log("PASS independent resource language retained");

    await expect(page.locator("html")).toHaveAttribute("lang", "zh-CN");
    await page.locator(".languageChoices select").last().selectOption("light");
    await page.keyboard.press("Control+k");
    await expect(field).toBeFocused();
    await snap("light");
    await page.reload({ waitUntil: "domcontentloaded" });
    await field.waitFor({ timeout: 60000 });
    await expect(button("打开本机库")).toHaveCount(0);
    await expect(page.locator(".sourceSetup")).toHaveCount(0);
    await expect(page.locator("nav .instance")).toHaveCount(0);
    await expect(page.locator(".hero")).toBeVisible();
    console.log("PASS reopened local instance without setup");
    const seconds = Number(process.env.LR_DESKTOP_SOAK_SECONDS || 0);
    if (!Number.isInteger(seconds) || seconds < 0 || seconds > 90000)
      throw Error("Invalid duration");
    if (seconds) {
      const started = Date.now();
      const log = path.join(root, "desktop-monitor.jsonl");
      for (let i = 1; ; i++) {
        await click("新搜索");
        await field.fill("LR-Fixture");
        const begin = Date.now();
        await field.press("Enter");
        await expect(page.getByText("0 条结果", { exact: true })).toBeVisible({
          timeout: 15000,
        });
        await expect(page.getByText("已完成", { exact: true })).toBeVisible({
          timeout: 15000,
        });
        const sample = {
          index: i,
          elapsed_ms: Date.now() - started,
          latency_ms: Date.now() - begin,
          host_pid: child.pid,
          links: await page.locator(".link").count(),
          page_errors: errors.length,
        };
        fs.appendFileSync(log, JSON.stringify(sample) + "\n");
        if (sample.page_errors || sample.links || child.exitCode != null)
          throw Error("Unexpected desktop state");
        if (sample.elapsed_ms >= seconds * 1000) break;
        await page.waitForTimeout(
          Math.min(seconds * 1000 - sample.elapsed_ms, 15000),
        );
      }
    }
    if (errors.length) throw Error(errors.join("\\n"));
    console.log("PASS");
  } catch (e) {
    if (page && process.env.LR_UI_LIVE !== "1") {
      console.error(
        (await page.locator("body").innerText({ timeout: 2000 })).slice(0, 700),
      );
      await page
        .screenshot({ path: path.join(root, "failure.png"), timeout: 3000 })
        .catch(() => {});
    }
    throw e;
  } finally {
    fs.writeFileSync(env.LR_TEST_CLOSE + ".exit", "");
    if (edge) await edge.close();
    if (browser) await browser.close();
    if (child.exitCode == null) {
      await Promise.race([
        new Promise((r) => child.once("exit", r)),
        new Promise((r) => setTimeout(r, 8000)),
      ]);
      if (child.exitCode == null) {
        child.kill();
        throw Error("Tray quit timed out");
      }
    }
  }
}
test().catch((e) => {
  console.error(
    process.env.LR_UI_LIVE === "1"
      ? "Live UI validation failed " +
          String(e.stack)
            .split("\n")
            .filter((line) => line.includes("windows.cjs"))
            .join(",")
      : e,
  );
  process.exitCode = 1;
});
