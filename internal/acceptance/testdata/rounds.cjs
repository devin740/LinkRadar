const {chromium} = require("playwright");
const assert = require("node:assert/strict");
const base = process.argv[2];
(async function () {
 const browser = await chromium.launch({channel:"chrome",headless:true});
 try {
 const page = await browser.newPage({locale:"zh-CN"});
 page.setDefaultTimeout(9500);
 const errors=[];page.on("pageerror",err=>errors.push(err.message));
 const control = async op=> Number(await (await fetch(base+"/control?op="+op)).text());
 const expect = async (s)=> {
   await page.waitForFunction(n=>document.querySelectorAll("#results .rc-title").length===n,s.length);
   assert.deepEqual((await page.locator("#results .rc-title").allTextContents()).map(x=>x.trim()).sort(),[...s].map(x=>"LR-Fixture "+x));
 };
 await page.goto(base);
 const guide=page.locator("#lr-welcome");
 await guide.waitFor({state:"visible"});
 assert.equal(await guide.locator('input[name="ui"]').count(),12);
 assert.equal(await guide.locator('[name="display"]').count(),0);
 await guide.locator('input[value="zh-CN"]').check();
 await guide.locator("[data-next]").click();
 await guide.locator("[data-finish]").click();
 await guide.waitFor({state:"detached"});
 assert.equal(await control(""),0);
 assert.equal(await page.locator('header a.icon-btn[href="/admin/settings"]').count(),1);
 assert.equal(await guide.isVisible(),false);
 assert.equal(await page.locator('header [action="/lang"]').count(),0);
 assert.equal(await page.locator("#lr-personal, [data-open-preferences]").count(),0);
 await page.click('header a.icon-btn[href="/admin/settings"]');
 await page.waitForURL("**/admin/login?next=/admin/settings");
 assert.equal(await page.locator('form[action="/admin/login"] [name=next]').inputValue(),"/admin/settings");
 const settings=page.locator(".guest-language");
 await settings.locator("summary").click();
 assert.equal(await settings.locator('[name="ui"]').inputValue(),"zh-CN");
 assert.equal(await settings.locator('[name="display"]').inputValue(),"zh");
 await settings.locator('[name="display"]').selectOption("de");
 await Promise.all([page.waitForEvent("load"),settings.locator(".primary").click()]);
 assert.equal(await page.locator("html").getAttribute("lang"),"zh-CN");
 assert.equal((await page.context().cookies()).find(c=>c.name==="lr-display").value,"de");
 assert.equal(await guide.count(),0);
 await page.context().addCookies([{url:base,name:"lr-view-list",value:"list"}]);
 await page.setViewportSize({width:393,height:852});
 const nav=page.locator("[data-nav-toggle]");
 await nav.click();
 await page.keyboard.press("Escape");
 assert.equal(await nav.getAttribute("aria-expanded"),"false");
 await nav.click();
 await page.evaluate(()=>document.body.click());
 assert.equal(await nav.getAttribute("aria-expanded"),"false");
 assert.ok(await page.locator(".search-scope").evaluate(n=>n.clientWidth>140));
 assert.deepEqual(await page.locator(".search-scope option").evaluateAll(opts=>opts.map(o=>o.value)),["online","library"]);
 // Preserve the legacy isolated-round test without exposing a third UI option.
 await page.route("**/search", route=>{
   const r=route.request();
   if(r.method()!=="POST")return route.continue();
   const body=new URLSearchParams(r.postData());
   body.set("scope","round");
   return route.continue({postData:body.toString()});
 });
 await page.fill("#bq","LR-Fixture");
 const removed='.hot, .index-actions, #lr-content, .search-hint, .ls-meta';
 assert.equal(await page.locator(removed).count(),0);
 await page.locator("#bq").press("Enter");await expect("BC");
 const toggle=page.locator("#results .view-toggle");
 const titleClamp=()=>page.locator("#results .rc-title").first().evaluate(x=>getComputedStyle(x).webkitLineClamp);
 assert.equal(await toggle.isVisible(),false);
 assert.equal(await titleClamp(),"2");
 await page.setViewportSize({width:1280,height:900});
 assert.equal(await toggle.isVisible(),true);
 assert.equal(await titleClamp(),"1");
 assert.equal(await page.locator(removed).count(),0);
 await page.evaluate(()=>{location.hash="results"});
 await page.focus("#sq");
 // Host throttling can let X render before Y even reaches its HTTP handler.
 // Wait for receipt of Y before releasing it, independently of the first render.
 const first=page.url(), arrival=Date.now()+5000;
 while(await control("")<2 && Date.now()<arrival)await page.waitForTimeout(25);
 assert.equal(await control("release"),2);await expect("BCD");
 assert(await page.locator("#sq").evaluate(e=>e===document.activeElement));
 for(let i=0;i<5;i++)await page.reload();
 assert.equal(await control(""),2);
 await page.focus("#sq");
 await page.waitForTimeout(300);assert.equal(await control(""),2);
 await page.locator("#sq").press("Enter");await expect("E");
 await page.waitForSelector('#round[data-status="completed"]');
 assert.notEqual(page.url(),first);assert.equal(await control(""),4);
 await page.locator("#sq").press("Enter");await page.waitForSelector('#round[data-status="completed"]');
 await expect("");assert.equal(await control("offline"),6);
 for(const value of ["OnlyOffline","LastFixture"]){
   await page.fill("#sq",value);await page.locator("#sq").press("Enter");await page.waitForURL(/view=/);
   await page.waitForSelector('#round[data-scope="offline"]');
   assert(!page.url().includes(value));assert.equal(await control(""),6);
 }
 await control("recover");await control("recover");
 await page.waitForURL(/task=/);await page.waitForSelector('#round[data-status="completed"]');
 assert.equal(await control(""),8);
 // Use the same session to exercise a read-only frozen result on a small screen.
 await page.setViewportSize({width:390,height:844});
 for(const colorScheme of ["dark","light"]){
   await page.emulateMedia({colorScheme});await page.goto(first);await expect("BCD");
   assert(await page.evaluate(()=>document.documentElement.scrollWidth<=innerWidth+1));
 }
 await page.context().clearCookies();
 await page.evaluate(()=>window.dispatchEvent(new PageTransitionEvent("pageshow",{persisted:true})));
 await page.waitForFunction(()=>document.querySelector("#round [role=alert]")!==null);
 assert.equal(await page.locator(".rc-title").count(),0);
 const plain=await browser.newPage({javaScriptEnabled:false});
 await plain.goto(base);
 assert.equal(await plain.inputValue("#lr-search-form [name=scope]"),"library");
 await plain.selectOption("#lr-search-form [name=scope]","online");
 await plain.fill("#bq","LR-Fixture");
 await plain.locator("#bq").press("Enter");await plain.waitForURL(/task=/);
 const deadline=Date.now()+5500;
 while(await plain.locator("#round").getAttribute("data-status")!=="completed"){
   if(Date.now()>deadline)throw Error("no-js terminal view");
   await plain.waitForTimeout(150);await plain.reload();
 }
 assert.equal(await control(""),10);assert.deepEqual(errors,[]);
 }finally{await browser.close()}
})().catch(e=>{console.error(e);process.exitCode=1});
