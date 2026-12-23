const {chromium} = require("playwright");
const assert = require("node:assert/strict");
const path = require("node:path");
const base = process.argv[2];

(async () => {
  const browser = await chromium.launch({channel:"chrome", headless:true});
  try {
    for (const [lang,width] of [["zh-CN",1440],["de",390],["en",1280]]) {
      const page = await browser.newPage({locale:lang,viewport:{width,height:width<600?1320:930}});
      const errors=[];
      page.on("pageerror",e => errors.push(e.message));
      await page.context().addCookies([{url:base,name:"lr-guided",value:"2"},{url:base,name:"lr-lang",value:lang}]);
      const response = await page.goto(base+"/status");
      assert.equal(response.status(),200);
      const panel = page.locator("#breakdown");
      await panel.waitFor({state:"visible",timeout:7000});
      assert.ok(await page.title());
      assert.equal(await page.locator("dialog[open]").count(),0);
      const api = await (await page.request.get(base+"/api/status?breakdown=1")).json();
      const {all,languages} = api.breakdown;
      assert.equal(api.resources,all.total);
      assert.equal(api.new_24h,all.new_24h);
      const row = languages.find(s=>s.code==="en");
      assert.ok(row);
      assert.equal(await panel.locator("tbody tr").count(),languages.length+1);
      assert.equal(await panel.locator("tbody tr").first().locator("td").first().innerText(),String(all.total));
      const check = async (period,series) => {
        const list = panel.locator('[data-window="'+period+'"]');
        assert.ok(await list.isVisible());
        const values = await list.locator("b").allTextContents();
        assert.deepEqual(values.map(s=>Number(s.replace(/\D/g,""))),series[period]);
        assert.ok(values.every(s=>/\d/.test(s)));
      };
      await check("hours",all);
      await panel.locator("select").selectOption("en");
      await check("hours",row);
      await panel.locator('[data-period="days"]').click();
      await check("days",row);
      const updated = page.waitForResponse(r=>r.url().includes("/api/status?breakdown=1"));
      await page.evaluate(()=>{
        document.querySelector("[data-status-summary] .k-value").textContent="stale";
        document.querySelector("#breakdown .panel-head time").dateTime="2000-01-01T00:00:00Z";
        document.dispatchEvent(new Event("visibilitychange"));
      });
      assert.equal((await updated).status(),200);
      await page.waitForFunction(()=>document.querySelector("[data-status-summary] .k-value").textContent!=="stale");
      assert.equal(await panel.locator("select").inputValue(),"en");
      assert.equal(await page.locator('[data-live="new_24h"]').textContent(),String(all.new_24h));
      await check("days",row);
      await panel.locator("select").selectOption("");
      await check("days",all);
      await panel.locator('[data-period="hours"]').click();
      await check("hours",all);
      assert.ok(await page.evaluate(()=>document.documentElement.scrollWidth<=innerWidth));
      assert.deepEqual(errors,[]);
      console.log(lang,width,all.total,all.seeds,languages.length,await page.title());
      await panel.evaluate(p=>p.scrollIntoView({block:"center",behavior:"instant"}));
      if(process.env.LR_STATUS_SHOTS) await panel.screenshot({path:path.join(process.env.LR_STATUS_SHOTS,lang+".png")});
      await page.close();
    }
  } finally {
    await browser.close();
  }
})().catch(e=>{console.error(e);process.exitCode=1;});
