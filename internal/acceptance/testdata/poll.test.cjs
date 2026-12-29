// node --test internal/acceptance/testdata/poll.test.cjs
const {test} = require("node:test");
const assert = require("node:assert/strict");
const vm = require("node:vm");
const source = require("node:fs").readFileSync(__dirname+"/../../../web/static/app.js","utf8");
const start = source.indexOf("// A rendered POST form");
assert(start>0);
const round = source.slice(start,source.indexOf("})();",start));
const flush = () => new Promise(resolve=>setImmediate(resolve));
test("home keeps a dated category snapshot until fresh counts arrive and focus leaves", async () => {
  const begin = source.indexOf("// A cold instance");
  assert(begin > 0);
  let timer, fresh = false, focused = false, updated = false;
  const current = {
    querySelector: s => !updated && s.includes("[data-menu-snapshot]"),
    contains: () => focused,
    replaceWith: () => { updated = true; }
  };
  const document = {querySelector: s => s === "#home-categories" ? current :
    s === "#home-overview" ? {querySelector: () => null} : null};
  vm.runInNewContext(source.slice(begin), {
    document,
    setTimeout(fn) { timer = fn; },
    fetch: async () => ({ok:true, text:async () => ""}),
    DOMParser: class { parseFromString() { return {querySelector: () => ({querySelector: () => !fresh})}; } }
  });
  await timer();
  assert.equal(updated, false);
  fresh = true;
  focused = true;
  await timer();
  assert.equal(updated, false);
  focused = false;
  const last = timer;
  timer = null;
  await last();
  assert.equal(updated, true);
  assert.equal(timer, null);
});

function harness(){
  const events={}, requests=[], timers=new Map(), label={}, input={addEventListener(){}};
  function node(status,body) {
    return {dataset:{task:"id",scope:"online",status},innerHTML:body,
      contains:()=>false,querySelector:()=>null,replaceWith(next){root=next},
      replaceChildren(){this.innerHTML=""}};
  }
  let root=node("running","one");
  const target={addEventListener(k,fn){events[k]=fn}};
  const document={...target,hidden:false};
  vm.runInNewContext("(function(){"+round+"})();",{
    $:s=>s==="#lr-content"||s==="#index-refs"?null:s==="#sq"?input:s==="#round"?root:label,$$:()=>[],T:s=>s,
    document,window:target,location:{href:"/search?task=id"},AbortController,
    DOMParser:class {parseFromString(text){return {querySelector:()=>text==="bad"?null:node(text,"two")}}},
    setTimeout(fn,ms){timers.set(fn,ms);return fn},clearTimeout(fn){timers.delete(fn)},
    fetch(url,opts){return new Promise(resolve=>requests.push((status,body)=>resolve({
      status,ok:status===200,text:()=>Promise.resolve(body),headers:{get:()=>"8"}})))}
  });
  function tick(ms){
    const next=Array.from(timers.keys()).find(fn=>timers.get(fn)===ms);
    assert(next,"missing timer "+ms);timers.delete(next);next();
  }
  tick(350);
  return {requests,timers,label,root:()=>root,tick,show(hidden){document.hidden=hidden;events.visibilitychange()}};
}
test("late responses cannot undo the latest complete fragment",async()=>{
  const h=harness();
  h.show(true);assert(h.root().hidden);h.show(false);
  h.requests[1](200,"completed");await flush();
  h.requests[0](200,"running");await flush();
  assert.equal(h.root().dataset.status,"completed");assert.equal(h.root().innerHTML,"two");
  assert.equal(h.timers.size,0);
});
for(const status of [401,403,404,410])test("revocation "+status,async()=>{
  const h=harness();h.requests[0](status);await flush();
  assert.equal(h.root().innerHTML,"");assert.equal(h.timers.size,0);
  assert.match(h.label.textContent,/重新搜索/);
});
for(const state of ["partial","timeout","completed","failed"])test("retry then "+state,async()=>{
  const h=harness();h.requests[0](429);await flush();h.tick(8000);
  h.requests[1](503);await flush();h.tick(4000);
  h.requests[2](200,state);await flush();
  assert.equal(h.root().dataset.status,state);assert.equal(h.timers.size,0);
});
test("invalid fragment retry budget",async()=>{
  const h=harness();
  for(let i=0;i<5;i++){h.requests[i](200,"bad");await flush();if(i<4)h.tick(2000*2**i)}
  assert.equal(h.timers.size,0);assert.match(h.label.textContent,/刷新失败/);
});
test("unchanged poll reuses cards and schedules exactly one refresh",async()=>{
 const h=harness(), initial=h.root();
 h.requests[0](204);await flush();
 assert.equal(h.root(),initial);assert.equal(h.timers.size,1);
 h.tick(900);h.requests[1](200,"completed");await flush();
 assert.equal(h.root().dataset.status,"completed");assert.equal(h.timers.size,0);
});

test("initial setup consumes a private fragment and keeps invalid links on manual entry", () => {
  const begin = source.indexOf("var setup =");
  const end = source.indexOf("// Preview only.", begin);
  assert(begin > 0 && end > begin);
  const proof = "X".repeat(32);
  for (const hash of ["#setup="+proof, "", "#setup=short", "#setup="+proof+"&next=bad"]) {
    let address = "/setup"+hash;
    const label = {hidden:false};
    const token = {type:"password", value:""};
    const form = {elements:{token}, addEventListener() {}};
    vm.runInNewContext(source.slice(begin,end), {
      $: selector => selector === "[data-setup-code]" ? label : form,
      location:{hash, pathname:"/setup"},
      history:{replaceState(_s,_t,path){address=path;}}
    });
    const linked = hash === "#setup="+proof;
    assert.equal(label.hidden,linked);
    assert.equal(token.value,linked ? proof : "");
    assert.equal(token.type,linked ? "hidden" : "password");
    if (linked) assert.equal(address,"/setup");
  }
});

test("idle home promptly retries old totals and stops once fresh", async () => {
  const begin = source.indexOf("// ---------- public live status strip");
  const end = source.indexOf("// ---------- admin dashboard", begin);
  assert(begin > 0 && end > begin);
  const timers = new Map();
  let attempts=0;
  const home = {innerHTML:"stale",contains:()=>false,querySelector:()=>null};
  vm.runInNewContext(source.slice(begin,end), {
    document: {
      hidden:false, addEventListener(){},
      getElementById:id=>id==="home-overview"?home:null,
      querySelector:s=>s.includes("data-overview-stale") && home.innerHTML==="stale"
    },
    $:s=>s==="#home-overview"?home:null, $$:()=>[],showDaily(){},
    setInterval(){},setTimeout(fn,delay){timers.set(fn,delay);return fn},clearTimeout(fn){timers.delete(fn)},
    fetch:async()=>({ok:true,json:async()=>({"home-stats":++attempts===1?"stale":"fresh"})})
  });
  for(const delay of [0,4000]){
    assert.equal(timers.size,1);
    const [[tick,ms]]=timers;
    assert.equal(ms,delay);
    timers.delete(tick);
    tick();
    await flush();
  }
  assert.equal(home.innerHTML,"fresh");
  assert.equal(timers.size,0);
});
